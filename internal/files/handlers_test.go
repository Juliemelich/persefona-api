package files

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/Juliemelich/persefona-api/internal/storage"
)

const testKey = "annual-reports/7/" + testUUID + ".pdf"

type fakeStore struct {
	objects map[string]string
	err     error
	gets    int
}

func (f *fakeStore) Get(_ context.Context, key string) (*storage.Object, error) {
	f.gets++
	if f.err != nil {
		return nil, f.err
	}
	body, ok := f.objects[key]
	if !ok {
		return nil, storage.ErrNotFound
	}
	return &storage.Object{Body: io.NopCloser(strings.NewReader(body)), Size: int64(len(body)), ContentType: "text/html", ETag: "s3-etag"}, nil
}

type fakeLookup struct {
	files map[string]*FileInfo
	err   error
}

func (f *fakeLookup) LookupFile(_ context.Context, key string) (*FileInfo, error) {
	if f.err != nil {
		return nil, f.err
	}
	info, ok := f.files[key]
	if !ok {
		return nil, ErrFileNotFound
	}
	return info, nil
}

func serve(h *Handlers, path string, header http.Header) *httptest.ResponseRecorder {
	r := chi.NewRouter()
	r.Get("/files/*", h.Get)
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for k, v := range header {
		req.Header[k] = v
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func newTestHandlers() (*Handlers, *fakeStore) {
	store := &fakeStore{objects: map[string]string{testKey: "%PDF-1.7 bytes"}}
	lookup := &fakeLookup{files: map[string]*FileInfo{testKey: {DownloadName: "vyrocni-zprava-2024.pdf", SHA256: "abc123"}}}
	return NewHandlers(store, lookup), store
}

func TestGetServesThePDFInlineWithSecurityHeaders(t *testing.T) {
	h, _ := newTestHandlers()
	rec := serve(h, "/files/"+testKey, nil)
	if rec.Code != http.StatusOK || rec.Body.String() != "%PDF-1.7 bytes" {
		t.Fatalf("unexpected response %d %q", rec.Code, rec.Body.String())
	}
	for name, want := range map[string]string{
		"Content-Type":                 "application/pdf",
		"Content-Disposition":          `inline; filename="vyrocni-zprava-2024.pdf"`,
		"X-Content-Type-Options":       "nosniff",
		"Content-Security-Policy":      "default-src 'none'; frame-ancestors 'none'",
		"Cross-Origin-Resource-Policy": "same-site",
		"Cache-Control":                "public, max-age=31536000, immutable",
		"ETag":                         `"abc123"`,
		"Content-Length":               "14",
	} {
		if got := rec.Header().Get(name); got != want {
			t.Errorf("%s: expected %q, got %q", name, want, got)
		}
	}
}

func TestGetReturns304ForAMatchingETagWithoutReadingStorage(t *testing.T) {
	h, store := newTestHandlers()
	for _, inm := range []string{`"abc123"`, `W/"abc123"`, `"other", "abc123"`, `*`} {
		rec := serve(h, "/files/"+testKey, http.Header{"If-None-Match": {inm}})
		if rec.Code != http.StatusNotModified || rec.Body.Len() != 0 {
			t.Fatalf("%s: expected 304 without body, got %d", inm, rec.Code)
		}
		if rec.Header().Get("ETag") != `"abc123"` || rec.Header().Get("Content-Disposition") == "" {
			t.Fatalf("%s: 304 must carry the ETag and file headers", inm)
		}
	}
	if store.gets != 0 {
		t.Fatalf("a 304 must not read storage, read %d times", store.gets)
	}
	if rec := serve(h, "/files/"+testKey, http.Header{"If-None-Match": {`"old"`}}); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for a stale ETag, got %d", rec.Code)
	}
}

func TestGetRejectsKeysOutsideTheAllowlist(t *testing.T) {
	h, store := newTestHandlers()
	for _, path := range []string{
		"/files/articles/7/" + testUUID + "/card.jpg",
		"/files/annual-reports/7/" + testUUID + ".PDF",
		"/files/annual-reports/7/../7/" + testUUID + ".pdf",
		"/files/secret.txt",
	} {
		if rec := serve(h, path, nil); rec.Code != http.StatusNotFound {
			t.Errorf("%s: expected 404, got %d", path, rec.Code)
		}
	}
	if store.gets != 0 {
		t.Fatal("storage must not be read for keys outside the allowlist")
	}
}

func TestGetNotFoundForUnknownKeysAndMissingObjects(t *testing.T) {
	h, store := newTestHandlers()
	other := "annual-reports/8/" + testUUID + ".pdf"
	if rec := serve(h, "/files/"+other, nil); rec.Code != http.StatusNotFound || store.gets != 0 {
		t.Fatalf("a key no report owns must be 404 without reading storage, got %d", rec.Code)
	}
	delete(store.objects, testKey)
	if rec := serve(h, "/files/"+testKey, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for a missing object, got %d", rec.Code)
	}
}

func TestGetErrors(t *testing.T) {
	h := NewHandlers(nil, &fakeLookup{})
	if rec := serve(h, "/files/"+testKey, nil); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 without storage, got %d", rec.Code)
	}

	h = NewHandlers(&fakeStore{err: storage.ErrUnavailable}, &fakeLookup{files: map[string]*FileInfo{testKey: {DownloadName: "x.pdf"}}})
	rec := serve(h, "/files/"+testKey, nil)
	if rec.Code != http.StatusServiceUnavailable || strings.Contains(rec.Body.String(), testKey) {
		t.Fatalf("expected generic 503, got %d %q", rec.Code, rec.Body.String())
	}

	h = NewHandlers(&fakeStore{}, &fakeLookup{err: errors.New("db down")})
	rec = serve(h, "/files/"+testKey, nil)
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "db down") {
		t.Fatalf("expected generic 500, got %d %q", rec.Code, rec.Body.String())
	}
}

type prefixLookup string

func (p prefixLookup) LookupFile(context.Context, string) (*FileInfo, error) {
	return &FileInfo{DownloadName: string(p)}, nil
}

func TestLookupByPrefixAsksTheOwnerOfTheKey(t *testing.T) {
	lookup := LookupByPrefix{"annual-reports": prefixLookup("report"), "documents": prefixLookup("document")}
	for key, want := range map[string]string{"annual-reports/7/x.pdf": "report", "documents/7/x.pdf": "document"} {
		if info, err := lookup.LookupFile(context.Background(), key); err != nil || info.DownloadName != want {
			t.Errorf("%s: got %+v, %v", key, info, err)
		}
	}
	if _, err := lookup.LookupFile(context.Background(), "other/7/x.pdf"); !errors.Is(err, ErrFileNotFound) {
		t.Errorf("expected ErrFileNotFound, got %v", err)
	}
}
