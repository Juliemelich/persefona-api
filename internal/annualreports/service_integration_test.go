//go:build integration

package annualreports

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/files"
	"github.com/Juliemelich/persefona-api/internal/files/pdftest"
)

// Run with: make test-integration (needs a migrated local database).
// The service commits its own transactions, so the test works on years
// 1991–1999 (before the organisation was founded, so no real report uses them), and deletes its own reports, audit
// rows and staff account afterwards.

// memoryStore is a fake object store that keeps objects in memory.
type memoryStore struct {
	mu      sync.Mutex
	objects map[string][]byte
	failPut bool
}

func (m *memoryStore) PutStream(_ context.Context, key string, r io.Reader, size int64, contentType string) error {
	if m.failPut {
		return errors.New("storage down")
	}
	if contentType != "application/pdf" {
		return errors.New("unexpected content type")
	}
	b, err := io.ReadAll(r)
	if err != nil || int64(len(b)) != size {
		return errors.New("size mismatch")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.objects[key] = b
	return nil
}

func (m *memoryStore) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.objects, key)
	return nil
}

func (m *memoryStore) keys() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, 0, len(m.objects))
	for k := range m.objects {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

type testPDF struct{ data []byte }

func (p testPDF) Reader() io.Reader { return bytes.NewReader(p.data) }
func (p testPDF) Size() int64       { return int64(len(p.data)) }
func (p testPDF) SHA256() string {
	sum := sha256.Sum256(p.data)
	return hex.EncodeToString(sum[:])
}

func newPDF(line string) testPDF {
	return testPDF{data: pdftest.PDF(pdftest.Options{Lines: []string{line}})}
}

// failingAudit fails every event, to prove an audit failure rolls back.
type failingAudit struct{}

func (failingAudit) LogEvent(context.Context, database.Querier, audit.AuditLog) (*audit.AuditLog, error) {
	return nil, errors.New("audit down")
}

func setup(t *testing.T) (*sql.DB, int) {
	t.Helper()
	dsn := os.Getenv("DB_CONNECTION_STRING")
	if dsn == "" {
		t.Skip("DB_CONNECTION_STRING not set")
	}
	db, err := database.OpenLocalDB(dsn, os.LookupEnv)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	ctx := context.Background()
	var taken int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM annual_reports WHERE year BETWEEN 1991 AND 1999`).Scan(&taken); err != nil {
		t.Fatalf("count: %v", err)
	}
	if taken > 0 {
		t.Skip("database already has reports for the test years 1991–1999")
	}
	var staffID int
	if err := db.QueryRowContext(ctx, `
		INSERT INTO staff (full_name, email, password) VALUES ('Test', 'annual-reports-integration@example.invalid', 'x') RETURNING id
	`).Scan(&staffID); err != nil {
		t.Fatalf("insert staff: %v", err)
	}
	t.Cleanup(func() {
		_, _ = db.ExecContext(ctx, `DELETE FROM audit_logs WHERE subject_type = 'annual_report' AND subject_id IN (SELECT id FROM annual_reports WHERE author_id = $1)`, staffID)
		_, _ = db.ExecContext(ctx, `DELETE FROM annual_reports WHERE author_id = $1`, staffID)
		_, _ = db.ExecContext(ctx, `DELETE FROM staff WHERE id = $1`, staffID)
		_ = db.Close()
	})
	return db, staffID
}

func auditActions(t *testing.T, db *sql.DB, id int) []string {
	t.Helper()
	rows, err := db.Query(`
		SELECT action || ':' || entity || ':' || COALESCE(entity_id::text, '') || ':' || metadata::text
		FROM audit_logs WHERE subject_type = 'annual_report' AND subject_id = $1 ORDER BY id
	`, id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var s string
		_ = rows.Scan(&s)
		out = append(out, s)
	}
	return out
}

func validationField(err error) string {
	var v *ValidationError
	if errors.As(err, &v) && len(v.Errors) == 1 {
		return v.Errors[0].Field + ": " + v.Errors[0].Message
	}
	return ""
}

func TestAnnualReportLifecycle(t *testing.T) {
	db, actor := setup(t)
	ctx := context.Background()
	store := &memoryStore{objects: map[string][]byte{}}
	svc := NewService(db, audit.NewService(db)).WithFileStore(store)

	r, err := svc.Create(ctx, actor, ptr(1991))
	if err != nil || r.Status() != StatusDraft || r.FileKey != nil {
		t.Fatalf("create: %+v, %v", r, err)
	}
	id := r.ID

	// A second report for the same year is rejected.
	if _, err := svc.Create(ctx, actor, ptr(1991)); validationField(err) != "year: "+msgYearDuplicate {
		t.Fatalf("expected duplicate year, got %v", err)
	}
	// Publishing needs the file.
	if _, err := svc.Publish(ctx, actor, id); validationField(err) != "file: "+msgFileRequired {
		t.Fatalf("expected file required, got %v", err)
	}

	// Year change; the same year again changes nothing and logs nothing.
	if r, err = svc.UpdateYear(ctx, actor, id, ptr(1992)); err != nil || r.Year != 1992 {
		t.Fatalf("update: %+v, %v", r, err)
	}
	if _, err = svc.UpdateYear(ctx, actor, id, ptr(1992)); err != nil {
		t.Fatal(err)
	}

	first := newPDF("first")
	if r, err = svc.SetFile(ctx, actor, id, first); err != nil {
		t.Fatalf("upload: %v", err)
	}
	firstKey := *r.FileKey
	if !files.IsPublicFileKey(firstKey) || *r.FileSizeBytes != first.Size() || *r.FileSHA256 != first.SHA256() {
		t.Fatalf("unexpected file fields %+v", r)
	}
	// A draft's file is not public.
	if _, err := svc.LookupFile(ctx, firstKey); !errors.Is(err, files.ErrFileNotFound) {
		t.Fatalf("a draft's file must not be served publicly, got %v", err)
	}

	if r, err = svc.Publish(ctx, actor, id); err != nil || r.Status() != StatusPublished {
		t.Fatalf("publish: %+v, %v", r, err)
	}
	info, err := svc.LookupFile(ctx, firstKey)
	if err != nil || info.DownloadName != "vyrocni-zprava-1992.pdf" || info.SHA256 != first.SHA256() {
		t.Fatalf("lookup: %+v, %v", info, err)
	}
	if _, err := svc.Publish(ctx, actor, id); !errors.Is(err, ErrAlreadyPublished) {
		t.Fatalf("expected ErrAlreadyPublished, got %v", err)
	}
	list, err := svc.ListPublished(ctx)
	if err != nil || !containsReport(list, id) {
		t.Fatalf("published report missing from the public list: %v", err)
	}

	// Replacing the file of a published report: new key, old object gone,
	// old key no longer served.
	second := newPDF("second")
	if r, err = svc.SetFile(ctx, actor, id, second); err != nil {
		t.Fatalf("replace: %v", err)
	}
	if *r.FileKey == firstKey || r.Status() != StatusPublished {
		t.Fatalf("replacement must get a new key and keep the report published: %+v", r)
	}
	if got := store.keys(); len(got) != 1 || got[0] != *r.FileKey {
		t.Fatalf("only the new object may remain, got %v", got)
	}
	if _, err := svc.LookupFile(ctx, firstKey); !errors.Is(err, files.ErrFileNotFound) {
		t.Fatalf("the replaced key must not be served, got %v", err)
	}

	if r, err = svc.Unpublish(ctx, actor, id); err != nil || r.Status() != StatusDraft {
		t.Fatalf("unpublish: %+v, %v", r, err)
	}
	if _, err := svc.LookupFile(ctx, *r.FileKey); !errors.Is(err, files.ErrFileNotFound) {
		t.Fatalf("an unpublished report's file must not be served publicly, got %v", err)
	}
	if _, err := svc.Unpublish(ctx, actor, id); !errors.Is(err, ErrNotPublished) {
		t.Fatalf("expected ErrNotPublished, got %v", err)
	}

	if err := svc.Delete(ctx, actor, id); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if got := store.keys(); len(got) != 0 {
		t.Fatalf("the object must be deleted after the report, got %v", got)
	}
	if _, err := svc.GetByID(ctx, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
	// The year is free again after the delete.
	if _, err := svc.Create(ctx, actor, ptr(1992)); err != nil {
		t.Fatalf("year must be free after delete: %v", err)
	}

	want := []string{
		`annual_report_created:annual_report:ID:{"year": 1991}`,
		`annual_report_updated:annual_report:ID:{"changed_fields": ["year"]}`,
		`annual_report_file_uploaded:annual_report:ID:{"replaced": false, "size_bytes": ` + itoa(first.Size()) + `}`,
		`annual_report_published:annual_report:ID:{}`,
		`annual_report_file_uploaded:annual_report:ID:{"replaced": true, "size_bytes": ` + itoa(second.Size()) + `}`,
		`annual_report_unpublished:annual_report:ID:{}`,
		`annual_report_deleted:annual_report:ID:{"was_published": false}`,
	}
	got := auditActions(t, db, id)
	if len(got) != len(want) {
		t.Fatalf("audit events:\n%v", got)
	}
	for i := range want {
		if w := replaceID(want[i], id); got[i] != w {
			t.Errorf("event %d: want %s, got %s", i, w, got[i])
		}
	}
}

func TestFailedUploadAndFailedAuditLeaveNothing(t *testing.T) {
	db, actor := setup(t)
	ctx := context.Background()
	store := &memoryStore{objects: map[string][]byte{}}
	svc := NewService(db, audit.NewService(db)).WithFileStore(store)
	r, err := svc.Create(ctx, actor, ptr(1993))
	if err != nil {
		t.Fatal(err)
	}

	store.failPut = true
	if _, err := svc.SetFile(ctx, actor, r.ID, newPDF("x")); !errors.Is(err, ErrStorageUnavailable) {
		t.Fatalf("expected ErrStorageUnavailable, got %v", err)
	}
	store.failPut = false

	// An audit failure rolls the change back and deletes the new object.
	failing := NewService(db, failingAudit{}).WithFileStore(store)
	if _, err := failing.SetFile(ctx, actor, r.ID, newPDF("x")); err == nil {
		t.Fatal("expected the audit failure")
	}
	if got := store.keys(); len(got) != 0 {
		t.Fatalf("the object of a rolled back upload must be deleted, got %v", got)
	}
	current, err := svc.GetByID(ctx, r.ID)
	if err != nil || current.FileKey != nil {
		t.Fatalf("the report must stay without a file: %+v, %v", current, err)
	}
	if _, err := failing.Publish(ctx, actor, r.ID); err == nil {
		t.Fatal("expected an error")
	}
	if _, err := failing.Create(ctx, actor, ptr(1994)); err == nil {
		t.Fatal("expected the audit failure on create")
	}
	if taken, _ := NewRepository().YearTaken(ctx, db, 1994, 0); taken {
		t.Fatal("a create whose audit failed must be rolled back")
	}

	// Deleted reports cannot get a file.
	if err := svc.Delete(ctx, actor, r.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetFile(ctx, actor, r.ID, newPDF("x")); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	if got := store.keys(); len(got) != 0 {
		t.Fatalf("no object may remain, got %v", got)
	}
}

func TestConcurrentUploadsKeepExactlyOneObject(t *testing.T) {
	db, actor := setup(t)
	ctx := context.Background()
	store := &memoryStore{objects: map[string][]byte{}}
	svc := NewService(db, audit.NewService(db)).WithFileStore(store)
	r, err := svc.Create(ctx, actor, ptr(1995))
	if err != nil {
		t.Fatal(err)
	}

	const uploads = 4
	var wg sync.WaitGroup
	errs := make(chan error, uploads)
	for i := range uploads {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := svc.SetFile(ctx, actor, r.ID, newPDF("upload "+itoa(int64(i))))
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("upload: %v", err)
		}
	}

	current, err := svc.GetByID(ctx, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := store.keys(); len(got) != 1 || got[0] != *current.FileKey {
		t.Fatalf("exactly the current object must remain, got %v (current %s)", got, *current.FileKey)
	}
	if sum := sha256.Sum256(store.objects[*current.FileKey]); hex.EncodeToString(sum[:]) != *current.FileSHA256 {
		t.Fatal("stored SHA-256 must match the current object")
	}
	var replaced int
	if err := db.QueryRow(`
		SELECT count(*) FROM audit_logs WHERE subject_type = 'annual_report' AND subject_id = $1
		AND action = 'annual_report_file_uploaded'
	`, r.ID).Scan(&replaced); err != nil || replaced != uploads {
		t.Fatalf("expected %d upload events, got %d (%v)", uploads, replaced, err)
	}
}

func TestConcurrentCreateOfTheSameYear(t *testing.T) {
	db, actor := setup(t)
	ctx := context.Background()
	svc := NewService(db, audit.NewService(db))

	var wg sync.WaitGroup
	results := make(chan error, 4)
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := svc.Create(ctx, actor, ptr(1996))
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	ok, dup := 0, 0
	for err := range results {
		switch {
		case err == nil:
			ok++
		case validationField(err) == "year: "+msgYearDuplicate:
			dup++
		default:
			t.Fatalf("unexpected error %v", err)
		}
	}
	if ok != 1 || dup != 3 {
		t.Fatalf("expected one create and three duplicates, got %d and %d", ok, dup)
	}
}

func TestTableConstraints(t *testing.T) {
	db, actor := setup(t)
	ctx := context.Background()
	for name, query := range map[string]string{
		"published without file": `INSERT INTO annual_reports (author_id, year, published_at) VALUES ($1, 1997, NOW())`,
		"key without size":       `INSERT INTO annual_reports (author_id, year, file_key) VALUES ($1, 1997, 'k')`,
		"year out of range":      `INSERT INTO annual_reports (author_id, year) VALUES ($1, 1989)`,
	} {
		if _, err := db.ExecContext(ctx, query, actor); err == nil {
			t.Errorf("%s must be rejected", name)
		}
	}
}

func containsReport(list []*AnnualReport, id int) bool {
	for _, r := range list {
		if r.ID == id {
			return true
		}
	}
	return false
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func replaceID(s string, id int) string {
	return strings.Replace(s, ":ID:", ":"+strconv.Itoa(id)+":", 1)
}
