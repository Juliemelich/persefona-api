package server

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

var serviceColumns = []string{"id", "author_id", "group_key", "title", "eyebrow", "description", "tags", "detail_html", "position", "published_at", "created_at", "updated_at"}

// One harness and session cover every admin route: authentication, the
// X-Requested-With header and the way to the handlers, which reject the
// requests before any database access.
func TestAdminServicesRoutes(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	if res := h.do(http.MethodGet, "/v1/admin/services", "", withXRW); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("list: expected 401 without session, got %d", res.StatusCode)
	}
	for _, route := range []struct{ method, path, body, message string }{
		{http.MethodGet, "/v1/admin/services/0", "", "Invalid service ID."},
		{http.MethodPost, "/v1/admin/services", `[]`, "Invalid request body."},
		{http.MethodPost, "/v1/admin/services", `null`, "Invalid request body."},
		{http.MethodPost, "/v1/admin/services", `{}`, "Validation failed."},
		{http.MethodPut, "/v1/admin/services/order", `{"group":"violence"}`, "Validation failed."},
		{http.MethodPut, "/v1/admin/services/x", `{}`, "Invalid service ID."},
		{http.MethodDelete, "/v1/admin/services/x", "", "Invalid service ID."},
		{http.MethodPost, "/v1/admin/services/x/publish", "", "Invalid service ID."},
		{http.MethodPost, "/v1/admin/services/x/unpublish", "", "Invalid service ID."},
		{http.MethodPut, "/v1/admin/services/1/translations/en", `{}`, "Validation failed."},
		{http.MethodDelete, "/v1/admin/services/1/translations/cs", "", "Unsupported language."},
		{http.MethodPost, "/v1/admin/services/1/translations/de/publish", "", "Unsupported language."},
		{http.MethodPost, "/v1/admin/services/1/translations/de/unpublish", "", "Unsupported language."},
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

func TestPublicServices(t *testing.T) {
	h := newHarness(t)
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	expectPublished := func() {
		h.db.ExpectQuery(regexp.QuoteMeta(`published_at IS NOT NULL ORDER BY group_key DESC, position ASC, id ASC`)).
			WillReturnRows(sqlmock.NewRows(serviceColumns).
				AddRow(7, 1, "violence", "Právní poradenství", "", "Popis", "{a,b}", "<p>x</p>", 0, ts, ts, ts).
				AddRow(8, 1, "anger", "Program", "", "Popis", "{}", "", 0, ts, ts, ts))
	}

	expectPublished()
	res := h.do(http.MethodGet, "/v1/services", "")
	want := `{"data":[{"id":"7","group":"violence","title":"Právní poradenství","eyebrow":"","description":"Popis","tags":["a","b"],"detail_html":"\u003cp\u003ex\u003c/p\u003e"},` +
		`{"id":"8","group":"anger","title":"Program","eyebrow":"","description":"Popis","tags":[],"detail_html":""}]}`
	if res.StatusCode != http.StatusOK || strings.TrimSpace(res.Body) != want {
		t.Fatalf("got %d %s", res.StatusCode, res.Body)
	}

	// Only the service with a published translation, and never in Czech.
	expectPublished()
	h.db.ExpectQuery(regexp.QuoteMeta(`FROM service_translations`)).
		WillReturnRows(sqlmock.NewRows([]string{"service_id", "language", "title", "eyebrow", "description", "tags", "detail_html", "source_hash", "published_at", "created_at", "updated_at"}).
			AddRow(7, "en", "Legal advice", "", "Text", "{c}", "", "old", ts, ts, ts).
			AddRow(8, "en", "Programme", "", "Draft", "{}", "", "old", nil, ts, ts))
	res = h.do(http.MethodGet, "/v1/services?lang=en", "")
	want = `{"data":[{"id":"7","group":"violence","title":"Legal advice","eyebrow":"","description":"Text","tags":["c"],"detail_html":""}]}`
	if res.StatusCode != http.StatusOK || strings.TrimSpace(res.Body) != want {
		t.Fatalf("got %d %s", res.StatusCode, res.Body)
	}

	if res := h.do(http.MethodGet, "/v1/services?lang=de", ""); res.StatusCode != http.StatusBadRequest {
		t.Errorf("unknown language: got %d", res.StatusCode)
	}
}
