package server

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

// One harness and session cover every admin route: authentication, the
// X-Requested-With header and the way to the handlers, which reject the
// requests before any database access.
func TestAdminContactsPageRoutes(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	for _, route := range []struct{ method, path, body string }{
		{http.MethodGet, "/v1/admin/contacts-page", ""},
		{http.MethodPatch, "/v1/admin/contacts-page", `[]`},
		{http.MethodPut, "/v1/admin/contacts-page/translations/en", `[]`},
		{http.MethodDelete, "/v1/admin/contacts-page/translations/cs", ""},
		{http.MethodPost, "/v1/admin/contacts-page/translations/de/publish", ""},
		{http.MethodPost, "/v1/admin/contacts-page/translations/de/unpublish", ""},
	} {
		if res := h.do(route.method, route.path, route.body, withXRW); res.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s %s: expected 401 without session, got %d", route.method, route.path, res.StatusCode)
		}
		if route.method == http.MethodGet {
			continue
		}
		if res := h.do(route.method, route.path, route.body, session); res.StatusCode != http.StatusForbidden {
			t.Errorf("%s %s: expected 403 without X-Requested-With, got %d", route.method, route.path, res.StatusCode)
		}
		res := h.do(route.method, route.path, route.body, withXRW, session)
		if res.StatusCode != http.StatusBadRequest || res.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("%s %s: expected an uncached 400, got %d %s", route.method, route.path, res.StatusCode, res.Body)
		}
	}
}

func TestPublicContactsPageNeedsNoSession(t *testing.T) {
	h := newHarness(t)
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	h.db.ExpectQuery(regexp.QuoteMeta(`FROM contacts_page WHERE id = $1`)).
		WithArgs(1).
		WillReturnRows(sqlmock.NewRows([]string{"office_hours", "office_note", "directions_html", "outreach_html", "created_at", "updated_at"}).
			AddRow([]byte("[]"), "Zavřeno", "<p>Cesta</p>", "", ts, ts))
	h.db.ExpectQuery(regexp.QuoteMeta(`FROM contacts_page_translations WHERE contacts_page_id = $1 AND language = $2`)).
		WithArgs(1, "en").
		WillReturnRows(sqlmock.NewRows([]string{"language"}))

	res := h.do(http.MethodGet, "/v1/contacts-page?lang=en", "")
	want := `{"data":{"office_hours":[],"office_note":"Zavřeno","office_note_language":"cs","directions_html":"","outreach_html":"","updated_at":"2026-01-02T03:04:05Z"}}`
	if res.StatusCode != http.StatusOK || strings.TrimSpace(res.Body) != want {
		t.Fatalf("got %d %s", res.StatusCode, res.Body)
	}
}
