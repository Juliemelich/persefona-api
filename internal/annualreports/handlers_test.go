package annualreports

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Juliemelich/persefona-api/internal/auth"
	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/files"
	"github.com/Juliemelich/persefona-api/internal/files/pdftest"
	"github.com/Juliemelich/persefona-api/internal/staff"
	"github.com/Juliemelich/persefona-api/internal/storage"
)

const (
	testFilesBaseURL = "https://api.example.com/files"
	testFileKey      = "annual-reports/7/0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a.pdf"
	testActorID      = 3
)

// fakeService records what the handlers pass and returns fixed results.
type fakeService struct {
	reports   []*AnnualReport
	report    *AnnualReport
	err       error
	checkErr  error
	year      *int
	pdfData   []byte
	pdfSHA    string
	setCalled bool
	calls     []string
}

func (f *fakeService) ListPublished(context.Context) ([]*AnnualReport, error) {
	return f.reports, f.err
}
func (f *fakeService) List(context.Context) ([]*AnnualReport, error) { return f.reports, f.err }
func (f *fakeService) GetByID(context.Context, int) (*AnnualReport, error) {
	return f.report, f.err
}
func (f *fakeService) Create(_ context.Context, actorID int, year *int) (*AnnualReport, error) {
	f.calls = append(f.calls, "create")
	f.year = year
	return f.report, f.actorErr(actorID)
}
func (f *fakeService) UpdateYear(_ context.Context, actorID, _ int, year *int) (*AnnualReport, error) {
	f.calls = append(f.calls, "update")
	f.year = year
	return f.report, f.actorErr(actorID)
}
func (f *fakeService) CheckUpload(context.Context, int) error { return f.checkErr }
func (f *fakeService) SetFile(_ context.Context, actorID, _ int, pdf PDF) (*AnnualReport, error) {
	f.setCalled = true
	f.pdfData, _ = io.ReadAll(pdf.Reader())
	f.pdfSHA = pdf.SHA256()
	return f.report, f.actorErr(actorID)
}
func (f *fakeService) Publish(_ context.Context, actorID, _ int) (*AnnualReport, error) {
	f.calls = append(f.calls, "publish")
	return f.report, f.actorErr(actorID)
}
func (f *fakeService) Unpublish(_ context.Context, actorID, _ int) (*AnnualReport, error) {
	f.calls = append(f.calls, "unpublish")
	return f.report, f.actorErr(actorID)
}
func (f *fakeService) Delete(_ context.Context, actorID, _ int) error {
	f.calls = append(f.calls, "delete")
	return f.actorErr(actorID)
}

func (f *fakeService) actorErr(actorID int) error {
	if actorID != testActorID {
		return errors.New("wrong actor")
	}
	return f.err
}

func ptr[T any](v T) *T { return &v }

func draft() *AnnualReport {
	ts := time.Date(2026, 12, 23, 10, 0, 0, 0, time.FixedZone("CET", 3600))
	return &AnnualReport{ID: 7, AuthorID: testActorID, Year: 2024, CreatedAt: ts, UpdatedAt: ts}
}

func published() *AnnualReport {
	r := draft()
	r.FileKey = ptr(testFileKey)
	r.FileSizeBytes = ptr(int64(2457600))
	r.FileSHA256 = ptr("abc")
	r.PublishedAt = ptr(time.Date(2026, 12, 23, 11, 0, 0, 0, time.UTC))
	return r
}

type response struct {
	status int
	body   string
	header http.Header
}

func newRouter(svc service, actor *staff.Staff, tempDir string) func(method, path string, body io.Reader, contentType string) response {
	return newRouterWithStore(svc, actor, tempDir, &fakeStore{})
}

