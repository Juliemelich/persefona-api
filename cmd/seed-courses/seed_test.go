package main

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/courses"
	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

type auditRecorder struct {
	calls []audit.AuditLog
	err   error
}

func (r *auditRecorder) LogEvent(_ context.Context, _ database.Querier, log audit.AuditLog) (*audit.AuditLog, error) {
	r.calls = append(r.calls, log)
	if r.err != nil {
		return nil, r.err
	}
	return &log, nil
}

var existingColumns = []string{"deleted", "field", "title", "lead", "hours", "meta", "detail_lead", "for_whom", "outcome", "program", "lektor"}

func TestLoadSeedDataMatchesTheWebsiteSamples(t *testing.T) {
	seeds, err := loadSeedData()
	if err != nil {
		t.Fatalf("load seed data: %v", err)
	}
	if len(seeds) != 6 {
		t.Fatalf("loaded %d sample courses, want 6", len(seeds))
	}
	first := seeds[0]
	if first.Title != "Vztek a agresivita v práci s lidmi" || first.slug() != "vztek-a-agresivita-v-praci-s-lidmi" {
		t.Fatalf("unexpected first sample course %q %q", first.Title, first.slug())
	}
	for _, s := range seeds {
		// Design 2.2: normal-case field, the whole scope in hours, only the
		// other tags in meta, at least one program block.
		if s.Field == strings.ToUpper(s.Field) || s.Hours != "Jednodenní · 8 vyučovacích hodin" ||
			strings.Join(s.Meta, "|") != "Akreditace MPSV|Optimálně 15 účastníků" || len(s.Program) == 0 {
			t.Fatalf("sample course %q does not follow the course model: %+v", s.Title, s)
		}
	}
}

