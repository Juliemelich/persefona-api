//go:build integration

package educationpage

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/jpeg"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/testenv"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

type fakeStore struct{ objects map[string][]byte }

func (s *fakeStore) Put(_ context.Context, key string, data []byte, _ string) error {
	s.objects[key] = data
	return nil
}

func (s *fakeStore) Delete(_ context.Context, key string) error {
	delete(s.objects, key)
	return nil
}

var errAudit = errors.New("audit down")

type failingAudit struct{}

func (failingAudit) LogEvent(context.Context, database.Querier, audit.AuditLog) (*audit.AuditLog, error) {
	return nil, errAudit
}

const gpsText = "49.1951N 16.6068E"

// jpegWithGPS is a photo with an Exif segment that carries a position.
func jpegWithGPS(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 40, 30)), nil); err != nil {
		t.Fatal(err)
	}
	payload := "Exif\x00\x00II*\x00\x08\x00\x00\x00\x00\x00\x00\x00\x00\x00" + gpsText
	out := append([]byte{}, buf.Bytes()[:2]...)
	out = append(out, 0xFF, 0xE1)
	out = binary.BigEndian.AppendUint16(out, uint16(len(payload)+2))
	out = append(out, payload...)
	return append(out, buf.Bytes()[2:]...)
}

func TestLifecycleAgainstPostgres(t *testing.T) {
	db := testenv.Postgres(t)
	ctx := context.Background()

	var actorID int
	if err := db.QueryRowContext(ctx, `INSERT INTO staff (full_name, email, password) VALUES ('Synthetic', $1, 'x') RETURNING id`,
		"education-it-"+strconv.FormatInt(time.Now().UnixNano(), 36)+"@example.invalid").Scan(&actorID); err != nil {
		t.Fatalf("insert staff: %v", err)
	}
	t.Cleanup(func() {
		if _, err := db.ExecContext(ctx, `UPDATE education_page SET steps = '[]', photo_key = NULL, photo_alt = '', published_at = NULL, updated_at = created_at`); err != nil {
			t.Errorf("restore row: %v", err)
		}
		for _, q := range []string{`DELETE FROM audit_logs WHERE actor_type = 'staff' AND actor_id = $1`, `DELETE FROM staff WHERE id = $1`} {
			if _, err := db.ExecContext(ctx, q, actorID); err != nil {
				t.Errorf("cleanup: %v", err)
			}
		}
	})

	store := &fakeStore{objects: map[string][]byte{}}
	svc := NewService(db, audit.NewService(db)).WithPhotoStore(store)
	must := func(p *EducationPage, err error) *EducationPage {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return p
	}

	// The migration inserts an empty draft.
	if p := must(svc.Get(ctx)); len(p.Steps) != 0 || p.PhotoKey != nil || p.PublishedAt != nil {
		t.Fatalf("migrated row: %+v", p)
	}
	_, err := svc.Publish(ctx, actorID)
	checkErrors(t, err, map[string]string{"steps": contentNeededMessage})

	must(svc.Update(ctx, actorID, Patch{Steps: &[]Step{{"První", "[PRACOVNÍ TEXT] a"}, {"Druhý", "b"}}}))
	_, err = svc.Publish(ctx, actorID)
	checkErrors(t, err, map[string]string{"steps[0].text": translation.MsgWorkingText})
	approved := Patch{Steps: &[]Step{{"První", "a"}, {"Druhý", "b"}}}
	must(svc.Update(ctx, actorID, approved))
	must(svc.Update(ctx, actorID, approved)) // no change, no event

	// The alt text is required with every photo, before any processing.
	_, err = svc.SetPhoto(ctx, actorID, []byte("not an image"), " ")
	checkErrors(t, err, map[string]string{"photo_alt": photoAltRequiredMessage})
	first := must(svc.SetPhoto(ctx, actorID, jpegWithGPS(t), "Učebna"))
	if len(store.objects) != 2 {
		t.Fatalf("expected md and lg, got %d objects", len(store.objects))
	}
	for key, data := range store.objects {
		if !strings.HasPrefix(key, "pages/education/") {
			t.Errorf("unexpected key %q", key)
		}
		if bytes.Contains(data, []byte(gpsText)) || bytes.Contains(data, []byte("Exif")) {
			t.Errorf("%s: the position survived", key)
		}
	}
	// A draft is not public, its photo neither.
	if p := must(svc.GetPublic(ctx)); len(p.Steps) != 0 || p.PhotoKey != nil || p.PhotoAlt != "" {
		t.Errorf("public draft: %+v", p)
	}
	must(svc.Publish(ctx, actorID))
	if p := must(svc.GetPublic(ctx)); len(p.Steps) != 2 || p.PhotoKey == nil || p.PhotoAlt != "Učebna" {
		t.Errorf("published: %+v", p)
	}
	if _, err := svc.Publish(ctx, actorID); !errors.Is(err, ErrAlreadyPublished) {
		t.Errorf("got %v", err)
	}

	// Replacing the photo deletes the previous objects.
	second := must(svc.SetPhoto(ctx, actorID, jpegWithGPS(t), "Jiná učebna"))
	for key := range store.objects {
		if strings.HasPrefix(key, *first.PhotoKey) || !strings.HasPrefix(key, *second.PhotoKey) {
			t.Errorf("left %q", key)
		}
	}
	if p := must(svc.RemovePhoto(ctx, actorID)); p.PhotoKey != nil || p.PhotoAlt != "" || len(store.objects) != 0 {
		t.Errorf("after remove: %+v, %d objects", p, len(store.objects))
	}
	must(svc.RemovePhoto(ctx, actorID)) // nothing to remove, no event
	must(svc.Unpublish(ctx, actorID))
	if _, err := svc.Unpublish(ctx, actorID); !errors.Is(err, ErrNotPublished) {
		t.Errorf("got %v", err)
	}

	var got []string
	rows, err := db.QueryContext(ctx, `
		SELECT concat_ws(' ', action, subject_type, subject_id, entity, COALESCE(entity_id::text, '-'), metadata::text)
		FROM audit_logs WHERE actor_type = 'staff' AND actor_id = $1 ORDER BY id
	`, actorID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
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
		`education_page_updated education_page 1 education_page 1 {"changed_fields": ["steps"]}`,
		`education_page_updated education_page 1 education_page 1 {"changed_fields": ["steps"]}`,
		`education_page_photo_uploaded education_page 1 image - {"replaced": false, "alt_changed": true}`,
		`education_page_published education_page 1 education_page 1 {}`,
		`education_page_photo_uploaded education_page 1 image - {"replaced": true, "alt_changed": true}`,
		`education_page_photo_removed education_page 1 image - {}`,
		`education_page_unpublished education_page 1 education_page 1 {}`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got events\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestAuditFailureRollsBackAgainstPostgres(t *testing.T) {
	db := testenv.Postgres(t)
	ctx := context.Background()
	store := &fakeStore{objects: map[string][]byte{}}
	svc := NewService(db, failingAudit{}).WithPhotoStore(store)
	if _, err := svc.Update(ctx, 1, Patch{Steps: &[]Step{{"A", "a"}}}); !errors.Is(err, errAudit) {
		t.Fatalf("got %v", err)
	}
	if _, err := svc.SetPhoto(ctx, 1, jpegWithGPS(t), "Alt"); !errors.Is(err, errAudit) {
		t.Fatalf("got %v", err)
	}
	p, err := svc.Get(ctx)
	if err != nil || len(p.Steps) != 0 || p.PhotoKey != nil || len(store.objects) != 0 {
		t.Errorf("the change must be rolled back: %+v, %v, %d objects", p, err, len(store.objects))
	}
}
