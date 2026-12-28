//go:build integration

package contactspage

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

// Run with: DB_CONNECTION_STRING=postgres://...@localhost:5434/... go test -tags integration ./internal/contactspage/...
func openIntegrationDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("DB_CONNECTION_STRING")
	if dsn == "" {
		t.Skip("DB_CONNECTION_STRING not set")
	}
	db, err := database.OpenLocalDB(dsn, os.LookupEnv)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func TestConstraintsAgainstPostgres(t *testing.T) {
	db := openIntegrationDB(t)
	ctx := context.Background()
	for name, stmt := range map[string]string{
		"second row":        `INSERT INTO contacts_page (id) VALUES (2)`,
		"duplicate row":     `INSERT INTO contacts_page (id) VALUES (1)`,
		"hours not a list":  `UPDATE contacts_page SET office_hours = '{}' WHERE id = 1`,
		"Czech translation": `INSERT INTO contacts_page_translations (contacts_page_id, language, source_hash) VALUES (1, 'cs', 'x')`,
		"unknown page":      `INSERT INTO contacts_page_translations (contacts_page_id, language, source_hash) VALUES (2, 'en', 'x')`,
		"missing hash":      `INSERT INTO contacts_page_translations (contacts_page_id, language) VALUES (1, 'en')`,
	} {
		t.Run(name, func(t *testing.T) {
			tx, err := db.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback() }()
			if _, err := tx.ExecContext(ctx, stmt); err == nil {
				t.Fatalf("expected %q to be rejected", stmt)
			}
		})
	}
}

