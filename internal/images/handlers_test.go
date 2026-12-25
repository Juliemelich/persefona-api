package images

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/Juliemelich/persefona-api/internal/storage"
)

type fakeReader struct {
	objects map[string]string
	err     error
	keys    []string
	closed  int
}

type trackingBody struct {
	io.Reader
	f *fakeReader
}

func (b trackingBody) Close() error { b.f.closed++; return nil }

func (f *fakeReader) Get(_ context.Context, key string) (*storage.Object, error) {
	f.keys = append(f.keys, key)
	if f.err != nil {
		return nil, f.err
	}
	body, ok := f.objects[key]
	if !ok {
		return nil, storage.ErrNotFound
	}
	return &storage.Object{
		Body:        trackingBody{strings.NewReader(body), f},
		Size:        int64(len(body)),
		ContentType: "application/octet-stream",
		ETag:        "abc123",
	}, nil
}

const publicKey = sampleKey + "/card.jpg"

func serveImage(h *Handlers, path string, headers map[string]string) *httptest.ResponseRecorder {
	r := chi.NewRouter()
	r.Get("/images/*", h.Get)
	req := httptest.NewRequest(http.MethodGet, path, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func TestImageHandlerStreamsAllowedVariantWithCacheHeaders(t *testing.T) {
	store := &fakeReader{objects: map[string]string{publicKey: "jpeg-bytes"}}
	rec := serveImage(NewHandlers(store), "/images/"+publicKey, nil)

	if rec.Code != http.StatusOK || rec.Body.String() != "jpeg-bytes" {
		t.Fatalf("expected 200 with body, got %d %q", rec.Code, rec.Body.String())
	}
	want := map[string]string{
		"Content-Type":           "image/jpeg",
		"Content-Length":         "10",
		"Cache-Control":          "public, max-age=31536000, immutable",
		"ETag":                   `"abc123"`,
		"X-Content-Type-Options": "nosniff",
	}
	for k, v := range want {
		if got := rec.Header().Get(k); got != v {
			t.Errorf("%s: expected %q, got %q", k, v, got)
		}
	}
	if len(store.keys) != 1 || store.keys[0] != publicKey || store.closed != 1 {
		t.Errorf("expected exactly one read of %q that is closed, got %v closed=%d", publicKey, store.keys, store.closed)
	}
}

func TestImageHandlerHonorsIfNoneMatch(t *testing.T) {
	store := &fakeReader{objects: map[string]string{publicKey: "jpeg-bytes"}}
	for _, inm := range []string{`"abc123"`, `W/"abc123"`, `"other", "abc123"`, `*`} {
		rec := serveImage(NewHandlers(store), "/images/"+publicKey, map[string]string{"If-None-Match": inm})
		if rec.Code != http.StatusNotModified || rec.Body.Len() != 0 {
			t.Errorf("%s: expected empty 304, got %d %q", inm, rec.Code, rec.Body.String())
		}
		if rec.Header().Get("ETag") != `"abc123"` || rec.Header().Get("Cache-Control") == "" {
			t.Errorf("%s: 304 must keep ETag and Cache-Control", inm)
		}
	}
	rec := serveImage(NewHandlers(store), "/images/"+publicKey, map[string]string{"If-None-Match": `"stale"`})
	if rec.Code != http.StatusOK {
		t.Errorf("non-matching If-None-Match: expected 200, got %d", rec.Code)
	}
}

func TestImageHandlerRejectsKeysOutsideTheAllowlistWithoutReading(t *testing.T) {
	store := &fakeReader{objects: map[string]string{"backups/db.sql": "secret"}}
	for _, path := range []string{
		"/images/backups/db.sql",
		"/images/" + sampleKey,
		"/images/" + sampleKey + "/original.jpg",
		"/images/articles/42/..%2F..%2Fbackups/card.jpg",
		"/images/" + strings.Replace(publicKey, "/card", "%2Fcard", 1),
		"/images/",
	} {
		rec := serveImage(NewHandlers(store), path, nil)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: expected 404, got %d", path, rec.Code)
		}
		if strings.Contains(rec.Body.String(), "secret") {
			t.Errorf("%s: leaked object", path)
		}
	}
	if len(store.keys) != 0 {
		t.Errorf("storage must not be read for disallowed keys, got %v", store.keys)
	}
}

func TestImageHandlerErrorsAreSafe(t *testing.T) {
	cases := map[string]struct {
		h    *Handlers
		want int
	}{
		"missing object":     {NewHandlers(&fakeReader{objects: map[string]string{}}), http.StatusNotFound},
		"storage failure":    {NewHandlers(&fakeReader{err: storage.ErrUnavailable}), http.StatusServiceUnavailable},
		"storage not set up": {NewHandlers(nil), http.StatusServiceUnavailable},
	}
	for name, tc := range cases {
		rec := serveImage(tc.h, "/images/"+publicKey, nil)
		if rec.Code != tc.want {
			t.Errorf("%s: expected %d, got %d", name, tc.want, rec.Code)
		}
		body := rec.Body.String()
		if !strings.Contains(body, `"message"`) || strings.Contains(body, "storage is unavailable") || strings.Contains(body, sampleKey) {
			t.Errorf("%s: unexpected error body %q", name, body)
		}
		if rec.Header().Get("Cache-Control") == "public, max-age=31536000, immutable" {
			t.Errorf("%s: errors must not be cached as immutable", name)
		}
	}
}

func TestImageHandlerServesLogosAsPNG(t *testing.T) {
	key := "funders/3/0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a/logo.png"
	store := &fakeReader{objects: map[string]string{key: "png-bytes"}}
	rec := serveImage(NewHandlers(store), "/images/"+key, nil)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("expected 200 image/png, got %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Error("expected nosniff")
	}
}
