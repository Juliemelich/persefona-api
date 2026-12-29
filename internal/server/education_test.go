package server

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestAdminEducationRoutes(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	for _, path := range []string{"/v1/admin/education-page", "/v1/admin/course-feedbacks"} {
		if res := h.do(http.MethodGet, path, "", withXRW); res.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s: expected 401 without session, got %d", path, res.StatusCode)
		}
	}
	for _, route := range []struct {
		method, path, body, message string
		status                      int
	}{
		{http.MethodPatch, "/v1/admin/education-page", `[]`, "Invalid request body.", 400},
		{http.MethodPut, "/v1/admin/education-page/image", "", "image is required", 400},
		{http.MethodDelete, "/v1/admin/education-page/image", "", "Image storage is temporarily unavailable.", 503},
		{http.MethodGet, "/v1/admin/course-feedbacks/0", "", "Invalid feedback ID.", 400},
		{http.MethodPost, "/v1/admin/course-feedbacks", `null`, "Invalid request body.", 400},
		{http.MethodPost, "/v1/admin/course-feedbacks", `{}`, "Validation failed.", 400},
		{http.MethodPut, "/v1/admin/course-feedbacks/order", `{}`, "Validation failed.", 400},
		{http.MethodPut, "/v1/admin/course-feedbacks/x", `{}`, "Invalid feedback ID.", 400},
		{http.MethodDelete, "/v1/admin/course-feedbacks/x", "", "Invalid feedback ID.", 400},
		{http.MethodPost, "/v1/admin/course-feedbacks/x/publish", "", "Invalid feedback ID.", 400},
		{http.MethodPost, "/v1/admin/course-feedbacks/x/unpublish", "", "Invalid feedback ID.", 400},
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
		if res.StatusCode != route.status || !strings.Contains(res.Body, route.message) || res.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("%s %s: expected an uncached %d %q, got %d %s", route.method, route.path, route.status, route.message, res.StatusCode, res.Body)
		}
	}
	for _, path := range []string{"/v1/admin/education-page/publish", "/v1/admin/education-page/unpublish"} {
		if res := h.do(http.MethodPost, path, "", withXRW); res.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s: expected 401 without session, got %d", path, res.StatusCode)
		}
	}
}

func TestPublicEducationPage(t *testing.T) {
	h := newHarness(t)
	ts := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	expect := func(publishedAt any) {
		h.db.ExpectQuery(regexp.QuoteMeta(`FROM education_page`)).
			WillReturnRows(sqlmock.NewRows([]string{"steps", "photo_key", "photo_alt", "published_at", "created_at", "updated_at"}).
				AddRow([]byte(`[{"title":"A","text":"a"}]`), nil, "", publishedAt, ts, ts))
	}
	for name, tc := range map[string]struct {
		publishedAt any
		steps       string
	}{
		"draft":     {nil, `[]`},
		"published": {ts, `[{"title":"A","text":"a"}]`},
	} {
		expect(tc.publishedAt)
		res := h.do(http.MethodGet, "/v1/education-page", "")
		want := `{"data":{"steps":` + tc.steps + `,"photo_url":null,"photo_url_large":null,"photo_alt":null}}`
		if res.StatusCode != http.StatusOK || strings.TrimSpace(res.Body) != want {
			t.Errorf("%s: got %d %s", name, res.StatusCode, res.Body)
		}
	}
}

// Only what the website shows, and never from a cache.
func TestPublicCourseFeedbacks(t *testing.T) {
	h := newHarness(t)
	h.db.ExpectQuery(regexp.QuoteMeta(`SELECT f.id, f.quote, f.signature, f.course FROM course_feedbacks f WHERE f.published_at IS NOT NULL`)).
		WithArgs(6).
		WillReturnRows(sqlmock.NewRows([]string{"id", "quote", "signature", "course"}).AddRow(7, "Q", "s", "c"))
	res := h.do(http.MethodGet, "/v1/course-feedbacks", "")
	if res.StatusCode != http.StatusOK || strings.TrimSpace(res.Body) != `{"data":[{"id":"7","quote":"Q","signature":"s","course":"c"}]}` || res.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("got %d %q %s", res.StatusCode, res.Header.Get("Cache-Control"), res.Body)
	}
}
