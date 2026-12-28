//go:build integration

package aboutpage

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/richtext"
)

// Run with: DB_CONNECTION_STRING=postgres://...@localhost:5434/... go test -tags integration ./internal/aboutpage/...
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

// The migration inserts the single row with content the API itself would
// accept unchanged.
func TestMigrationRowAgainstPostgres(t *testing.T) {
	db := openIntegrationDB(t)
	ctx := context.Background()

	p, err := NewRepository().Get(ctx, db)
	if err != nil {
		t.Fatalf("the migration must insert the row: %v", err)
	}
	if clean, err := richtext.SanitizeAboutHTML(p.TextHTML); err != nil || clean != p.TextHTML || !richtext.HasText(p.TextHTML) {
		t.Fatalf("stored text is not sanitized text of the about profile: %q", p.TextHTML)
	}
	stats := slices.Clone(p.Stats)
	next, err := apply(p, Patch{TextHTML: &p.TextHTML, Stats: &stats, StatsYearSet: true, StatsYear: p.StatsYear, PhotoAlt: &p.PhotoAlt}, time.Now().Year()+1)
	if err != nil {
		t.Fatalf("stored content must pass the API validation: %v", err)
	}
	if changed := changedFields(p, next); len(changed) != 0 {
		t.Fatalf("stored content is not in its normalized form: %v", changed)
	}

	if p.CreatedAt.Equal(p.UpdatedAt) {
		// Untouched since the migration: the content moved from the website.
		if p.StatsYear == nil || *p.StatsYear != 2020 || len(p.Stats) != 4 || p.Stats[1].Value != "2\u00a0859" {
			t.Errorf("unexpected migrated figures %v %v", p.StatsYear, p.Stats)
		}
		if strings.Count(p.TextHTML, "<p>") != 4 || !strings.Contains(p.TextHTML, "v roce 2007") || !strings.HasSuffix(p.TextHTML, "<p>Jsme zapsaný spolek.</p>") {
			t.Errorf("unexpected migrated text %q", p.TextHTML)
		}
		if p.PhotoKey != nil || p.PhotoAlt != "" {
			t.Errorf("the migration must not set a photo")
		}
	}
}