func TestRunSeedInsertsDraftsWithSystemAudit(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	seeds, _ := loadSeedData()
	seed := seeds[0]
	recorder := &auditRecorder{}

	mock.ExpectBegin()
	mock.ExpectQuery("SELECT pg_try_advisory_xact_lock").WithArgs(seedLockKey).WillReturnRows(sqlmock.NewRows([]string{"locked"}).AddRow(true))
	mock.ExpectQuery("SELECT deleted_at IS NOT NULL").WithArgs(seed.slug()).WillReturnError(sql.ErrNoRows)
	mock.ExpectQuery("SELECT id FROM staff").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(4))
	mock.ExpectQuery(`INSERT INTO courses .* WHERE deleted_at IS NULL\)\)`).
		WithArgs(4, seed.slug(), seed.Field, seed.Title, seed.Lead, seed.Hours, sqlmock.AnyArg(), seed.DetailLead,
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), seed.Lektor).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(11))
	mock.ExpectCommit()

	n, err := runSeed(context.Background(), db, recorder, []courseSeed{seed})
	if err != nil || n != 1 {
		t.Fatalf("expected one inserted course, got %d %v", n, err)
	}
	if len(recorder.calls) != 1 {
		t.Fatalf("expected one audit event, got %#v", recorder.calls)
	}
	call := recorder.calls[0]
	if call.ActorType != domain.ActorTypeSystem || call.ActorID != nil || call.Action != audit.CourseCreated ||
		call.SubjectType != audit.SubjectCourse || *call.SubjectID != 11 || call.Entity != audit.Course || *call.EntityID != 11 ||
		call.Metadata["source"] != "development_seed" || len(call.Metadata) != 1 {
		t.Fatalf("unexpected seed audit event %#v", call)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRunSeedSkipsIdenticalAndRejectsConflicts(t *testing.T) {
	seeds, _ := loadSeedData()
	seed := seeds[3]
	identical := func() *sqlmock.Rows {
		return sqlmock.NewRows(existingColumns).AddRow(false, seed.Field, seed.Title, seed.Lead, seed.Hours,
			"{"+strings.Join(quoteAll(seed.Meta), ",")+"}", seed.DetailLead, "{"+strings.Join(quoteAll(seed.ForWhom), ",")+"}",
			"{"+strings.Join(quoteAll(seed.Outcome), ",")+"}", programJSON(t, seed), seed.Lektor)
	}
	cases := map[string]struct {
		rows    *sqlmock.Rows
		wantErr bool
	}{
		"identical": {identical(), false},
		"edited":    {sqlmock.NewRows(existingColumns).AddRow(false, seed.Field, "Jiný název", seed.Lead, seed.Hours, "{}", "", "{}", "{}", "[]", ""), true},
		"deleted": {sqlmock.NewRows(existingColumns).AddRow(true, seed.Field, seed.Title, seed.Lead, seed.Hours,
			"{"+strings.Join(quoteAll(seed.Meta), ",")+"}", seed.DetailLead, "{"+strings.Join(quoteAll(seed.ForWhom), ",")+"}",
			"{"+strings.Join(quoteAll(seed.Outcome), ",")+"}", programJSON(t, seed), seed.Lektor), true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			recorder := &auditRecorder{}
			mock.ExpectBegin()
			mock.ExpectQuery("SELECT pg_try_advisory_xact_lock").WillReturnRows(sqlmock.NewRows([]string{"locked"}).AddRow(true))
			mock.ExpectQuery("SELECT deleted_at IS NOT NULL").WithArgs(seed.slug()).WillReturnRows(tc.rows)
			if tc.wantErr {
				mock.ExpectRollback()
			} else {
				mock.ExpectCommit()
			}

			n, err := runSeed(context.Background(), db, recorder, []courseSeed{seed})
			if tc.wantErr != errors.Is(err, ErrSeedConflict) || n != 0 || len(recorder.calls) != 0 {
				t.Fatalf("got %d %v, audit %d", n, err, len(recorder.calls))
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestRunSeedRollsBackWhenAuditWriteFails(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	seeds, _ := loadSeedData()
	recorder := &auditRecorder{err: errors.New("audit unavailable")}

	mock.ExpectBegin()
	mock.ExpectQuery("SELECT pg_try_advisory_xact_lock").WillReturnRows(sqlmock.NewRows([]string{"locked"}).AddRow(true))
	mock.ExpectQuery("SELECT deleted_at IS NOT NULL").WillReturnError(sql.ErrNoRows)
	mock.ExpectQuery("SELECT id FROM staff").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(4))
	mock.ExpectQuery("INSERT INTO courses").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(11))
	mock.ExpectRollback()

	if _, err := runSeed(context.Background(), db, recorder, seeds[:1]); !errors.Is(err, recorder.err) {
		t.Fatalf("expected the audit failure to abort the seed, got %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRunSeedRequiresStaff(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	seeds, _ := loadSeedData()
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT pg_try_advisory_xact_lock").WillReturnRows(sqlmock.NewRows([]string{"locked"}).AddRow(true))
	mock.ExpectQuery("SELECT deleted_at IS NOT NULL").WillReturnError(sql.ErrNoRows)
	mock.ExpectQuery("SELECT id FROM staff").WillReturnError(sql.ErrNoRows)
	mock.ExpectRollback()

	if _, err := runSeed(context.Background(), db, &auditRecorder{}, seeds[:1]); err == nil || !strings.Contains(err.Error(), "make seed-admin") {
		t.Fatalf("expected a hint to run make seed-admin, got %v", err)
	}
}

func quoteAll(items []string) []string {
	out := make([]string, 0, len(items))
	for _, s := range items {
		out = append(out, `"`+s+`"`)
	}
	return out
}

func programJSON(t *testing.T, seed courseSeed) string {
	t.Helper()
	var b strings.Builder
	b.WriteString("[")
	for i, p := range seed.Program {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString(`{"no":"` + p.No + `","title":"` + p.Title + `","text":"` + p.Text + `"}`)
	}
	b.WriteString("]")
	return b.String()
}

func TestStagingCoursesCarryTheMarkerThatKeepsThemDrafts(t *testing.T) {
	seeds, err := loadSeedData()
	if err != nil {
		t.Fatal(err)
	}
	for i, draft := range stagingDrafts(seeds) {
		if !strings.HasPrefix(draft.Lead, translation.WorkingTextMarker+" ") || strings.Contains(seeds[i].Lead, translation.WorkingTextMarker) {
			t.Errorf("%s: unexpected lead %q", draft.Title, draft.Lead)
		}
		// The marker is the only thing that keeps them from being published.
		var verr *courses.ValidationError
		if err := courses.CheckSeedContent(draft.input()); !errors.As(err, &verr) || len(verr.Errors) != 1 ||
			verr.Errors[0] != (domain.ValidationError{Field: "lead", Message: translation.MsgWorkingText}) {
			t.Errorf("%s: expected only the marker in the lead to be refused, got %v", draft.Title, err)
		}
	}
}
