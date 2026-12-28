package server

import (
	"net/http"
	"testing"
)

// See TestAdminContactsPageRoutes: the handlers reject these requests before
// any database access.
func TestAdminPagesRoutes(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	for _, route := range []struct {
		method, path string
		status       int
	}{
		{http.MethodPost, "/v1/admin/pages", http.StatusBadRequest},
		{http.MethodGet, "/v1/admin/pages/x", http.StatusBadRequest},
		{http.MethodPut, "/v1/admin/pages/x", http.StatusBadRequest},
		{http.MethodDelete, "/v1/admin/pages/x", http.StatusBadRequest},
		{http.MethodPut, "/v1/admin/pages/x/documents", http.StatusBadRequest},
		{http.MethodPost, "/v1/admin/pages/x/publish", http.StatusBadRequest},
		{http.MethodPost, "/v1/admin/pages/x/unpublish", http.StatusBadRequest},
		{http.MethodPost, "/v1/admin/documents", http.StatusBadRequest},
		{http.MethodGet, "/v1/admin/documents/x", http.StatusBadRequest},
		{http.MethodGet, "/v1/admin/documents/x/file", http.StatusBadRequest},
		{http.MethodPut, "/v1/admin/documents/x", http.StatusBadRequest},
		{http.MethodPut, "/v1/admin/documents/x/file", http.StatusBadRequest},
		{http.MethodDelete, "/v1/admin/documents/x", http.StatusBadRequest},
		{http.MethodPost, "/v1/admin/documents/x/publish", http.StatusBadRequest},
		{http.MethodPost, "/v1/admin/documents/x/unpublish", http.StatusBadRequest},
		{http.MethodGet, "/v1/admin/placements/footer", http.StatusNotFound},
		{http.MethodPut, "/v1/admin/placements/footer", http.StatusBadRequest},
	} {
		if res := h.do(route.method, route.path, `[]`, withXRW); res.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s %s: expected 401 without session, got %d", route.method, route.path, res.StatusCode)
		}
		if route.method != http.MethodGet {
			if res := h.do(route.method, route.path, `[]`, session); res.StatusCode != http.StatusForbidden {
				t.Errorf("%s %s: expected 403 without X-Requested-With, got %d", route.method, route.path, res.StatusCode)
			}
		}
		res := h.do(route.method, route.path, `[]`, withXRW, session)
		if res.StatusCode != route.status || res.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("%s %s: expected an uncached %d, got %d %s", route.method, route.path, route.status, res.StatusCode, res.Body)
		}
	}
	// Public routes need no session.
	if res := h.do(http.MethodGet, "/v1/placements/footer", ""); res.StatusCode != http.StatusNotFound {
		t.Errorf("expected 404 for an unknown placement, got %d", res.StatusCode)
	}
}