func TestConstraintsAgainstPostgres(t *testing.T) {
	db := openIntegrationDB(t)
	ctx := context.Background()
	for name, stmt := range map[string]string{
		"second row":            `INSERT INTO about_page (id) VALUES (2)`,
		"duplicate row":         `INSERT INTO about_page (id) VALUES (1)`,
		"photo without alt":     `UPDATE about_page SET photo_key = 'pages/about/x', photo_alt = '  ' WHERE id = 1`,
		"figures without year":  `UPDATE about_page SET stats = '[{"value":"1","label":"a"}]', stats_year = NULL WHERE id = 1`,
		"year out of range":     `UPDATE about_page SET stats_year = 1989 WHERE id = 1`,
		"stats is not an array": `UPDATE about_page SET stats = '{}' WHERE id = 1`,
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

// Drives the real service against the local database with an in-memory
// object store. The page row is restored and this run's staff and audit rows
// are deleted afterwards.
func TestServiceLifecycleAgainstPostgres(t *testing.T) {
	db := openIntegrationDB(t)
	ctx := context.Background()

	var snapshot struct {
		text, alt, stats string
		year             sql.NullInt32
		key              sql.NullString
		updatedAt        time.Time
	}
	if err := db.QueryRowContext(ctx, `SELECT text_html, stats_year, stats::text, photo_key, photo_alt, updated_at FROM about_page WHERE id = 1`).
		Scan(&snapshot.text, &snapshot.year, &snapshot.stats, &snapshot.key, &snapshot.alt, &snapshot.updatedAt); err != nil {
		t.Fatalf("snapshot: %v", err)
	}

	setAsideTranslations(t, db)

	run := strconv.FormatInt(time.Now().UnixNano(), 36)
	var actorID int
	if err := db.QueryRowContext(ctx, `INSERT INTO staff (full_name, email, password) VALUES ('Synthetic', $1, 'x') RETURNING id`,
		"about-page-it-"+run+"@example.invalid").Scan(&actorID); err != nil {
		t.Fatalf("insert staff: %v", err)
	}
	t.Cleanup(func() {
		if _, err := db.ExecContext(ctx, `
			UPDATE about_page SET text_html = $1, stats_year = $2, stats = $3::jsonb, photo_key = $4, photo_alt = $5, updated_at = $6 WHERE id = 1
		`, snapshot.text, snapshot.year, snapshot.stats, snapshot.key, snapshot.alt, snapshot.updatedAt); err != nil {
			t.Errorf("restore row: %v", err)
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

	store := newFakeStore()
	svc := NewService(db, audit.NewService(db)).WithPhotoStore(store)

	if _, err := svc.Update(ctx, actorID, Patch{
		TextHTML: ptr("<p>Synthetic " + run + "</p>"), StatsYearSet: true, StatsYear: ptr(2024),
		Stats: &[]Stat{{Value: "12 345", Label: "Synthetic"}},
	}); err != nil {
		t.Fatalf("update: %v", err)
	}
	p, err := svc.GetAdmin(ctx)
	if err != nil || p.Stats[0].Value != "12\u00a0345" || *p.StatsYear != 2024 {
		t.Fatalf("unexpected page after update %+v, %v", p, err)
	}

	if _, err := svc.SetPhoto(ctx, actorID, testPNG(t), nil); err == nil {
		// Only possible when the snapshot already had an alt text.
		if strings.TrimSpace(snapshot.alt) == "" {
			t.Fatal("a photo without alt text must be rejected")
		}
	}
	if _, err := svc.SetPhoto(ctx, actorID, testPNG(t), ptr("Synthetic alt")); err != nil {
		t.Fatalf("upload: %v", err)
	}
	if _, err := svc.RemovePhoto(ctx, actorID); err != nil {
		t.Fatalf("remove: %v", err)
	}
	p, err = svc.GetAdmin(ctx)
	if err != nil || p.PhotoKey != nil || p.PhotoAlt != "Synthetic alt" || len(store.objects) != 0 {
		t.Fatalf("after remove: %+v, %v, %d objects", p, err, len(store.objects))
	}

	rows, err := db.QueryContext(ctx, `
		SELECT action, subject_type, subject_id, entity, entity_id, metadata::text
		FROM audit_logs WHERE actor_type = 'staff' AND actor_id = $1 ORDER BY id
	`, actorID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	type event struct {
		action, subject, entity, metadata string
		subjectID, entityID               sql.NullInt64
	}
	var events []event
	for rows.Next() {
		var e event
		if err := rows.Scan(&e.action, &e.subject, &e.subjectID, &e.entity, &e.entityID, &e.metadata); err != nil {
			t.Fatal(err)
		}
		events = append(events, e)
	}
	uploads := 1
	if strings.TrimSpace(snapshot.alt) != "" {
		uploads = 2
	}
	if len(events) != 2+uploads {
		t.Fatalf("expected %d events, got %+v", 2+uploads, events)
	}
	for _, e := range events {
		if e.subject != "about_page" || e.subjectID.Int64 != 1 {
			t.Errorf("%s: subject %s/%v", e.action, e.subject, e.subjectID)
		}
	}
	if e := events[0]; e.action != "about_page_updated" || e.entity != "about_page" || e.entityID.Int64 != 1 {
		t.Errorf("unexpected update event %+v", e)
	} else {
		var m map[string][]string
		if err := json.Unmarshal([]byte(e.metadata), &m); err != nil || !slices.Equal(m["changed_fields"], []string{"text_html", "stats_year", "stats"}) {
			t.Errorf("unexpected update metadata %s", e.metadata)
		}
	}
	upload := events[len(events)-2]
	if upload.action != "about_page_photo_uploaded" || upload.entity != "image" || upload.entityID.Valid ||
		!strings.Contains(upload.metadata, `"alt_changed": true`) || strings.Contains(upload.metadata, "pages/") {
		t.Errorf("unexpected upload event %+v", upload)
	}
	if e := events[len(events)-1]; e.action != "about_page_photo_removed" || e.entity != "image" || e.entityID.Valid || e.metadata != "{}" {
		t.Errorf("unexpected remove event %+v", e)
	}
}