// Drives the page and its translation through the real service. The page,
// its translations and this run's staff and audit rows are restored or
// deleted afterwards.
func TestLifecycleAgainstPostgres(t *testing.T) {
	db := openIntegrationDB(t)
	ctx := context.Background()

	var page, translations string
	if err := db.QueryRowContext(ctx, `SELECT row_to_json(p)::text FROM contacts_page p WHERE id = 1`).Scan(&page); err != nil {
		t.Fatalf("the migration must insert the row: %v", err)
	}
	if err := db.QueryRowContext(ctx, `SELECT COALESCE(json_agg(t), '[]')::text FROM contacts_page_translations t`).Scan(&translations); err != nil {
		t.Fatal(err)
	}
	var actorID int
	if err := db.QueryRowContext(ctx, `INSERT INTO staff (full_name, email, password) VALUES ('Synthetic', $1, 'x') RETURNING id`,
		"contacts-page-it-"+strconv.FormatInt(time.Now().UnixNano(), 36)+"@example.invalid").Scan(&actorID); err != nil {
		t.Fatalf("insert staff: %v", err)
	}
	t.Cleanup(func() {
		for _, stmt := range []struct {
			sql string
			arg any
		}{
			{`UPDATE contacts_page p
			  SET office_hours = s.office_hours, office_note = s.office_note, directions_html = s.directions_html, outreach_html = s.outreach_html, updated_at = s.updated_at
			  FROM json_populate_record(NULL::contacts_page, $1::json) s WHERE p.id = 1`, page},
			{`DELETE FROM contacts_page_translations WHERE contacts_page_id = $1`, ID},
			{`INSERT INTO contacts_page_translations SELECT * FROM json_populate_recordset(NULL::contacts_page_translations, $1::json)`, translations},
			{`DELETE FROM audit_logs WHERE actor_type = 'staff' AND actor_id = $1`, actorID},
			{`DELETE FROM staff WHERE id = $1`, actorID},
		} {
			if _, err := db.ExecContext(ctx, stmt.sql, stmt.arg); err != nil {
				t.Errorf("restore %q with %v: %v", stmt.sql, stmt.arg, err)
			}
		}
	})
	if _, err := db.ExecContext(ctx, `DELETE FROM contacts_page_translations`); err != nil {
		t.Fatal(err)
	}

	svc := NewService(db, audit.NewService(db))
	en := translation.English
	must := func(p *ContactsPage, err error) *ContactsPage {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return p
	}

	// Clear the page first, so the changed fields below do not depend on the
	// local content.
	must(svc.Update(ctx, actorID, Patch{OfficeHours: &[]OfficeHours{}, OfficeNote: ptr(""), DirectionsHTML: ptr(""), OutreachHTML: ptr("")}))
	if _, err := db.ExecContext(ctx, `DELETE FROM audit_logs WHERE actor_type = 'staff' AND actor_id = $1`, actorID); err != nil {
		t.Fatal(err)
	}

	hours := []OfficeHours{{5, "09:00", "12:00"}, {1, "09:00", "17:00"}}
	p := must(svc.Update(ctx, actorID, Patch{
		OfficeHours: &hours, OfficeNote: ptr("Syntetická"), DirectionsHTML: ptr("<p>Cesta</p>"), OutreachHTML: ptr("<ul><li>Oblast</li></ul>"),
	}))
	if want := []OfficeHours{{1, "09:00", "17:00"}, {5, "09:00", "12:00"}}; !slices.Equal(p.OfficeHours, want) {
		t.Errorf("got hours %v, want %v", p.OfficeHours, want)
	}
	if p := must(svc.GetPublic(ctx, en)); p.OfficeNote != "Syntetická" || p.NoteLanguage != "cs" || p.DirectionsHTML != "" || len(p.OfficeHours) != 2 {
		t.Errorf("without a translation: %+v", p)
	}

	in := TranslationInput{OfficeNote: ptr("Synthetic"), DirectionsHTML: ptr("<p>[WORKING DRAFT] Way</p>"), OutreachHTML: ptr("")}
	must(svc.UpdateTranslation(ctx, actorID, en, in))
	_, err := svc.PublishTranslation(ctx, actorID, en)
	checkErrors(t, err, map[string]string{"directions_html": translation.MsgWorkingText})
	in.DirectionsHTML = ptr("<p>Way</p>")
	must(svc.UpdateTranslation(ctx, actorID, en, in))
	must(svc.PublishTranslation(ctx, actorID, en))
	if p := must(svc.GetPublic(ctx, en)); p.OfficeNote != "Synthetic" || p.NoteLanguage != "en" || p.DirectionsHTML != "<p>Way</p>" || p.OutreachHTML != "" {
		t.Errorf("published: %+v", p)
	}

	// A changed Czech note replaces the outdated English one at once.
	must(svc.Update(ctx, actorID, Patch{OfficeNote: ptr("Změněná")}))
	if p := must(svc.GetPublic(ctx, en)); p.OfficeNote != "Změněná" || p.NoteLanguage != "cs" || p.DirectionsHTML != "<p>Way</p>" {
		t.Errorf("outdated: %+v", p)
	}
	must(svc.UpdateTranslation(ctx, actorID, en, in))
	if p := must(svc.GetPublic(ctx, en)); p.OfficeNote != "Synthetic" || p.NoteLanguage != "en" {
		t.Errorf("confirmed: %+v", p)
	}
	must(svc.UnpublishTranslation(ctx, actorID, en))
	must(svc.DeleteTranslation(ctx, actorID, en))
	if _, err := svc.DeleteTranslation(ctx, actorID, en); !errors.Is(err, translation.ErrNotFound) {
		t.Errorf("got %v", err)
	}

	rows, err := db.QueryContext(ctx, `
		SELECT concat_ws(' ', action, subject_type, subject_id, entity, COALESCE(entity_id::text, '-'), metadata::text)
		FROM audit_logs WHERE actor_type = 'staff' AND actor_id = $1 ORDER BY id
	`, actorID)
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
		got = append(got, event)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	want := []string{
		`contacts_page_updated contacts_page 1 contacts_page 1 {"changed_fields": ["office_hours", "office_note", "directions_html", "outreach_html"]}`,
		`translation_updated contacts_page 1 translation - {"language": "en", "changed_fields": ["office_note", "directions_html", "source_hash"]}`,
		`translation_updated contacts_page 1 translation - {"language": "en", "changed_fields": ["directions_html"]}`,
		`translation_published contacts_page 1 translation - {"language": "en"}`,
		`contacts_page_updated contacts_page 1 contacts_page 1 {"changed_fields": ["office_note"]}`,
		`translation_updated contacts_page 1 translation - {"language": "en", "changed_fields": ["source_hash"]}`,
		`translation_unpublished contacts_page 1 translation - {"language": "en"}`,
		`translation_deleted contacts_page 1 translation - {"language": "en"}`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got events %q, want %q", got, want)
	}
}
