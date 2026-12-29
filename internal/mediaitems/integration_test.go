//go:build integration

package mediaitems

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
	"github.com/Juliemelich/persefona-api/internal/translation"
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
		"media-it-"+run+"@example.invalid").Scan(&actorID); err != nil {
		t.Fatalf("insert staff: %v", err)
	}
	t.Cleanup(func() {
		for _, q := range []string{
			`DELETE FROM media_items WHERE author_id = $1`,
			`DELETE FROM audit_logs WHERE actor_type = 'staff' AND actor_id = $1`,
			`DELETE FROM staff WHERE id = $1`,
		} {
			if _, err := db.ExecContext(ctx, q, actorID); err != nil {
				t.Errorf("cleanup: %v", err)
			}
		}
	})

	svc := NewService(db, audit.NewService(db))
	must := func(i *Item, err error) *Item {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return i
	}
	content := func(name, date string) Content {
		return Content{Outlet: "Test", Title: name, Date: date, Kind: "Článek", URL: "https://example.com/" + run + "/" + name}
	}
	ids := func(list []*Item, err error) []int {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		out := []int{}
		for _, i := range list {
			out = append(out, i.ID)
		}
		return out
	}

	first := must(svc.Create(ctx, actorID, content("first", "2026-01-02")))
	if first.PublishedAt != nil || first.Content != content("first", "2026-01-02") {
		t.Errorf("created %+v", first)
	}
	must(svc.Update(ctx, actorID, first.ID, first.Content)) // no change, no event
	if got := ids(svc.ListPublished(ctx)); len(got) != 0 {
		t.Errorf("a draft is public: %v", got)
	}

	// Newest first by the date of the medium; the later record wins a tie.
	older := must(svc.Create(ctx, actorID, content("older", "2025-12-31")))
	sameDay := must(svc.Create(ctx, actorID, content("same-day", "2026-01-02")))
	for _, id := range []int{first.ID, older.ID, sameDay.ID} {
		must(svc.Publish(ctx, actorID, id))
	}
	if got, want := ids(svc.ListPublished(ctx)), []int{sameDay.ID, first.ID, older.ID}; !slices.Equal(got, want) {
		t.Errorf("got order %v, want %v", got, want)
	}
	if _, err := svc.Publish(ctx, actorID, first.ID); !errors.Is(err, ErrAlreadyPublished) {
		t.Errorf("got %v", err)
	}

	// The marker never becomes public.
	marked := first.Content
	marked.Title = translation.WorkingTextMarker + " a"
	_, err := svc.Update(ctx, actorID, first.ID, marked)
	checkErrors(t, err, map[string]string{"title": translation.MsgWorkingText})
	must(svc.Unpublish(ctx, actorID, first.ID))
	if _, err := svc.Unpublish(ctx, actorID, first.ID); !errors.Is(err, ErrNotPublished) {
		t.Errorf("got %v", err)
	}
	must(svc.Update(ctx, actorID, first.ID, marked))
	_, err = svc.Publish(ctx, actorID, first.ID)
	checkErrors(t, err, map[string]string{"title": translation.MsgWorkingText})

	// An address is listed once, the case of the host aside.
	taken := content("other", "2026-01-01")
	taken.URL = strings.Replace(first.URL, "example.com", "Example.COM", 1)
	_, err = svc.Create(ctx, actorID, taken)
	checkErrors(t, err, map[string]string{"url": urlTakenMessage})
	_, err = svc.Update(ctx, actorID, older.ID, taken)
	checkErrors(t, err, map[string]string{"url": urlTakenMessage})

	// A failed audit keeps everything as it was.
	failing := NewService(db, failingAudit{})
	before := ids(svc.List(ctx))
	if err := failing.Delete(ctx, actorID, first.ID); !errors.Is(err, errAudit) {
		t.Errorf("got %v", err)
	}
	if _, err := failing.Create(ctx, actorID, content("unlogged", "2026-01-01")); !errors.Is(err, errAudit) {
		t.Errorf("got %v", err)
	}
	if _, err := failing.Update(ctx, actorID, first.ID, content("unlogged", "2026-01-01")); !errors.Is(err, errAudit) {
		t.Errorf("got %v", err)
	}
	if _, err := failing.Unpublish(ctx, actorID, older.ID); !errors.Is(err, errAudit) {
		t.Errorf("got %v", err)
	}
	if after := ids(svc.List(ctx)); !slices.Equal(before, after) {
		t.Errorf("got %v, want %v", after, before)
	}
	if i := must(svc.GetByID(ctx, first.ID)); i.Content != marked {
		t.Errorf("after a failed audit: %+v", i)
	}
	if i := must(svc.GetByID(ctx, older.ID)); i.PublishedAt == nil {
		t.Error("unpublished without an audit event")
	}

	// Deleting hides a published item at once and frees its address.
	if err := svc.Delete(ctx, actorID, sameDay.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(ctx, actorID, sameDay.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted twice: got %v", err)
	}
	if _, err := svc.Update(ctx, actorID, sameDay.ID, sameDay.Content); !errors.Is(err, ErrNotFound) {
		t.Errorf("updated a deleted item: got %v", err)
	}
	if got := ids(svc.ListPublished(ctx)); !slices.Equal(got, []int{older.ID}) {
		t.Errorf("got %v", got)
	}
	must(svc.Create(ctx, actorID, sameDay.Content))

	rows, err := db.QueryContext(ctx, `
		SELECT concat_ws(' ', action, metadata::text)
		FROM audit_logs
		WHERE actor_type = 'staff' AND actor_id = $1 AND entity_id IN ($2, $3)
			AND subject_type = 'media_item' AND entity = 'media_item' AND subject_id = entity_id
		ORDER BY id
	`, actorID, first.ID, sameDay.ID)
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
		`media_item_created {}`,
		`media_item_created {}`,
		`media_item_published {}`,
		`media_item_published {}`,
		`media_item_unpublished {}`,
		`media_item_updated {"changed_fields": ["title"]}`,
		`media_item_deleted {"was_published": true}`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got events\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// The database itself refuses a link that is not https.
func TestAddressConstraintAgainstPostgres(t *testing.T) {
	db := testenv.Postgres(t)
	_, err := db.ExecContext(context.Background(), `
		INSERT INTO media_items (author_id, outlet, title, kind, published_on, url)
		VALUES (0, 'a', 'b', 'c', '2026-01-02', 'javascript:alert(1)')
	`)
	var pqErr *pq.Error
	if !errors.As(err, &pqErr) || pqErr.Code.Name() != "check_violation" {
		t.Errorf("got %v", err)
	}
}
