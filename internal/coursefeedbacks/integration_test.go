//go:build integration

package coursefeedbacks

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lib/pq"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/testenv"
)

var errAudit = errors.New("audit down")

type failingAudit struct{}

func (failingAudit) LogEvent(context.Context, database.Querier, audit.AuditLog) (*audit.AuditLog, error) {
	return nil, errAudit
}

func TestLifecycleAgainstPostgres(t *testing.T) {
	db := testenv.Postgres(t)
	ctx := context.Background()
	run := strconv.FormatInt(time.Now().UnixNano(), 36)

	var actorID int
	if err := db.QueryRowContext(ctx, `INSERT INTO staff (full_name, email, password) VALUES ('Synthetic', $1, 'x') RETURNING id`,
		"feedbacks-it-"+run+"@example.invalid").Scan(&actorID); err != nil {
		t.Fatalf("insert staff: %v", err)
	}
	t.Cleanup(func() {
		for _, q := range []string{
			`DELETE FROM course_feedbacks WHERE author_id = $1`,
			`DELETE FROM audit_logs WHERE actor_type = 'staff' AND actor_id = $1`,
			`DELETE FROM staff WHERE id = $1`,
		} {
			if _, err := db.ExecContext(ctx, q, actorID); err != nil {
				t.Errorf("cleanup: %v", err)
			}
		}
	})

	svc := NewService(db, audit.NewService(db))
	must := func(f *Feedback, err error) *Feedback {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	// Every text of the first quote holds a word that appears nowhere else.
	secret := "tajne" + run
	complete := RawInput{
		Texts:          Texts{Quote: "Citace " + secret, Signature: "Podpis " + secret, Course: "Kurz " + secret},
		ConsentGivenOn: ptr("2026-01-02"), ConsentForm: ptr("paper"), ConfirmConsent: ptr(true),
	}

	draft := complete
	draft.ConfirmConsent = nil
	first := must(svc.Create(ctx, actorID, draft))
	if first.PublishedAt != nil || first.ConsentConfirmedAt != nil || formatDate(first.ConsentGivenOn) != "2026-01-02" {
		t.Errorf("created %+v", first)
	}
	_, err := svc.Publish(ctx, actorID, first.ID)
	checkErrors(t, err, map[string]string{"consent_confirmed": consentNeeded})
	must(svc.Update(ctx, actorID, first.ID, complete))
	must(svc.Update(ctx, actorID, first.ID, complete)) // no change, no event
	if f := must(svc.Publish(ctx, actorID, first.ID)); !f.IsOnWebsite {
		t.Errorf("published %+v", f)
	}
	if _, err := svc.Publish(ctx, actorID, first.ID); !errors.Is(err, ErrAlreadyPublished) {
		t.Errorf("got %v", err)
	}

	// A new wording on the website needs a new confirmation; the old text stays.
	changed := complete
	changed.Quote += " jinak"
	changed.ConfirmConsent = nil
	_, err = svc.Update(ctx, actorID, first.ID, changed)
	checkErrors(t, err, map[string]string{"consent_confirmed": consentNeededForChange})
	if f := must(svc.GetByID(ctx, first.ID)); f.Quote != complete.Quote || f.PublishedAt == nil {
		t.Errorf("after a refused change: %+v", f)
	}
	changed.ConfirmConsent = ptr(true)
	before := must(svc.GetByID(ctx, first.ID))
	confirmed := must(svc.Update(ctx, actorID, first.ID, changed))
	if confirmed.Quote != changed.Quote || confirmed.PublishedAt == nil || !confirmed.ConsentConfirmedAt.After(*before.ConsentConfirmedAt) {
		t.Errorf("after a confirmed change: %+v", confirmed)
	}
	// Another field keeps the confirmation with its time.
	changed.ConfirmConsent = nil
	changed.ConsentGivenOn = ptr("2026-01-03")
	if f := must(svc.Update(ctx, actorID, first.ID, changed)); f.ConsentConfirmedAt == nil || !f.ConsentConfirmedAt.Equal(*confirmed.ConsentConfirmedAt) {
		t.Errorf("after a change of the date: %+v", f)
	}

	// The website shows the first six in the order of staff.
	ids := []string{strconv.Itoa(first.ID)}
	for i := range MaxPublic {
		in := complete
		in.Texts = Texts{Quote: "Q" + strconv.Itoa(i), Signature: "s", Course: "c"}
		f := must(svc.Create(ctx, actorID, in))
		must(svc.Publish(ctx, actorID, f.ID))
		ids = append(ids, strconv.Itoa(f.ID))
	}
	public, err := svc.ListPublic(ctx)
	if err != nil || len(public) != MaxPublic || public[0].ID != first.ID {
		t.Fatalf("public %+v, %v", public, err)
	}
	moved := append(slices.Clone(ids[1:]), ids[0])
	list, err := svc.Reorder(ctx, actorID, moved)
	if err != nil || len(list) != MaxPublic+1 || list[MaxPublic].ID != first.ID || list[MaxPublic].IsOnWebsite || !list[MaxPublic-1].IsOnWebsite {
		t.Fatalf("reordered %+v, %v", list, err)
	}
	_, err = svc.Reorder(ctx, actorID, append(moved, ids[0]))
	checkErrors(t, err, map[string]string{"ids": orderMessage})
	if _, err := svc.Reorder(ctx, actorID, ids[1:]); !errors.Is(err, ErrOrderChanged) {
		t.Errorf("incomplete list: got %v", err)
	}

	// A failed audit keeps everything as it was.
	if err := NewService(db, failingAudit{}).Delete(ctx, actorID, first.ID); !errors.Is(err, errAudit) {
		t.Errorf("got %v", err)
	}
	must(svc.GetByID(ctx, first.ID))

	// Withdrawing the consent: one step, also from a published quote.
	if err := svc.Delete(ctx, actorID, first.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GetByID(ctx, first.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted: got %v", err)
	}
	if err := svc.Delete(ctx, actorID, first.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted twice: got %v", err)
	}
	if _, err := svc.Reorder(ctx, actorID, moved); !errors.Is(err, ErrOrderChanged) {
		t.Errorf("a deleted quote in the order: got %v", err)
	}
	for _, table := range publicTables(t, db) {
		var n int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+pq.QuoteIdentifier(table)+` r WHERE r::text LIKE '%' || $1 || '%'`, secret).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Errorf("%s still holds a text of the withdrawn quote", table)
		}
	}

	second := list[0].ID
	must(svc.Unpublish(ctx, actorID, second))
	// A draft is saved with a new wording, but loses the confirmation.
	reworded := complete
	reworded.Texts = Texts{Quote: "Q0 jinak", Signature: "s", Course: "c"}
	reworded.ConfirmConsent = nil
	if f := must(svc.Update(ctx, actorID, second, reworded)); f.Quote != "Q0 jinak" || f.ConsentConfirmedAt != nil {
		t.Errorf("a reworded draft: %+v", f)
	}
	_, err = svc.Publish(ctx, actorID, second)
	checkErrors(t, err, map[string]string{"consent_confirmed": consentNeeded})
	if _, err := svc.Unpublish(ctx, actorID, second); !errors.Is(err, ErrNotPublished) {
		t.Errorf("got %v", err)
	}

	rows, err := db.QueryContext(ctx, `
		SELECT concat_ws(' ', action, subject_type, entity, metadata::text)
		FROM audit_logs
		WHERE actor_type = 'staff' AND actor_id = $1 AND (entity_id IS NULL OR entity_id IN ($2, $3)) AND subject_id IS NOT DISTINCT FROM entity_id
		ORDER BY id
	`, actorID, first.ID, second)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var event string
		if err := rows.Scan(&event); err != nil {
			t.Fatal(err)
		}
		got = append(got, strings.Replace(event, " course_feedback course_feedback", "", 1))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	want := []string{
		`course_feedback_created {}`,
		`course_feedback_updated {"changed_fields": ["consent_confirmed"]}`,
		`course_feedback_published {}`,
		`course_feedback_updated {"changed_fields": ["quote"]}`,
		`course_feedback_updated {"changed_fields": ["consent_given_on"]}`,
		`course_feedback_created {}`,
		`course_feedback_published {}`,
		`course_feedbacks_reordered {"ids": [` + strings.Join(moved, ", ") + `], "count": 7}`,
		`course_feedback_deleted {"was_published": true}`,
		`course_feedback_unpublished {}`,
		`course_feedback_updated {"changed_fields": ["quote", "consent_confirmed"]}`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got events\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func publicTables(t *testing.T, db database.Querier) []string {
	t.Helper()
	rows, err := db.QueryContext(context.Background(), `SELECT tablename FROM pg_tables WHERE schemaname = 'public'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, name)
	}
	if err := rows.Err(); err != nil || !slices.Contains(tables, "audit_logs") || !slices.Contains(tables, "course_feedbacks") {
		t.Fatalf("tables %v, %v", tables, err)
	}
	return tables
}

// The database itself never holds a public quote without a complete consent.
func TestConsentConstraintsAgainstPostgres(t *testing.T) {
	db := testenv.Postgres(t)
	ctx := context.Background()
	const insert = `INSERT INTO course_feedbacks (author_id, quote, position, consent_given_on, consent_form, consent_confirmed_at, published_at) VALUES ((SELECT MIN(id) FROM s), 'Q', 0, `
	for name, values := range map[string]string{
		"published without a consent": `NULL, NULL, NULL, NOW())`,
		"confirmed without a date":    `NULL, 'paper', NOW(), NULL)`,
		"confirmed without a form":    `'2026-01-02', NULL, NOW(), NULL)`,
		"unknown form":                `'2026-01-02', 'fax', NULL, NULL)`,
	} {
		t.Run(name, func(t *testing.T) {
			tx, err := db.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback() }()
			var pqErr *pq.Error
			if _, err := tx.ExecContext(ctx, `CREATE TEMP TABLE s AS SELECT 1 AS id`); err != nil {
				t.Fatal(err)
			}
			if _, err := tx.ExecContext(ctx, insert+values); !errors.As(err, &pqErr) || pqErr.Code.Name() != "check_violation" {
				t.Errorf("got %v", err)
			}
		})
	}
}
