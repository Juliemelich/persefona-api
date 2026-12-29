package server

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestAdminMediaRoutes(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	if res := h.do(http.MethodGet, "/v1/admin/media", "", withXRW); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("list: expected 401 without session, got %d", res.StatusCode)
	}
	for _, route := range []struct{ method, path, body, message string }{
		{http.MethodGet, "/v1/admin/media/0", "", "Invalid item ID."},
		{http.MethodPost, "/v1/admin/media", `null`, "Invalid request body."},
		{http.MethodPost, "/v1/admin/media", `{}`, "Validation failed."},
		{http.MethodPost, "/v1/admin/media", `{"outlet":"a","title":"b","date":"2026-01-02","kind":"c","url":"http://example.com"}`, "Address must start with https://."},
		{http.MethodPut, "/v1/admin/media/x", `{}`, "Invalid item ID."},
		{http.MethodDelete, "/v1/admin/media/x", "", "Invalid item ID."},
		{http.MethodPost, "/v1/admin/media/x/publish", "", "Invalid item ID."},
		{http.MethodPost, "/v1/admin/media/x/unpublish", "", "Invalid item ID."},
	} {
		if res := h.do(route.method, route.path, route.body, withXRW); res.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s %s: expected 401 without session, got %d", route.method, route.path, res.StatusCode)
		}
		if route.method != http.MethodGet {
			if res := h.do(route.method, route.path, route.body, session); res.StatusCode != http.StatusForbidden {
				t.Errorf("%s %s: expected 403 without X-Requested-With, got %d", route.method, route.path, res.StatusCode)
			}
		}
		res := h.do(route.method, route.path, route.body, withXRW, session)
		if res.StatusCode != http.StatusBadRequest || !strings.Contains(res.Body, route.message) || res.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("%s %s: expected an uncached 400 %q, got %d %s", route.method, route.path, route.message, res.StatusCode, res.Body)
		}
	}
}

// Only what the website shows, and only published items.
func TestPublicMedia(t *testing.T) {
	h := newHarness(t)
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	rows := func() *sqlmock.Rows {
		return sqlmock.NewRows([]string{"id", "outlet", "title", "published_on", "kind", "url", "published_at", "created_at", "updated_at"})
	}
	for want, result := range map[string]*sqlmock.Rows{
		`{"data":[]}`: rows(),
		`{"data":[{"id":"7","outlet":"O","title":"T","date":"2026-01-01","kind":"K","url":"https://example.com/a"}]}`: rows().AddRow(7, "O", "T", "2026-01-01", "K", "https://example.com/a", ts, ts, ts),
	} {
		h.db.ExpectQuery(regexp.QuoteMeta(`deleted_at IS NULL`) + `\s+AND published_at IS NOT NULL ORDER BY published_on DESC, id DESC`).WillReturnRows(result)
		res := h.do(http.MethodGet, "/v1/media", "")
		if res.StatusCode != http.StatusOK || strings.TrimSpace(res.Body) != want {
			t.Errorf("got %d %s, want %s", res.StatusCode, res.Body, want)
		}
	}
}