func newRouterWithStore(svc service, actor *staff.Staff, tempDir string, store files.ObjectReader) func(method, path string, body io.Reader, contentType string) response {
	h := NewHandlers(svc, files.NewURLBuilder(testFilesBaseURL), tempDir, store)
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if actor != nil {
				req = req.WithContext(auth.ContextWithStaff(req.Context(), actor))
			}
			next.ServeHTTP(w, req)
		})
	})
	r.Get("/v1/annual-reports", h.ListPublished)
	r.Get("/v1/admin/annual-reports", h.List)
	r.Post("/v1/admin/annual-reports", h.Create)
	r.Get("/v1/admin/annual-reports/{id}", h.Get)
	r.Get("/v1/admin/annual-reports/{id}/file", h.GetFile)
	r.Patch("/v1/admin/annual-reports/{id}", h.Update)
	r.Delete("/v1/admin/annual-reports/{id}", h.Delete)
	r.Post("/v1/admin/annual-reports/{id}/publish", h.Publish)
	r.Post("/v1/admin/annual-reports/{id}/unpublish", h.Unpublish)
	r.Put("/v1/admin/annual-reports/{id}/file", h.UploadFile)
	return func(method, path string, body io.Reader, contentType string) response {
		req := httptest.NewRequest(method, path, body)
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return response{status: rec.Code, body: rec.Body.String(), header: rec.Header()}
	}
}

func staffActor() *staff.Staff { return &staff.Staff{ID: testActorID} }

func keysOf(m map[string]any) string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return strings.Join(out, ",")
}

func TestListPublishedShape(t *testing.T) {
	do := newRouter(&fakeService{reports: []*AnnualReport{published()}}, nil, "")
	res := do(http.MethodGet, "/v1/annual-reports", nil, "")
	if res.status != http.StatusOK {
		t.Fatalf("status %d %s", res.status, res.body)
	}
	var out struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal([]byte(res.body), &out); err != nil || len(out.Data) != 1 {
		t.Fatalf("invalid body %q: %v", res.body, err)
	}
	item := out.Data[0]
	if got := keysOf(item); got != "file_size_bytes,file_url,id,published_at,title,year" {
		t.Fatalf("unexpected fields %s", got)
	}
	if item["id"] != "7" || item["year"] != float64(2024) || item["title"] != "Výroční zpráva 2024" ||
		item["file_url"] != testFilesBaseURL+"/"+testFileKey || item["file_size_bytes"] != float64(2457600) ||
		item["published_at"] != "2026-12-23T11:00:00Z" {
		t.Fatalf("unexpected item %v", item)
	}
	if strings.Contains(res.body, "abc") || strings.Contains(res.body, "sha") {
		t.Fatal("the SHA-256 must not be sent")
	}
}

func TestListPublishedInEnglishTranslatesOnlyTheTitle(t *testing.T) {
	svc := &fakeService{reports: []*AnnualReport{published()}}
	do := newRouter(svc, nil, "")
	czech := do(http.MethodGet, "/v1/annual-reports", nil, "")
	if res := do(http.MethodGet, "/v1/annual-reports?lang=cs", nil, ""); res.body != czech.body {
		t.Fatalf("lang=cs must equal the default, got %s", res.body)
	}
	res := do(http.MethodGet, "/v1/annual-reports?lang=en", nil, "")
	want := strings.ReplaceAll(czech.body, "Výroční zpráva 2024", "Annual report 2024")
	if res.status != http.StatusOK || res.body != want || want == czech.body {
		t.Fatalf("got %d %s", res.status, res.body)
	}
	for _, lang := range []string{"de", ""} {
		res := do(http.MethodGet, "/v1/annual-reports?lang="+lang, nil, "")
		if res.status != http.StatusBadRequest || strings.TrimSpace(res.body) != `{"message":"Unsupported language."}` {
			t.Errorf("lang=%q: got %d %s", lang, res.status, res.body)
		}
	}
}

func TestListPublishedEmptyIsArray(t *testing.T) {
	do := newRouter(&fakeService{reports: []*AnnualReport{}}, nil, "")
	if res := do(http.MethodGet, "/v1/annual-reports", nil, ""); res.status != http.StatusOK || res.body != "{\"data\":[]}\n" {
		t.Fatalf("expected empty array, got %d %q", res.status, res.body)
	}
}

