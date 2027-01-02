//go:build integration

package courses

import (
	"context"
	"testing"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/testenv"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

// Run with: make test-integration
func TestWorkingTextNeverReachesThePublicCourse(t *testing.T) {
	db := testenv.Postgres(t)
	ctx := context.Background()
	var actorID int
	if err := db.QueryRowContext(ctx, `
		INSERT INTO staff (full_name, email, password) VALUES ('Test', 'courses-marker@example.invalid', 'x') RETURNING id
	`).Scan(&actorID); err != nil {
		t.Fatalf("insert staff: %v", err)
	}
	courseID := 0
	t.Cleanup(func() {
		for _, q := range []struct {
			sql string
			id  int
		}{
			{`DELETE FROM audit_logs WHERE subject_type = 'course' AND subject_id = $1`, courseID},
			{`DELETE FROM courses WHERE id = $1`, courseID},
			{`DELETE FROM staff WHERE id = $1`, actorID},
		} {
			if _, err := db.ExecContext(ctx, q.sql, q.id); err != nil {
				t.Errorf("cleanup: %v", err)
			}
		}
	})

	svc := NewService(db, audit.NewService(db))
	in := Input{
		Title: "Kurz se značkou", Field: "Právo", Lead: "[PRACOVNÍ TEXT] Věta", Hours: "8 hodin",
		DetailLead: "Anotace", Lektor: "Lektorka", Program: []ProgramBlock{{No: "01", Title: "Úvod"}},
	}
	c, err := svc.Create(ctx, actorID, in)
	if err != nil {
		t.Fatalf("a draft may hold the marker: %v", err)
	}
	courseID = c.ID

	want := "lead=" + translation.MsgWorkingText
	_, err = svc.Publish(ctx, actorID, c.ID)
	if got := fieldsOf(t, err); got != want {
		t.Fatalf("publish: got %q", got)
	}
	marked := in
	in.Lead = "Věta"
	if _, err = svc.Update(ctx, actorID, c.ID, in); err != nil {
		t.Fatalf("update: %v", err)
	}
	if _, err = svc.Publish(ctx, actorID, c.ID); err != nil {
		t.Fatalf("publish without the marker: %v", err)
	}
	_, err = svc.Update(ctx, actorID, c.ID, marked)
	if got := fieldsOf(t, err); got != want {
		t.Errorf("update of a published course: got %q", got)
	}
}
