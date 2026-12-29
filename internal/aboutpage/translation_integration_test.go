//go:build integration

package aboutpage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/testenv"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

// setAsideTranslations removes the stored translations for the test and puts
// them back unchanged afterwards.
func setAsideTranslations(t *testing.T, db *sql.DB) {
	t.Helper()
	ctx := context.Background()
	var saved string
	if err := db.QueryRowContext(ctx, `SELECT COALESCE(json_agg(t), '[]')::text FROM about_page_translations t`).Scan(&saved); err != nil {
		t.Fatalf("snapshot translations: %v", err)
	}
	t.Cleanup(func() {
		if _, err := db.ExecContext(ctx, `DELETE FROM about_page_translations`); err != nil {
			t.Errorf("clean translations: %v", err)
		}
		if _, err := db.ExecContext(ctx, `
			INSERT INTO about_page_translations SELECT * FROM json_populate_recordset(NULL::about_page_translations, $1::json)
		`, saved); err != nil {
			t.Errorf("restore translations %s: %v", saved, err)
		}
	})
	if _, err := db.ExecContext(ctx, `DELETE FROM about_page_translations`); err != nil {
		t.Fatalf("set translations aside: %v", err)
	}
}

func TestTranslationConstraintsAgainstPostgres(t *testing.T) {
	db := testenv.Postgres(t)
	ctx := context.Background()
	for name, stmt := range map[string]string{
		"Czech":               `INSERT INTO about_page_translations (about_page_id, language, source_hash) VALUES (1, 'cs', 'x')`,
		"unknown page":        `INSERT INTO about_page_translations (about_page_id, language, source_hash) VALUES (2, 'en', 'x')`,
		"missing hash":        `INSERT INTO about_page_translations (about_page_id, language) VALUES (1, 'en')`,
		"labels not an array": `INSERT INTO about_page_translations (about_page_id, language, source_hash, stats_labels) VALUES (1, 'en', 'x', '{}')`,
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

// Drives a translation from a draft to its deletion against the local
// database. The page, its translations and this run's staff and audit rows
// are restored or deleted afterwards.
func TestTranslationLifecycleAgainstPostgres(t *testing.T) {
	db := testenv.Postgres(t)
	ctx := context.Background()

	var row string
	if err := db.QueryRowContext(ctx, `SELECT row_to_json(p)::text FROM about_page p WHERE id = 1`).Scan(&row); err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	setAsideTranslations(t, db)
	var actorID int
	if err := db.QueryRowContext(ctx, `INSERT INTO staff (full_name, email, password) VALUES ('Synthetic', $1, 'x') RETURNING id`,
		"about-translation-it-"+strconv.FormatInt(time.Now().UnixNano(), 36)+"@example.invalid").Scan(&actorID); err != nil {
		t.Fatalf("insert staff: %v", err)
	}
	t.Cleanup(func() {
		if _, err := db.ExecContext(ctx, `
			UPDATE about_page p
			SET text_html = s.text_html, stats_year = s.stats_year, stats = s.stats, photo_key = s.photo_key, photo_alt = s.photo_alt, updated_at = s.updated_at
			FROM json_populate_record(NULL::about_page, $1::json) s WHERE p.id = 1
		`, row); err != nil {
			t.Errorf("restore row %s: %v", row, err)
		}
		for _, q := range []string{
			`DELETE FROM audit_logs WHERE actor_type = 'staff' AND actor_id = $1`,
			`DELETE FROM staff WHERE id = $1`,
		} {
			if _, err := db.ExecContext(ctx, q, actorID); err != nil {
				t.Errorf("cleanup: %v", err)
			}
		}
	})

	svc := NewService(db, audit.NewService(db)).WithPhotoStore(newFakeStore())
	en := translation.English
	must := func(p *AboutPage, err error) *Translation {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return p.Translations[en]
	}
	outdated := func() bool {
		t.Helper()
		p, err := svc.GetAdmin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return translation.IsOutdated(p.Translations[en].SourceHash, sourceHash(p))
	}
	unavailable := func(when string) {
		t.Helper()
		if _, err := svc.GetPublic(ctx, en); !errors.Is(err, translation.ErrNotAvailable) {
			t.Fatalf("%s: expected ErrNotAvailable, got %v", when, err)
		}
	}

	if _, err := svc.Update(ctx, actorID, Patch{
		TextHTML: ptr("<p>Syntetický</p>"), StatsYearSet: true, StatsYear: ptr(2024),
		Stats: &[]Stat{{Value: "12 345", Label: "první"}, {Value: "4,5", Label: "druhý"}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetPhoto(ctx, actorID, testPNG(t), ptr("Místnost")); err != nil {
		t.Fatal(err)
	}
	unavailable("without a translation")

	in := TranslationInput{
		TextHTML:    ptr("<p>[WORKING DRAFT] Synthetic</p>"),
		StatsLabels: &[]StatLabel{{SourceLabel: "první", Label: "first"}, {SourceLabel: "druhý", Label: ""}},
		PhotoAlt:    ptr("Room"),
	}
	if tr := must(svc.UpdateTranslation(ctx, actorID, en, in)); tr.PublishedAt != nil || len(tr.StatsLabels) != 1 {
		t.Fatalf("unexpected draft %+v", tr)
	}
	unavailable("draft")
	if _, err := svc.PublishTranslation(ctx, actorID, en); fieldErrors(t, err)["text_html"] != translation.MsgWorkingText {
		t.Fatalf("the marker must block publishing, got %v", err)
	}
	in.TextHTML = ptr("<p>Synthetic</p>")
	must(svc.UpdateTranslation(ctx, actorID, en, in))
	if tr := must(svc.PublishTranslation(ctx, actorID, en)); tr.PublishedAt == nil {
		t.Fatal("expected a published translation")
	}

	p, err := svc.GetPublic(ctx, en)
	if err != nil || p.TextHTML != "<p>Synthetic</p>" || p.PhotoAlt != "Room" || p.PhotoKey == nil ||
		!slices.Equal(p.Stats, []Stat{{Value: "12,345", Label: "first"}}) {
		t.Fatalf("unexpected English page %+v, %v", p, err)
	}

	// Reordering keeps the translation up to date, a new text does not.
	if _, err := svc.Update(ctx, actorID, Patch{Stats: &[]Stat{{Value: "5", Label: "druhý"}, {Value: "6", Label: "první"}}}); err != nil {
		t.Fatal(err)
	}
	if outdated() {
		t.Error("new values and order must not make the translation outdated")
	}
	if _, err := svc.Update(ctx, actorID, Patch{TextHTML: ptr("<p>Změněný</p>")}); err != nil {
		t.Fatal(err)
	}
	if !outdated() {
		t.Error("a changed Czech text must make the translation outdated")
	}
	if _, err := svc.GetPublic(ctx, en); err != nil {
		t.Errorf("an outdated translation stays public, got %v", err)
	}
	must(svc.UpdateTranslation(ctx, actorID, en, in))
	if outdated() {
		t.Error("saving must confirm the translation")
	}

	// A new photo clears the English alt text, so the photo leaves the page.
	if _, err := svc.SetPhoto(ctx, actorID, testPNG(t), nil); err != nil {
		t.Fatal(err)
	}
	if p, err := svc.GetPublic(ctx, en); err != nil || p.PhotoKey != nil {
		t.Errorf("expected no photo without an English alt text, got %+v, %v", p, err)
	}

	must(svc.UnpublishTranslation(ctx, actorID, en))
	unavailable("unpublished")
	if tr := must(svc.DeleteTranslation(ctx, actorID, en)); tr != nil {
		t.Errorf("expected no translation, got %+v", tr)
	}
	if p, err := svc.GetPublic(ctx, translation.Czech); err != nil || p.TextHTML != "<p>Změněný</p>" {
		t.Errorf("the Czech page must stay, got %+v, %v", p, err)
	}

	rows, err := db.QueryContext(ctx, `
		SELECT action, subject_type, subject_id, entity, entity_id, metadata::text
		FROM audit_logs WHERE actor_type = 'staff' AND actor_id = $1 AND entity = 'translation' ORDER BY id
	`, actorID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var action, subject, entity, metadata string
		var subjectID, entityID sql.NullInt64
		if err := rows.Scan(&action, &subject, &subjectID, &entity, &entityID, &metadata); err != nil {
			t.Fatal(err)
		}
		if subject != "about_page" || subjectID.Int64 != 1 || entityID.Valid {
			t.Errorf("%s: unexpected subject %s/%v or entity ID %v", action, subject, subjectID, entityID)
		}
		var m struct {
			Language string   `json:"language"`
			Fields   []string `json:"changed_fields"`
		}
		if err := json.Unmarshal([]byte(metadata), &m); err != nil || m.Language != "en" {
			t.Errorf("%s: unexpected metadata %s", action, metadata)
		}
		for _, f := range m.Fields {
			action += " " + f
		}
		got = append(got, action)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"translation_updated text_html stats_labels photo_alt source_hash",
		"translation_updated text_html",
		"translation_published",
		"translation_updated source_hash",
		"translation_updated photo_alt",
		"translation_unpublished",
		"translation_deleted",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got events %q, want %q", got, want)
	}
}