func TestListPublishedFailsClosedWithoutFilesBaseURL(t *testing.T) {
	h := NewHandlers(&fakeService{reports: []*AnnualReport{published()}}, files.NewURLBuilder(""), "", nil)
	rec := httptest.NewRecorder()
	h.ListPublished(rec, httptest.NewRequest(http.MethodGet, "/v1/annual-reports", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 without PUBLIC_FILES_BASE_URL, got %d", rec.Code)
	}
}

func TestAdminShapeOfADraftWithoutFile(t *testing.T) {
	do := newRouter(&fakeService{report: draft()}, staffActor(), "")
	res := do(http.MethodGet, "/v1/admin/annual-reports/7", nil, "")
	var out struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal([]byte(res.body), &out); err != nil || res.status != http.StatusOK {
		t.Fatalf("status %d %q", res.status, res.body)
	}
	if got := keysOf(out.Data); got != "created_at,file_size_bytes,file_url,id,published_at,status,title,updated_at,year" {
		t.Fatalf("unexpected fields %s", got)
	}
	if out.Data["status"] != "draft" || out.Data["file_url"] != nil || out.Data["file_size_bytes"] != nil ||
		out.Data["published_at"] != nil || out.Data["created_at"] != "2026-12-23T09:00:00Z" {
		t.Fatalf("unexpected draft %v", out.Data)
	}
}

func TestCreateAndUpdatePassTheYear(t *testing.T) {
	svc := &fakeService{report: draft()}
	do := newRouter(svc, staffActor(), "")
	if res := do(http.MethodPost, "/v1/admin/annual-reports", strings.NewReader(`{"year":2024}`), "application/json"); res.status != http.StatusCreated {
		t.Fatalf("create: %d %s", res.status, res.body)
	}
	if svc.year == nil || *svc.year != 2024 {
		t.Fatalf("unexpected year %v", svc.year)
	}
	if res := do(http.MethodPatch, "/v1/admin/annual-reports/7", strings.NewReader(`{}`), "application/json"); res.status != http.StatusOK || svc.year != nil {
		t.Fatalf("update without year must reach the service as nil: %d %v", res.status, svc.year)
	}
	for _, body := range []string{`{"year":"2024"}`, `{"year":2024.5}`, `[]`, `{"year":2024}{}`} {
		if res := do(http.MethodPost, "/v1/admin/annual-reports", strings.NewReader(body), "application/json"); res.status != http.StatusBadRequest {
			t.Errorf("%s: expected 400, got %d", body, res.status)
		}
	}
}

func TestServiceErrorsMapToResponses(t *testing.T) {
	cases := []struct {
		err    error
		status int
		body   string
	}{
		{fieldError("year", msgYearDuplicate), http.StatusBadRequest, `{"field":"year","message":"An annual report for this year already exists."}`},
		{fieldError("file", msgFileRequired), http.StatusBadRequest, `{"field":"file","message":"Upload the PDF before publishing."}`},
		{ErrNotFound, http.StatusNotFound, "Annual report not found."},
		{ErrAlreadyPublished, http.StatusConflict, "Annual report is already published."},
		{ErrNotPublished, http.StatusConflict, "Annual report is not published."},
		{ErrStorageUnavailable, http.StatusServiceUnavailable, "File storage is temporarily unavailable."},
		{errors.New("pq: secret detail"), http.StatusInternalServerError, "Internal server error."},
	}
	for _, c := range cases {
		do := newRouter(&fakeService{report: draft(), err: c.err}, staffActor(), "")
		res := do(http.MethodPost, "/v1/admin/annual-reports/7/publish", nil, "")
		if res.status != c.status || !strings.Contains(res.body, c.body) || strings.Contains(res.body, "secret") {
			t.Errorf("%v: got %d %s", c.err, res.status, res.body)
		}
	}
}

func TestMutationsRequireStaffAndValidID(t *testing.T) {
	svc := &fakeService{report: draft()}
	do := newRouter(svc, nil, "")
	for _, path := range []string{"/v1/admin/annual-reports/7/publish", "/v1/admin/annual-reports/7/unpublish"} {
		if res := do(http.MethodPost, path, nil, ""); res.status != http.StatusUnauthorized {
			t.Errorf("%s: expected 401, got %d", path, res.status)
		}
	}
	if res := do(http.MethodDelete, "/v1/admin/annual-reports/7", nil, ""); res.status != http.StatusUnauthorized {
		t.Errorf("delete: expected 401, got %d", res.status)
	}
	if len(svc.calls) != 0 {
		t.Fatalf("service must not be called, got %v", svc.calls)
	}

	do = newRouter(svc, staffActor(), "")
	for _, id := range []string{"0", "-1", "abc", "99999999999"} {
		if res := do(http.MethodDelete, "/v1/admin/annual-reports/"+id, nil, ""); res.status != http.StatusBadRequest {
			t.Errorf("id %s: expected 400, got %d", id, res.status)
		}
	}
	if res := do(http.MethodDelete, "/v1/admin/annual-reports/7", nil, ""); res.status != http.StatusNoContent {
		t.Fatalf("delete: expected 204, got %d", res.status)
	}
}

func multipartBody(t *testing.T, field string, data []byte, extra map[string]string) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range extra {
		_ = mw.WriteField(k, v)
	}
	if field != "" {
		fw, err := mw.CreateFormFile(field, "Interní poznámky Novák.pdf")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fw.Write(data)
	}
	_ = mw.Close()
	return &buf, mw.FormDataContentType()
}

