//go:build integration

package courses

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/Juliemelich/persefona-api/internal/database"
)

// Run with: DB_CONNECTION_STRING=postgres://...@localhost:5434/... go test -tags integration ./internal/courses/...
// Everything runs in one transaction that is rolled back. The test needs a
// migrated local database without published courses.
func TestRepositoryAgainstPostgres(t *testing.T) {
	dsn := os.Getenv("DB_CONNECTION_STRING")
	if dsn == "" {
		t.Skip("DB_CONNECTION_STRING not set")
	}
	db, err := database.OpenLocalDB(dsn, os.LookupEnv)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	ctx := context.Background()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	t.Cleanup(func() { _ = tx.Rollback() })

	var existing int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM courses WHERE published_at IS NOT NULL AND deleted_at IS NULL`).Scan(&existing); err != nil {
		t.Fatalf("count: %v", err)
	}
	if existing > 0 {
		t.Skip("database already has published courses")
	}

	var authorID int
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO staff (full_name, email, password) VALUES ('Test', 'courses-integration@example.invalid', 'x') RETURNING id
	`).Scan(&authorID); err != nil {
		t.Fatalf("insert staff: %v", err)
	}

	// Inserted out of order; draft and deleted rows sit between published ones
	// so filtering after pagination would be visible.
	insert := func(slug string, position int, state string, meta, program string) {
		t.Helper()
		published, deleted := "NULL", "NULL"
		switch state {
		case "published":
			published = "NOW()"
		case "deleted":
			published, deleted = "NOW()", "NOW()"
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO courses (author_id, slug, field, title, lead, hours, meta, detail_lead, for_whom, outcome, program, lektor,
				position, published_at, first_published_at, deleted_at)
			VALUES ($1, $2, 'PRÁVO', 'Titulek '||$2, 'Lead '||$2, '8 vyučovacích hodin', $3::text[], 'Anotace', '{}', '{}', $4::jsonb,
				'Lektorka', $5, `+published+`, `+published+`, `+deleted+`)
		`, authorID, slug, meta, program, position)
		if err != nil {
			t.Fatalf("insert %s: %v", slug, err)
		}
	}
	insert("c-third", 2, "published", "{}", "[]")
	insert("a-first", 0, "published", `{"8 hodin","Akreditace"}`, `[{"no":"01","title":"Úvod","text":"A"},{"no":"02","title":"Závěr","text":"B"}]`)
	insert("draft", 1, "draft", "{}", "[]")
	insert("deleted", 1, "deleted", "{}", "[]")
	insert("b-second", 1, "published", "{}", "[]")
	insert("d-fourth-same-position", 2, "published", "{}", "[]")

	repo := NewRepository(db)
	slugs := func(limit, offset int) string {
		t.Helper()
		list, err := repo.ListPublished(ctx, tx, limit, offset)
		if err != nil {
			t.Fatalf("list: %v", err)
		}
		out := make([]string, 0, len(list))
		for _, c := range list {
			out = append(out, c.Slug)
		}
		return strings.Join(out, ",")
	}

	if got := slugs(100, 0); got != "a-first,b-second,c-third,d-fourth-same-position" {
		t.Errorf("unexpected public order %q", got)
	}
	if got := slugs(2, 1); got != "b-second,c-third" {
		t.Errorf("unexpected page %q", got)
	}
	if got := slugs(10, 4); got != "" {
		t.Errorf("expected empty page, got %q", got)
	}

	c, err := repo.GetPublishedBySlug(ctx, tx, "a-first")
	if err != nil {
		t.Fatalf("detail: %v", err)
	}
	if c.Title != "Titulek a-first" || c.Hours != "8 vyučovacích hodin" || strings.Join(c.Meta, "|") != "8 hodin|Akreditace" ||
		len(c.Program) != 2 || c.Program[0] != (ProgramBlock{No: "01", Title: "Úvod", Text: "A"}) {
		t.Errorf("unexpected detail %+v", c)
	}
	if len(c.ForWhom) != 0 || len(c.Outcome) != 0 {
		t.Errorf("expected empty arrays, got %+v", c)
	}

	for _, slug := range []string{"draft", "deleted", "missing", "A-FIRST", "a-first "} {
		if _, err := repo.GetPublishedBySlug(ctx, tx, slug); !errors.Is(err, sql.ErrNoRows) {
			t.Errorf("%q: expected sql.ErrNoRows, got %v", slug, err)
		}
	}
}
