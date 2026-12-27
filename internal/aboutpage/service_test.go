package aboutpage

import (
	"bytes"
	"context"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"github.com/Juliemelich/persefona-api/internal/audit"
)

const (
	selectSQL    = `SELECT text_html, stats_year, stats, photo_key, photo_alt, created_at, updated_at FROM about_page WHERE id = \$1$`
	lockSQL      = `SELECT text_html, stats_year, stats, photo_key, photo_alt, created_at, updated_at FROM about_page WHERE id = \$1 FOR UPDATE`
	updateSQL    = `UPDATE about_page SET text_html = \$2, stats_year = \$3, stats = \$4, photo_alt = \$5, updated_at = NOW\(\) WHERE id = \$1`
	setPhotoSQL  = `UPDATE about_page SET photo_key = \$2, photo_alt = COALESCE\(\$3, photo_alt\), updated_at = NOW\(\) WHERE id = \$1`
	auditInsert  = `INSERT INTO audit_logs`
	clearAltsSQL = `UPDATE about_page_translations SET photo_alt = '', updated_at = NOW\(\) WHERE about_page_id = \$1 AND photo_alt <> '' RETURNING language`
	pageColumns  = "text_html,stats_year,stats,photo_key,photo_alt,created_at,updated_at"
	testFixedNow = 2026
)

type pageRow struct {
	text  string
	year  any
	stats string
	key   any
	alt   string
}

func (r pageRow) rows() *sqlmock.Rows {
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	return sqlmock.NewRows(strings.Split(pageColumns, ",")).AddRow(r.text, r.year, []byte(r.stats), r.key, r.alt, ts, ts)
}

func defaultRow() pageRow {
	return pageRow{text: "<p>Text</p>", year: int64(2020), stats: `[{"value":"458","label":"lidí"}]`, key: nil, alt: ""}
}

// auditArgs matches the audit insert of an about page event and records its
// metadata.
type auditMatch struct {
	action, entity string
	entityID       any
	metadata       map[string]any
}

func expectAudit(mock sqlmock.Sqlmock, m *auditMatch) {
	cols := []string{"id", "actor_type", "actor_id", "subject_type", "subject_id", "action", "entity", "entity_id", "metadata", "created_at"}
	mock.ExpectQuery(auditInsert).
		WithArgs("staff", testActorID, "about_page", ID, m.action, m.entity, m.entityID, metadataArg{m}, sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows(cols).AddRow(1, "staff", testActorID, "about_page", ID, m.action, m.entity, m.entityID, []byte("{}"), time.Now()))
}

type metadataArg struct{ m *auditMatch }

func (a metadataArg) Match(v driver.Value) bool {
	var b []byte
	switch x := v.(type) {
	case []byte:
		b = x
	case string:
		b = []byte(x)
	default:
		return false
	}
	return json.Unmarshal(b, &a.m.metadata) == nil
}

type valueArg struct{ fn func(driver.Value) bool }

func (a valueArg) Match(v driver.Value) bool { return a.fn(v) }

func newMockService(t *testing.T) (*Service, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unmet expectations: %v", err)
		}
		_ = db.Close()
	})
	svc := NewService(db, audit.NewService(db))
	svc.now = func() time.Time { return time.Date(testFixedNow, 6, 1, 0, 0, 0, 0, time.UTC) }
	return svc, mock
}

type fakeStore struct {
	mu      sync.Mutex
	objects map[string][]byte
	deleted []string
	putErr  error
}

func newFakeStore() *fakeStore { return &fakeStore{objects: map[string][]byte{}} }

func (s *fakeStore) Put(_ context.Context, key string, data []byte, contentType string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.putErr != nil {
		return s.putErr
	}
	if contentType != "image/jpeg" {
		return errors.New("unexpected content type")
	}
	s.objects[key] = data
	return nil
}

func (s *fakeStore) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.objects, key)
	s.deleted = append(s.deleted, key)
	return nil
}

func testPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 40, 30))
	for y := range 30 {
		for x := range 40 {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x * 6), G: uint8(y * 8), B: 90, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestUpdateLogsChangedFieldsInTheSameTransaction(t *testing.T) {
	svc, mock := newMockService(t)
	m := &auditMatch{action: "about_page_updated", entity: "about_page", entityID: ID}
	mock.ExpectBegin()
	mock.ExpectQuery(lockSQL).WithArgs(ID).WillReturnRows(defaultRow().rows())
	mock.ExpectExec(updateSQL).WithArgs(ID, "<p>Text</p>", 2021, "[{\"value\":\"1\u00a0000\",\"label\":\"a\"}]", "").WillReturnResult(sqlmock.NewResult(0, 1))
	expectAudit(mock, m)
	mock.ExpectQuery(selectSQL).WithArgs(ID).WillReturnRows(defaultRow().rows())
	expectTranslations(mock)
	mock.ExpectCommit()

	_, err := svc.Update(context.Background(), testActorID, Patch{StatsYearSet: true, StatsYear: ptr(2021), Stats: &[]Stat{{Value: "1 000", Label: "a"}}})
	if err != nil {
		t.Fatal(err)
	}
	fields, _ := m.metadata["changed_fields"].([]any)
	if len(fields) != 2 || fields[0] != "stats_year" || fields[1] != "stats" || len(m.metadata) != 1 {
		t.Fatalf("unexpected metadata %v", m.metadata)
	}
}

func TestUpdateUsesCurrentYearPlusOne(t *testing.T) {
	svc, mock := newMockService(t)
	mock.ExpectBegin()
	mock.ExpectQuery(lockSQL).WithArgs(ID).WillReturnRows(defaultRow().rows())
	mock.ExpectRollback()

	_, err := svc.Update(context.Background(), testActorID, Patch{StatsYearSet: true, StatsYear: ptr(testFixedNow + 2)})
	if got := fieldErrors(t, err)["stats_year"]; got != "Year must be between 1990 and 2027." {
		t.Fatalf("got %q", got)
	}
}

func TestUpdateWithoutChangesWritesNothing(t *testing.T) {
	svc, mock := newMockService(t)
	mock.ExpectBegin()
	mock.ExpectQuery(lockSQL).WithArgs(ID).WillReturnRows(defaultRow().rows())
	expectTranslations(mock)
	mock.ExpectCommit()

	p, err := svc.Update(context.Background(), testActorID, Patch{TextHTML: ptr(" <p>Text</p> "), Stats: &[]Stat{{Value: "458", Label: "lidí"}}})
	if err != nil || p.TextHTML != "<p>Text</p>" {
		t.Fatalf("got %v, %v", p, err)
	}
}

func TestUpdateAuditFailureRollsBack(t *testing.T) {
	svc, mock := newMockService(t)
	mock.ExpectBegin()
	mock.ExpectQuery(lockSQL).WithArgs(ID).WillReturnRows(defaultRow().rows())
	mock.ExpectExec(updateSQL).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(auditInsert).WillReturnError(errors.New("audit down"))
	mock.ExpectRollback()

	if _, err := svc.Update(context.Background(), testActorID, Patch{TextHTML: ptr("<p>Jiný</p>")}); err == nil {
		t.Fatal("expected the audit failure to fail the update")
	}
}

func TestSetPhotoWithoutAltRejectsBeforeProcessing(t *testing.T) {
	svc, mock := newMockService(t)
	store := newFakeStore()
	svc.WithPhotoStore(store)
	mock.ExpectQuery(selectSQL).WithArgs(ID).WillReturnRows(defaultRow().rows())

	_, err := svc.SetPhoto(context.Background(), testActorID, []byte("not even an image"), nil)
	if got := fieldErrors(t, err)["photo_alt"]; got != photoAltRequiredMessage {
		t.Fatalf("got %q (%v)", got, err)
	}
	if len(store.objects) != 0 {
		t.Fatal("nothing may be uploaded without alt text")
	}
}

func TestSetPhotoUploadsVariantsAndLogsFlags(t *testing.T) {
	svc, mock := newMockService(t)
	store := newFakeStore()
	svc.WithPhotoStore(store)
	old := "pages/about/11111111-1111-4111-8111-111111111111"
	current := defaultRow()
	current.key, current.alt = old, "Starý"

	m := &auditMatch{action: "about_page_photo_uploaded", entity: "image", entityID: nil}
	mock.ExpectQuery(selectSQL).WithArgs(ID).WillReturnRows(current.rows())
	mock.ExpectBegin()
	mock.ExpectQuery(lockSQL).WithArgs(ID).WillReturnRows(current.rows())
	mock.ExpectExec(setPhotoSQL).WithArgs(ID, valueArg{func(v driver.Value) bool {
		s, ok := v.(string)
		return ok && strings.HasPrefix(s, "pages/about/") && s != old
	}}, "Nový").WillReturnResult(sqlmock.NewResult(0, 1))
	expectAudit(mock, m)
	// The English alt text described the previous photo.
	alt := &auditMatch{action: "translation_updated", entity: "translation", entityID: nil}
	mock.ExpectQuery(clearAltsSQL).WithArgs(ID).WillReturnRows(sqlmock.NewRows([]string{"language"}).AddRow("en"))
	expectAudit(mock, alt)
	mock.ExpectQuery(selectSQL).WithArgs(ID).WillReturnRows(current.rows())
	expectTranslations(mock)
	mock.ExpectCommit()

	if _, err := svc.SetPhoto(context.Background(), testActorID, testPNG(t), ptr("  Nový ")); err != nil {
		t.Fatal(err)
	}
	if m.metadata["replaced"] != true || m.metadata["alt_changed"] != true || len(m.metadata) != 2 {
		t.Fatalf("unexpected metadata %v", m.metadata)
	}
	if fields, _ := alt.metadata["changed_fields"].([]any); alt.metadata["language"] != "en" || len(fields) != 1 || fields[0] != "photo_alt" || len(alt.metadata) != 2 {
		t.Fatalf("unexpected translation metadata %v", alt.metadata)
	}
	if len(store.objects) != 2 {
		t.Fatalf("expected md and lg, got %d objects", len(store.objects))
	}
	for key := range store.objects {
		if !strings.HasSuffix(key, "/md.jpg") && !strings.HasSuffix(key, "/lg.jpg") {
			t.Errorf("unexpected key %q", key)
		}
	}
	slices.Sort(store.deleted)
	if !slices.Equal(store.deleted, []string{old + "/lg.jpg", old + "/md.jpg"}) {
		t.Fatalf("previous objects must be deleted after commit, got %v", store.deleted)
	}
}

func TestSetPhotoFailedTransactionDeletesNewObjects(t *testing.T) {
	svc, mock := newMockService(t)
	store := newFakeStore()
	svc.WithPhotoStore(store)
	row := defaultRow()
	row.alt = "Alt"
	mock.ExpectQuery(selectSQL).WithArgs(ID).WillReturnRows(row.rows())
	mock.ExpectBegin()
	mock.ExpectQuery(lockSQL).WithArgs(ID).WillReturnRows(row.rows())
	mock.ExpectExec(setPhotoSQL).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(auditInsert).WillReturnError(errors.New("audit down"))
	mock.ExpectRollback()

	if _, err := svc.SetPhoto(context.Background(), testActorID, testPNG(t), nil); err == nil {
		t.Fatal("expected an error")
	}
	if len(store.objects) != 0 || len(store.deleted) != 2 {
		t.Fatalf("new objects must be removed, left %d, deleted %v", len(store.objects), store.deleted)
	}
}

func TestPhotoMutationsWithoutStorage(t *testing.T) {
	svc, _ := newMockService(t)
	if _, err := svc.SetPhoto(context.Background(), testActorID, nil, ptr("a")); !errors.Is(err, ErrStorageUnavailable) {
		t.Fatalf("got %v", err)
	}
	if _, err := svc.RemovePhoto(context.Background(), testActorID); !errors.Is(err, ErrStorageUnavailable) {
		t.Fatalf("got %v", err)
	}
}

func TestRemovePhotoWithoutPhotoIsNoOp(t *testing.T) {
	svc, mock := newMockService(t)
	store := newFakeStore()
	svc.WithPhotoStore(store)
	mock.ExpectBegin()
	mock.ExpectQuery(lockSQL).WithArgs(ID).WillReturnRows(defaultRow().rows())
	expectTranslations(mock)
	mock.ExpectCommit()

	p, err := svc.RemovePhoto(context.Background(), testActorID)
	if err != nil || p.PhotoKey != nil || len(store.deleted) != 0 {
		t.Fatalf("got %v, %v, deleted %v", p, err, store.deleted)
	}
}

func TestRemovePhotoKeepsAltAndDeletesAfterCommit(t *testing.T) {
	svc, mock := newMockService(t)
	store := newFakeStore()
	svc.WithPhotoStore(store)
	key := "pages/about/22222222-2222-4222-8222-222222222222"
	row := defaultRow()
	row.key, row.alt = key, "Alt"
	after := defaultRow()
	after.alt = "Alt"

	m := &auditMatch{action: "about_page_photo_removed", entity: "image", entityID: nil}
	mock.ExpectBegin()
	mock.ExpectQuery(lockSQL).WithArgs(ID).WillReturnRows(row.rows())
	mock.ExpectExec(setPhotoSQL).WithArgs(ID, nil, nil).WillReturnResult(sqlmock.NewResult(0, 1))
	expectAudit(mock, m)
	mock.ExpectQuery(selectSQL).WithArgs(ID).WillReturnRows(after.rows())
	expectTranslations(mock)
	mock.ExpectCommit()

	p, err := svc.RemovePhoto(context.Background(), testActorID)
	if err != nil || p.PhotoAlt != "Alt" || p.PhotoKey != nil {
		t.Fatalf("got %+v, %v", p, err)
	}
	if len(store.deleted) != 2 {
		t.Fatalf("expected both variants deleted, got %v", store.deleted)
	}
}