func TestUploadStreamsACheckedPDFToTheService(t *testing.T) {
	dir := t.TempDir()
	svc := &fakeService{report: published()}
	do := newRouter(svc, staffActor(), dir)
	data := pdftest.PDF(pdftest.Options{Lines: []string{"Test"}})
	body, ct := multipartBody(t, "file", data, map[string]string{"note": "ignored"})

	res := do(http.MethodPut, "/v1/admin/annual-reports/7/file", body, ct)
	if res.status != http.StatusOK {
		t.Fatalf("status %d %s", res.status, res.body)
	}
	if !bytes.Equal(svc.pdfData, data) || len(svc.pdfSHA) != 64 {
		t.Fatal("the service must receive the uploaded bytes and their SHA-256")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("temporary files left behind: %d", len(entries))
	}
	if strings.Contains(res.body, "Novák") {
		t.Fatal("the original file name must not be returned")
	}
}

func TestUploadRejectsBadFilesWithFieldErrors(t *testing.T) {
	valid := pdftest.PDF(pdftest.Options{})
	cases := map[string]struct {
		field string
		data  []byte
		want  string
	}{
		"missing part": {"", nil, files.MsgFileMissing},
		"other field":  {"document", valid, files.MsgFileMissing},
		"empty file":   {"file", []byte{}, files.MsgFileInvalid},
		"not a PDF":    {"file", []byte("\x89PNG\r\n\x1a\n rest"), files.MsgFileInvalid},
		"encrypted":    {"file", pdftest.PDF(pdftest.Options{Encrypt: true}), files.MsgFileEncrypted},
		"too large":    {"file", pdftest.PDF(pdftest.Options{Size: files.MaxPDFBytes + 1}), files.MsgFileTooLarge},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			svc := &fakeService{report: draft()}
			do := newRouter(svc, staffActor(), dir)
			body, ct := multipartBody(t, c.field, c.data, nil)
			res := do(http.MethodPut, "/v1/admin/annual-reports/7/file", body, ct)
			var out domain.ValidationErrorResponse
			_ = json.Unmarshal([]byte(res.body), &out)
			if res.status != http.StatusBadRequest || len(out.Errors) != 1 || out.Errors[0].Field != "file" || out.Errors[0].Message != c.want {
				t.Fatalf("expected 400 on file %q, got %d %s", c.want, res.status, res.body)
			}
			if svc.setCalled {
				t.Fatal("the service must not store a rejected file")
			}
			if entries, _ := os.ReadDir(dir); len(entries) != 0 {
				t.Fatalf("temporary files left behind: %d", len(entries))
			}
		})
	}
}

func TestUploadNotMultipart(t *testing.T) {
	do := newRouter(&fakeService{report: draft()}, staffActor(), t.TempDir())
	res := do(http.MethodPut, "/v1/admin/annual-reports/7/file", strings.NewReader("%PDF-1.7"), "application/pdf")
	if res.status != http.StatusBadRequest || !strings.Contains(res.body, `"field":"file"`) {
		t.Fatalf("expected 400 on file, got %d %s", res.status, res.body)
	}
}

// truncatedBody sends the start of a multipart upload and then fails like a
// dropped connection.
type truncatedBody struct {
	data []byte
}

func (b *truncatedBody) Read(p []byte) (int, error) {
	if len(b.data) == 0 {
		return 0, io.ErrUnexpectedEOF
	}
	n := copy(p, b.data)
	b.data = b.data[n:]
	return n, nil
}

