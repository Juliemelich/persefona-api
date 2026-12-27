package server

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

var adminAboutPageRoutes = []struct{ method, path string }{
	{http.MethodGet, "/v1/admin/about-page"},
	{http.MethodPatch, "/v1/admin/about-page"},
	{http.MethodPut, "/v1/admin/about-page/image"},
	{http.MethodDelete, "/v1/admin/about-page/image"},
	{http.MethodPut, "/v1/admin/about-page/translations/en"},
	{http.MethodDelete, "/v1/admin/about-page/translations/en"},
	{http.MethodPost, "/v1/admin/about-page/translations/en/publish"},
	{http.MethodPost, "/v1/admin/about-page/translations/en/unpublish"},
}

func TestAdminAboutPageRequiresAuthentication(t *testing.T) {
	h := newHarness(t)
	for _, route := range adminAboutPageRoutes {
		if res := h.do(route.method, route.path, `{}`, withXRW); res.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s %s: expected 401 without session, got %d", route.method, route.path, res.StatusCode)
		}
	}
}

func TestAdminAboutPageMutationsRequireXRequestedWith(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	for _, route := range adminAboutPageRoutes {
		if route.method == http.MethodGet {
			continue
		}
		if res := h.do(route.method, route.path, `{}`, session); res.StatusCode != http.StatusForbidden {
			t.Errorf("%s %s: expected 403 without X-Requested-With, got %d", route.method, route.path, res.StatusCode)
		}
	}
}

func TestAdminAboutPageReachesHandlersWhenAuthenticated(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	// Rejected by the handlers before any database access: an invalid body,
	// a missing image storage and an unsupported language.
	for _, tc := range []struct {
		method, path, body string
		status             int
	}{
		{http.MethodPatch, "/v1/admin/about-page", `[]`, http.StatusBadRequest},
		{http.MethodDelete, "/v1/admin/about-page/image", ``, http.StatusServiceUnavailable},
		{http.MethodPut, "/v1/admin/about-page/translations/en", `[]`, http.StatusBadRequest},
		{http.MethodDelete, "/v1/admin/about-page/translations/cs", ``, http.StatusBadRequest},
		{http.MethodPost, "/v1/admin/about-page/translations/de/publish", ``, http.StatusBadRequest},
		{http.MethodPost, "/v1/admin/about-page/translations/de/unpublish", ``, http.StatusBadRequest},
	} {
		res := h.do(tc.method, tc.path, tc.body, withXRW, session)
		if res.StatusCode != tc.status {
			t.Errorf("%s %s: expected %d, got %d %s", tc.method, tc.path, tc.status, res.StatusCode, res.Body)
		}
		if res.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("%s %s: admin responses must not be cached", tc.method, tc.path)
		}
	}
}

func TestPublicAboutPageNeedsNoSession(t *testing.T) {
	h := newHarness(t)
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	h.db.ExpectQuery(regexp.QuoteMeta(`SELECT text_html, stats_year, stats, photo_key, photo_alt, created_at, updated_at FROM about_page WHERE id = $1`)).
		WithArgs(1).
		WillReturnRows(sqlmock.NewRows([]string{"text_html", "stats_year", "stats", "photo_key", "photo_alt", "created_at", "updated_at"}).
			AddRow("<p>Text</p>", nil, []byte("[]"), nil, "Alt", ts, ts))

	res := h.do(http.MethodGet, "/v1/about-page", "")
	want := `{"data":{"text_html":"\u003cp\u003eText\u003c/p\u003e","stats_year":null,"stats":[],"photo_url":null,"photo_url_large":null,"photo_alt":null,"updated_at":"2026-01-02T03:04:05Z"}}`
	if res.StatusCode != http.StatusOK || strings.TrimSpace(res.Body) != want {
		t.Fatalf("got %d %s", res.StatusCode, res.Body)
	}
}

func TestAdminAboutPagePatchRejectsNullFields(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	h.db.ExpectBegin()
	h.db.ExpectQuery(regexp.QuoteMeta(`SELECT text_html, stats_year, stats, photo_key, photo_alt, created_at, updated_at FROM about_page WHERE id = $1 FOR UPDATE`)).
		WithArgs(1).
		WillReturnRows(sqlmock.NewRows([]string{"text_html", "stats_year", "stats", "photo_key", "photo_alt", "created_at", "updated_at"}).
			AddRow("<p>Text</p>", 2020, []byte(`[{"value":"1","label":"a"}]`), nil, "", ts, ts))
	h.db.ExpectRollback()

	res := h.do(http.MethodPatch, "/v1/admin/about-page", `{"text_html":null,"stats":null,"photo_alt":null,"stats_year":null}`, withXRW, session)
	want := `{"message":"Validation failed.","errors":[{"field":"text_html","message":"Must not be null."},{"field":"stats","message":"Must not be null."},{"field":"photo_alt","message":"Must not be null."},{"field":"stats_year","message":"Year is required when there are figures."}]}`
	if res.StatusCode != http.StatusBadRequest || strings.TrimSpace(res.Body) != want {
		t.Fatalf("got %d %s", res.StatusCode, res.Body)
	}
}

func TestPublicAboutPageInEnglishNeverFallsBackToCzech(t *testing.T) {
	h := newHarness(t)
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	h.db.ExpectQuery(regexp.QuoteMeta(`FROM about_page WHERE id = $1`)).
		WithArgs(1).
		WillReturnRows(sqlmock.NewRows([]string{"text_html", "stats_year", "stats", "photo_key", "photo_alt", "created_at", "updated_at"}).
			AddRow("<p>Text</p>", nil, []byte("[]"), nil, "Alt", ts, ts))
	h.db.ExpectQuery(regexp.QuoteMeta(`FROM about_page_translations WHERE about_page_id = $1 AND language = $2`)).
		WithArgs(1, "en").
		WillReturnRows(sqlmock.NewRows([]string{"language"}))

	res := h.do(http.MethodGet, "/v1/about-page?lang=en", "")
	if res.StatusCode != http.StatusNotFound || strings.TrimSpace(res.Body) != `{"message":"Translation not available."}` {
		t.Fatalf("got %d %s", res.StatusCode, res.Body)
	}
	if res := h.do(http.MethodGet, "/v1/about-page?lang=de", ""); res.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown language: got %d %s", res.StatusCode, res.Body)
	}
}
