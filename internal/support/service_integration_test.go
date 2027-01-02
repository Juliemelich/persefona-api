//go:build integration

package support

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"testing"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/testenv"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

// Run with: make test-integration
// The whole test runs in one transaction that is rolled back at the end: the
// service's transactions become savepoints of it, and deferred constraints
// are checked when each of them "commits". Nothing, including audit rows,
// stays in the database. The test years 2008–2010 must be free.

var testYears = []int{2008, 2009, 2010}

type txFixture struct {
	svc     *Service
	tx      *sql.Tx
	actorID int
}

func setup(t *testing.T, logger audit.Logger) *txFixture {
	t.Helper()
	db := testenv.Postgres(t)
	ctx := context.Background()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	t.Cleanup(func() {
		_ = tx.Rollback()
	})

	var taken int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM support_years WHERE year = ANY('{2008,2009,2010}') AND deleted_at IS NULL`).Scan(&taken); err != nil {
		t.Fatalf("count: %v", err)
	}
	if taken > 0 {
		t.Fatal("the test database already has support years 2008–2010")
	}
	var actorID int
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO staff (full_name, email, password) VALUES ('Test', 'support-integration@example.invalid', 'x') RETURNING id
	`).Scan(&actorID); err != nil {
		t.Fatalf("insert staff: %v", err)
	}

	if logger == nil {
		logger = audit.NewService(db)
	}
	svc := NewService(db, logger)
	svc.q = tx
	svc.runTx = func(ctx context.Context, fn func(ctx context.Context, tx *sql.Tx) error) error {
		if _, err := tx.ExecContext(ctx, `SAVEPOINT service_tx`); err != nil {
			return err
		}
		err := fn(ctx, tx)
		if err == nil {
			// Check deferred constraints as a commit would.
			if _, err = tx.ExecContext(ctx, `SET CONSTRAINTS ALL IMMEDIATE`); err == nil {
				_, err = tx.ExecContext(ctx, `SET CONSTRAINTS ALL DEFERRED`)
			}
		}
		if err != nil {
			if _, rbErr := tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT service_tx`); rbErr != nil {
				t.Fatalf("rollback to savepoint: %v", rbErr)
			}
			return err
		}
		_, err = tx.ExecContext(ctx, `RELEASE SAVEPOINT service_tx`)
		return err
	}
	return &txFixture{svc: svc, tx: tx, actorID: actorID}
}

func (f *txFixture) funder(t *testing.T, name string) *Funder {
	t.Helper()
	fu, err := f.svc.CreateFunder(context.Background(), f.actorID, FunderInput{Name: &name})
	if err != nil {
		t.Fatalf("create funder: %v", err)
	}
	return fu
}

func (f *txFixture) project(t *testing.T, title string, funderID *int) *Project {
	t.Helper()
	in, err := ParseProjectRequest(projectRequest(title, funderID), nil, true)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	p, err := f.svc.CreateProject(context.Background(), f.actorID, in)
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	return p
}

func (f *txFixture) year(t *testing.T, year int) *SupportYear {
	t.Helper()
	y, err := f.svc.CreateYear(context.Background(), f.actorID, YearInput{Year: &year, Intro: ptr("Úvod")})
	if err != nil {
		t.Fatalf("create year: %v", err)
	}
	return y
}

func (f *txFixture) setProjects(t *testing.T, yearID int, ids ...int) *SupportYear {
	t.Helper()
	y, err := f.svc.SetYearProjects(context.Background(), f.actorID, yearID, ids)
	if err != nil {
		t.Fatalf("set projects: %v", err)
	}
	return y
}

func (f *txFixture) events(t *testing.T, subject string, id int) []struct {
	Action   string
	Metadata map[string]any
} {
	t.Helper()
	rows, err := f.tx.Query(`SELECT action, metadata FROM audit_logs WHERE subject_type = $1 AND subject_id = $2 ORDER BY id`, subject, id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []struct {
		Action   string
		Metadata map[string]any
	}
	for rows.Next() {
		var e struct {
			Action   string
			Metadata map[string]any
		}
		var raw []byte
		if err := rows.Scan(&e.Action, &raw); err != nil {
			t.Fatal(err)
		}
		_ = json.Unmarshal(raw, &e.Metadata)
		out = append(out, e)
	}
	return out
}

func projectRequest(title string, funderID *int) domain.ProjectRequest {
	req := domain.ProjectRequest{Title: &title, Perex: ptr("Popis " + title), StartsOn: ptr("2026-01-01")}
	if funderID != nil {
		req.FunderID = set(strconv.Itoa(*funderID))
	}
	return req
}

func projectFunderNull() domain.ProjectRequest {
	return domain.ProjectRequest{FunderID: null()}
}

func projectIDs(y *SupportYear) []int {
	ids := []int{}
	for _, p := range y.Projects {
		ids = append(ids, p.ID)
	}
	return ids
}

func publicYear(t *testing.T, f *txFixture, year int) *SupportYear {
	t.Helper()
	years, err := f.svc.ListPublishedYears(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, y := range years {
		if y.Year == year {
			return y
		}
	}
	return nil
}

func TestProjectInTwoYearsReorderAndDelete(t *testing.T) {
	f := setup(t, nil)
	ctx := context.Background()
	kraj := f.funder(t, "Testovací kraj")
	a := f.project(t, "Projekt A", &kraj.ID)
	b := f.project(t, "Projekt B", nil)
	c := f.project(t, "Projekt C", &kraj.ID)
	y1, y2 := f.year(t, testYears[0]), f.year(t, testYears[1])

	// A is in both years.
	f.setProjects(t, y1.ID, a.ID, b.ID, c.ID)
	f.setProjects(t, y2.ID, a.ID)
	p, err := f.svc.GetProject(ctx, a.ID)
	if err != nil || !reflect.DeepEqual(p.Years, []int{testYears[0], testYears[1]}) {
		t.Fatalf("project years: %v %v", p.Years, err)
	}

	// Reverse the order: every position changes, checked at "commit".
	y := f.setProjects(t, y1.ID, c.ID, b.ID, a.ID)
	if got := projectIDs(y); !reflect.DeepEqual(got, []int{c.ID, b.ID, a.ID}) {
		t.Fatalf("order after reorder: %v", got)
	}
	// Unchanged list: no event.
	f.setProjects(t, y1.ID, c.ID, b.ID, a.ID)
	events := f.events(t, "support_year", y1.ID)
	if len(events) != 3 { // created, set, reordered
		t.Fatalf("expected 3 year events, got %+v", events)
	}
	last := events[2]
	if last.Action != "support_year_projects_changed" || last.Metadata["reordered"] != true ||
		len(last.Metadata["added"].([]any)) != 0 || len(last.Metadata["removed"].([]any)) != 0 ||
		!reflect.DeepEqual(last.Metadata["ids"], []any{float64(c.ID), float64(b.ID), float64(a.ID)}) {
		t.Errorf("unexpected reorder event %+v", last)
	}

	// Publish both years; both show A publicly.
	for _, id := range []int{y1.ID, y2.ID} {
		if _, err := f.svc.PublishYear(ctx, f.actorID, id); err != nil {
			t.Fatalf("publish: %v", err)
		}
	}
	pub := publicYear(t, f, testYears[1])
	if pub == nil || len(pub.Projects) != 1 || pub.Projects[0].ID != a.ID || *pub.Projects[0].FunderName != "Testovací kraj" {
		t.Fatalf("public year 2: %+v", pub)
	}

	// Deleting A removes it from both years in the same transaction; year 2
	// is left empty and disappears from the public list.
	if err := f.svc.DeleteProject(ctx, f.actorID, a.ID); err != nil {
		t.Fatalf("delete project: %v", err)
	}
	var rows int
	if err := f.tx.QueryRow(`SELECT count(*) FROM support_year_projects WHERE project_id = $1`, a.ID).Scan(&rows); err != nil || rows != 0 {
		t.Errorf("assignments left: %d %v", rows, err)
	}
	pe := f.events(t, "project", a.ID)
	if got := pe[len(pe)-1]; got.Action != "project_deleted" ||
		!reflect.DeepEqual(got.Metadata["removed_from_years"], []any{float64(testYears[0]), float64(testYears[1])}) {
		t.Errorf("unexpected delete event %+v", got)
	}
	if publicYear(t, f, testYears[1]) != nil {
		t.Error("a published year without projects must not be public")
	}
	if pub := publicYear(t, f, testYears[0]); pub == nil || !reflect.DeepEqual(projectIDs(pub), []int{c.ID, b.ID}) {
		t.Errorf("year 1 keeps the other projects in order: %+v", pub)
	}
	if _, err := f.svc.GetProject(ctx, a.ID); !errors.Is(err, ErrProjectNotFound) {
		t.Errorf("deleted project must be not found, got %v", err)
	}
	// A deleted project cannot be assigned again.
	_, err = f.svc.SetYearProjects(ctx, f.actorID, y2.ID, []int{b.ID, a.ID})
	if got := fieldErrors(t, err); got["project_ids[1]"] != msgProjectNotFound {
		t.Errorf("deleted project in list: %v", got)
	}
}

func TestFunderRules(t *testing.T) {
	f := setup(t, nil)
	ctx := context.Background()
	kraj := f.funder(t, "Testovací Město")

	_, err := f.svc.CreateFunder(ctx, f.actorID, FunderInput{Name: ptr("testovací město")})
	if got := fieldErrors(t, err); got["name"] != msgNameDuplicate {
		t.Errorf("duplicate name ignoring case: %v", got)
	}

	p := f.project(t, "Projekt", &kraj.ID)
	if err := f.svc.DeleteFunder(ctx, f.actorID, kraj.ID); !errors.Is(err, ErrFunderInUse) {
		t.Fatalf("expected ErrFunderInUse, got %v", err)
	}
	got, _ := f.svc.GetFunder(ctx, kraj.ID)
	if got == nil || got.ProjectCount != 1 {
		t.Fatalf("funder must stay with its project: %+v", got)
	}

	// Removing the funder from the project frees it.
	in, _ := ParseProjectRequest(projectFunderNull(), nil, false)
	if _, err := f.svc.UpdateProject(ctx, f.actorID, p.ID, in); err != nil {
		t.Fatalf("clear funder: %v", err)
	}
	if err := f.svc.DeleteFunder(ctx, f.actorID, kraj.ID); err != nil {
		t.Fatalf("delete unused funder: %v", err)
	}
	// The name is free again, and the deleted funder cannot be assigned.
	f.funder(t, "Testovací Město")
	_, err = f.svc.UpdateProject(ctx, f.actorID, p.ID, ProjectInput{FunderIDSet: true, FunderID: &kraj.ID})
	if got := fieldErrors(t, err); got["funder_id"] != msgFunderNotFound {
		t.Errorf("deleted funder: %v", got)
	}

	ev := f.events(t, "funder", kraj.ID)
	actions := []string{}
	for _, e := range ev {
		actions = append(actions, e.Action)
	}
	if !reflect.DeepEqual(actions, []string{"funder_created", "funder_deleted"}) {
		t.Errorf("funder events: %v", actions)
	}
}

func TestYearRulesAndAuditRollback(t *testing.T) {
	f := setup(t, nil)
	ctx := context.Background()
	y := f.year(t, testYears[2])

	_, err := f.svc.PublishYear(ctx, f.actorID, y.ID)
	if got := fieldErrors(t, err); got["projects"] != msgPublishNeedsProject {
		t.Errorf("publish empty year: %v", got)
	}
	_, err = f.svc.CreateYear(ctx, f.actorID, YearInput{Year: ptr(testYears[2])})
	if got := fieldErrors(t, err); got["year"] != msgYearDuplicate {
		t.Errorf("duplicate year: %v", got)
	}

	p := f.project(t, "Projekt", nil)
	f.setProjects(t, y.ID, p.ID)
	if _, err := f.svc.PublishYear(ctx, f.actorID, y.ID); err != nil {
		t.Fatalf("publish: %v", err)
	}
	if _, err := f.svc.PublishYear(ctx, f.actorID, y.ID); !errors.Is(err, ErrAlreadyPublished) {
		t.Errorf("expected ErrAlreadyPublished, got %v", err)
	}
	// Period check against the stored start.
	_, err = f.svc.UpdateProject(ctx, f.actorID, p.ID, ProjectInput{EndsOnSet: true, EndsOn: ptr(date("2025-12-31"))})
	if got := fieldErrors(t, err); got["ends_on"] != msgPeriod {
		t.Errorf("end before stored start: %v", got)
	}

	// An audit failure rolls the change back.
	failing := &Service{q: f.svc.q, runTx: f.svc.runTx, repo: f.svc.repo, auditSvc: failingAudit{}, now: f.svc.now}
	if _, err := failing.UpdateYear(ctx, f.actorID, y.ID, YearInput{Intro: ptr("Jiný úvod")}); err == nil {
		t.Fatal("expected the audit failure")
	}
	if err := failing.DeleteProject(ctx, f.actorID, p.ID); err == nil {
		t.Fatal("expected the audit failure")
	}
	got, err := f.svc.GetYear(ctx, y.ID)
	if err != nil || got.Intro != "Úvod" || len(got.Projects) != 1 {
		t.Errorf("changes must be rolled back: %+v %v", got, err)
	}

	if err := f.svc.DeleteYear(ctx, f.actorID, y.ID); err != nil {
		t.Fatalf("delete year: %v", err)
	}
	if pr, _ := f.svc.GetProject(ctx, p.ID); pr == nil || len(pr.Years) != 0 {
		t.Errorf("a deleted year is not listed in the project's years: %+v", pr)
	}
	ev := f.events(t, "support_year", y.ID)
	if last := ev[len(ev)-1]; last.Action != "support_year_deleted" || last.Metadata["was_published"] != true {
		t.Errorf("unexpected delete event %+v", last)
	}
}

func TestWorkingTextNeverReachesAPublishedYear(t *testing.T) {
	f := setup(t, nil)
	ctx := context.Background()
	const marked, clean = "[PRACOVNÍ TEXT] text", "Text"
	check := func(what string, err error, fields ...string) {
		t.Helper()
		want := map[string]string{}
		for _, field := range fields {
			want[field] = translation.MsgWorkingText
		}
		if got := fieldErrors(t, err); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %v, want %v", what, got, want)
		}
	}
	ok := func(what string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	updateYear := func(id int, intro string) error {
		_, err := f.svc.UpdateYear(ctx, f.actorID, id, YearInput{Intro: &intro})
		return err
	}
	updateProject := func(id int, in ProjectInput) error {
		_, err := f.svc.UpdateProject(ctx, f.actorID, id, in)
		return err
	}
	updateFunder := func(id int, name, alt string) error {
		_, err := f.svc.UpdateFunder(ctx, f.actorID, id, FunderInput{Name: &name, LogoAltSet: true, LogoAlt: &alt})
		return err
	}
	publish := func(id int) error {
		_, err := f.svc.PublishYear(ctx, f.actorID, id)
		return err
	}

	// Drafts may hold the marker everywhere.
	kraj := f.funder(t, "Testovací kraj")
	a, b := f.project(t, "Projekt A", nil), f.project(t, "Projekt B", &kraj.ID)
	y := f.year(t, testYears[0])
	f.setProjects(t, y.ID, a.ID, b.ID)
	ok("draft intro", updateYear(y.ID, marked))
	ok("draft project", updateProject(b.ID, ProjectInput{Title: ptr("B [working draft]"), Perex: ptr(marked)}))
	ok("unused funder", updateFunder(kraj.ID, "Kraj [WORKING DRAFT]", marked))

	check("publish", publish(y.ID),
		"intro", "projects[1].title", "projects[1].perex", "projects[1].funder_name", "projects[1].funder_logo_alt")

	ok("clean intro", updateYear(y.ID, clean))
	ok("clean project", updateProject(b.ID, ProjectInput{Title: ptr("Projekt B"), Perex: ptr(clean)}))
	ok("clean funder", updateFunder(kraj.ID, "Testovací kraj", clean))
	ok("publish", publish(y.ID))

	// What is public must stay without the marker.
	check("published intro", updateYear(y.ID, marked), "intro")
	check("public project", updateProject(b.ID, ProjectInput{Title: ptr(marked), Perex: ptr(marked)}), "title", "perex")
	check("public funder", updateFunder(kraj.ID, marked, marked), "name", "logo_alt")

	working := f.funder(t, "[PRACOVNÍ TEXT] Nadace")
	check("funder of a public project", updateProject(b.ID, ProjectInput{FunderIDSet: true, FunderID: &working.ID}), "funder_id")
	c, d := f.project(t, "[PRACOVNÍ TEXT] C", nil), f.project(t, "Projekt D", &working.ID)
	_, err := f.svc.SetYearProjects(ctx, f.actorID, y.ID, []int{c.ID, a.ID, d.ID, b.ID})
	check("added projects", err, "project_ids[0]", "project_ids[2]")

	got, err := f.svc.GetYear(ctx, y.ID)
	if err != nil || got.Intro != clean || !reflect.DeepEqual(projectIDs(got), []int{a.ID, b.ID}) || got.Projects[1].Title != "Projekt B" {
		t.Errorf("refused changes must be rolled back: %+v %v", got, err)
	}

	// Once the year is off the website, the marker may come back.
	_, err = f.svc.UnpublishYear(ctx, f.actorID, y.ID)
	ok("unpublish", err)
	ok("project of a draft year", updateProject(b.ID, ProjectInput{Perex: ptr(marked)}))
}

type failingAudit struct{}

func (failingAudit) LogEvent(context.Context, database.Querier, audit.AuditLog) (*audit.AuditLog, error) {
	return nil, errors.New("audit down")
}