func TestUploadInterruptedLeavesNothing(t *testing.T) {
	dir := t.TempDir()
	svc := &fakeService{report: draft()}
	do := newRouter(svc, staffActor(), dir)
	body, ct := multipartBody(t, "file", pdftest.PDF(pdftest.Options{Size: 200 << 10}), nil)
	res := do(http.MethodPut, "/v1/admin/annual-reports/7/file", &truncatedBody{data: body.Bytes()[:100<<10]}, ct)
	if res.status != http.StatusBadRequest || !strings.Contains(res.body, files.MsgFileInterrupted) {
		t.Fatalf("expected interrupted upload, got %d %s", res.status, res.body)
	}
	if svc.setCalled {
		t.Fatal("an interrupted upload must not reach the service")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("temporary files left behind: %d", len(entries))
	}
}

func TestUploadChecksBeforeReadingTheBody(t *testing.T) {
	for _, c := range []struct {
		err    error
		status int
	}{{ErrNotFound, http.StatusNotFound}, {ErrStorageUnavailable, http.StatusServiceUnavailable}} {
		svc := &fakeService{checkErr: c.err}
		do := newRouter(svc, staffActor(), t.TempDir())
		body, ct := multipartBody(t, "file", pdftest.PDF(pdftest.Options{}), nil)
		if res := do(http.MethodPut, "/v1/admin/annual-reports/7/file", body, ct); res.status != c.status || svc.setCalled {
			t.Fatalf("%v: expected %d without storing, got %d", c.err, c.status, res.status)
		}
	}
}

type fakeStore struct {
	objects map[string]string
}

func (f *fakeStore) Get(_ context.Context, key string) (*storage.Object, error) {
	body, ok := f.objects[key]
	if !ok {
		return nil, storage.ErrNotFound
	}
	return &storage.Object{Body: io.NopCloser(strings.NewReader(body)), Size: int64(len(body))}, nil
}

func TestGetFileStreamsADraftToStaffWithoutCaching(t *testing.T) {
	report := published()
	report.PublishedAt = nil // a draft
	store := &fakeStore{objects: map[string]string{testFileKey: "%PDF-1.7 draft"}}
	do := newRouterWithStore(&fakeService{report: report}, staffActor(), "", store)

	res := do(http.MethodGet, "/v1/admin/annual-reports/7/file", nil, "")
	if res.status != http.StatusOK || res.body != "%PDF-1.7 draft" {
		t.Fatalf("unexpected response %d %q", res.status, res.body)
	}
	for name, want := range map[string]string{
		"Content-Type":                 "application/pdf",
		"Content-Disposition":          `inline; filename="vyrocni-zprava-2024.pdf"`,
		"X-Content-Type-Options":       "nosniff",
		"Content-Security-Policy":      "default-src 'none'; frame-ancestors 'none'",
		"Cross-Origin-Resource-Policy": "same-site",
		"Cache-Control":                "no-store",
	} {
		if got := res.header.Get(name); got != want {
			t.Errorf("%s: expected %q, got %q", name, want, got)
		}
	}
}

func TestGetFileErrors(t *testing.T) {
	store := &fakeStore{objects: map[string]string{testFileKey: "%PDF"}}
	if res := newRouterWithStore(&fakeService{report: published()}, nil, "", store)(http.MethodGet, "/v1/admin/annual-reports/7/file", nil, ""); res.status != http.StatusUnauthorized {
		t.Fatalf("expected 401 without session, got %d", res.status)
	}
	if res := newRouterWithStore(&fakeService{report: draft()}, staffActor(), "", store)(http.MethodGet, "/v1/admin/annual-reports/7/file", nil, ""); res.status != http.StatusNotFound || !strings.Contains(res.body, "Annual report has no file.") {
		t.Fatalf("expected 404 without a file, got %d %s", res.status, res.body)
	}
	if res := newRouterWithStore(&fakeService{err: ErrNotFound}, staffActor(), "", store)(http.MethodGet, "/v1/admin/annual-reports/7/file", nil, ""); res.status != http.StatusNotFound {
		t.Fatalf("expected 404 for a missing report, got %d", res.status)
	}
	if res := newRouterWithStore(&fakeService{report: published()}, staffActor(), "", nil)(http.MethodGet, "/v1/admin/annual-reports/7/file", nil, ""); res.status != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 without storage, got %d", res.status)
	}
}
