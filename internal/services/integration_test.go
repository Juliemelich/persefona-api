//go:build integration

package services

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

// Run with: DB_CONNECTION_STRING=postgres://...@localhost:5434/... go test -tags integration ./internal/services/...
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

func ptr[T any](v T) *T { return &v }

// Drives services and translations through the real service. The local
// services keep their relative order and their positions; the rows of this
// run are deleted afterwards.
func TestLifecycleAgainstPostgres(t *testing.T) {
	db := openIntegrationDB(t)
	ctx := context.Background()
	suffix := strconv.FormatInt(time.Now().UnixNano(), 36)

	var positions string
	if err := db.QueryRowContext(ctx, `SELECT COALESCE(json_agg(json_build_object('id', id, 'position', position)), '[]')::text FROM services`).Scan(&positions); err != nil {
		t.Fatal(err)
	}
	var actorID int
	if err := db.QueryRowContext(ctx, `INSERT INTO staff (full_name, email, password) VALUES ('Synthetic', $1, 'x') RETURNING id`,
		"services-it-"+suffix+"@example.invalid").Scan(&actorID); err != nil {
		t.Fatalf("insert staff: %v", err)
	}
	t.Cleanup(func() {
		for _, stmt := range []struct {
			sql string
			arg any
		}{
			{`DELETE FROM services WHERE author_id = $1`, actorID},
			{`UPDATE services s SET position = o.position FROM json_to_recordset($1::json) AS o(id int, position int) WHERE s.id = o.id`, positions},
			{`DELETE FROM audit_logs WHERE actor_type = 'staff' AND actor_id = $1`, actorID},
			{`DELETE FROM staff WHERE id = $1`, actorID},
		} {
			if _, err := db.ExecContext(ctx, stmt.sql, stmt.arg); err != nil {
				t.Errorf("restore %q: %v", stmt.sql, err)
			}
		}
	})

	svc := NewService(db, audit.NewService(db))
	en := translation.English
	must := func(s *HelpService, err error) *HelpService {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	input := func(group Group, title, description string) Input {
		return Input{Group: group, Content: Content{Title: title + " " + suffix, Description: description, Tags: []string{"a, \"b\"", "c"}}}
	}
	// public finds the service in the public list of lang.
	public := func(id int, lang translation.Language) *HelpService {
		t.Helper()
		list, err := svc.ListPublic(ctx, lang)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range list {
			if s.ID == id {
				return s
			}
		}
		return nil
	}

	first := must(svc.Create(ctx, actorID, input(GroupViolence, "První", "[PRACOVNÍ TEXT] Popis")))
	second := must(svc.Create(ctx, actorID, input(GroupViolence, "Druhá", "Popis")))
	if first.PublishedAt != nil || second.Position != first.Position+1 || !slices.Equal(first.Tags, []string{"a, \"b\"", "c"}) {
		t.Errorf("created %+v and %+v", first, second)
	}

	// The title is unique within the group, letter case aside.
	_, err := svc.Create(ctx, actorID, Input{Group: GroupViolence, Content: Content{Title: strings.ToUpper(first.Title)}})
	checkErrors(t, err, map[string]string{"title": titleTakenMessage})
	_, err = svc.Update(ctx, actorID, second.ID, Input{Group: GroupViolence, Content: Content{Title: first.Title}})
	checkErrors(t, err, map[string]string{"title": titleTakenMessage})

	// The marker blocks publishing until it is removed.
	_, err = svc.Publish(ctx, actorID, first.ID)
	checkErrors(t, err, map[string]string{"description": translation.MsgWorkingText})
	approved := input(GroupViolence, "První", "Popis")
	approved.DetailHTML = "<p>Podrobnosti</p>"
	must(svc.Update(ctx, actorID, first.ID, approved))
	must(svc.Update(ctx, actorID, first.ID, approved)) // no change, no event
	must(svc.Publish(ctx, actorID, first.ID))
	if _, err := svc.Publish(ctx, actorID, first.ID); !errors.Is(err, ErrAlreadyPublished) {
		t.Errorf("got %v", err)
	}
	if s := public(first.ID, translation.Czech); s == nil || s.DetailHTML != "<p>Podrobnosti</p>" {
		t.Errorf("published: %+v", s)
	}
	if public(second.ID, translation.Czech) != nil || public(first.ID, en) != nil {
		t.Error("a draft and a service without a translation must not be public")
	}
	_, err = svc.Update(ctx, actorID, first.ID, input(GroupViolence, "První", ""))
	checkErrors(t, err, map[string]string{"description": "Description is required for publishing."})

	// Translation.
	tr := TranslationInput{Title: ptr("First"), Eyebrow: ptr(""), Description: ptr("[WORKING DRAFT] Text"), Tags: &[]string{"x"}, DetailHTML: ptr("")}
	must(svc.UpdateTranslation(ctx, actorID, first.ID, en, tr))
	_, err = svc.PublishTranslation(ctx, actorID, first.ID, en)
	checkErrors(t, err, map[string]string{"description": translation.MsgWorkingText})
	tr.Description = ptr("Text")
	must(svc.UpdateTranslation(ctx, actorID, first.ID, en, tr))
	must(svc.PublishTranslation(ctx, actorID, first.ID, en))
	if s := public(first.ID, en); s == nil || s.Title != "First" || s.Description != "Text" {
		t.Errorf("translated: %+v", s)
	}

	// The order is checked against the group under lock.
	group, err := svc.repo.ListGroup(ctx, db, GroupViolence)
	if err != nil {
		t.Fatal(err)
	}
	order := []string{strconv.Itoa(second.ID), strconv.Itoa(first.ID)}
	for _, s := range group {
		if s.ID != first.ID && s.ID != second.ID {
			order = append(order, strconv.Itoa(s.ID))
		}
	}
	list, err := svc.Reorder(ctx, actorID, GroupViolence, order)
	if err != nil || len(list) != len(group) || list[0].ID != second.ID || list[1].ID != first.ID || list[1].Position != 1 {
		t.Fatalf("reordered %+v, %v", list, err)
	}
	if _, err := svc.Reorder(ctx, actorID, GroupViolence, order[1:]); !errors.Is(err, ErrOrderChanged) {
		t.Errorf("incomplete list: got %v", err)
	}
	_, err = svc.Reorder(ctx, actorID, GroupViolence, append([]string{"2147483647"}, order...))
	checkErrors(t, err, map[string]string{"ids": orderMessage})

	// Moving to the other group goes to its end and keeps it published.
	moved := approved
	moved.Group = GroupAnger
	s := must(svc.Update(ctx, actorID, first.ID, moved))
	anger, err := svc.repo.ListGroup(ctx, db, GroupAnger)
	if err != nil || anger[len(anger)-1].ID != first.ID || s.PublishedAt == nil {
		t.Errorf("moved %+v, %v", s, err)
	}
	if _, err := svc.Reorder(ctx, actorID, GroupViolence, order); !errors.Is(err, ErrOrderChanged) {
		t.Errorf("a moved service: got %v", err)
	}

	must(svc.UnpublishTranslation(ctx, actorID, first.ID, en))
	must(svc.DeleteTranslation(ctx, actorID, first.ID, en))
	if _, err := svc.DeleteTranslation(ctx, actorID, first.ID, en); !errors.Is(err, translation.ErrNotFound) {
		t.Errorf("got %v", err)
	}
	must(svc.Unpublish(ctx, actorID, first.ID))
	if err := svc.Delete(ctx, actorID, first.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GetByID(ctx, first.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted: got %v", err)
	}
	// A deleted service gives its title back.
	must(svc.Create(ctx, actorID, input(GroupAnger, "První", "")))

	rows, err := db.QueryContext(ctx, `
		SELECT concat_ws(' ', action, entity, CASE WHEN entity_id IS NULL THEN '-' WHEN entity_id = subject_id THEN 'same' ELSE 'other' END, metadata::text)
		FROM audit_logs WHERE actor_type = 'staff' AND actor_id = $1 AND subject_type = 'service' ORDER BY id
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
		`service_created service same {"group": "violence"}`,
		`service_created service same {"group": "violence"}`,
		`service_updated service same {"group": "violence", "changed_fields": ["description", "detail_html"]}`,
		`service_published service same {"group": "violence"}`,
		`translation_updated translation - {"language": "en", "changed_fields": ["title", "description", "tags", "source_hash"]}`,
		`translation_updated translation - {"language": "en", "changed_fields": ["description"]}`,
		`translation_published translation - {"language": "en"}`,
		`services_reordered service - {"ids": [` + strings.Join(order, ", ") + `], "count": ` + strconv.Itoa(len(order)) + `, "group": "violence"}`,
		`service_updated service same {"group": "anger", "changed_fields": ["group"]}`,
		`translation_unpublished translation - {"language": "en"}`,
		`translation_deleted translation - {"language": "en"}`,
		`service_unpublished service same {"group": "anger"}`,
		`service_deleted service same {"group": "anger", "was_published": false}`,
		`service_created service same {"group": "anger"}`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got events\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
