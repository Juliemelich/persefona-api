package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestPublicCoursesNeedNoAuthentication(t *testing.T) {
	h := newHarness(t)
	h.db.ExpectQuery(`FROM courses`).WithArgs(100, 0).WillReturnRows(sqlmock.NewRows(nil))

	// Anonymous: no cookies and no X-Requested-With.
	res := h.do(http.MethodGet, "/v1/courses", "")
	if res.StatusCode != http.StatusOK || strings.TrimSpace(res.Body) != `{"data":[]}` {
		t.Fatalf("expected public empty list, got %d %s", res.StatusCode, res.Body)
	}
}

func TestPublicCourseDetailNeedsNoAuthentication(t *testing.T) {
	h := newHarness(t)
	h.db.ExpectQuery(`FROM courses`).WithArgs("pravo-v-praxi").WillReturnRows(sqlmock.NewRows([]string{
		"slug", "field", "title", "lead", "hours", "meta", "detail_lead", "for_whom", "outcome", "program", "lektor",
	}).AddRow("pravo-v-praxi", "PRÁVO", "Právo v praxi", "Lead", "8 hodin", "{}", "Anotace", "{}", "{}", "[]", "Lektorka"))

	res := h.do(http.MethodGet, "/v1/courses/pravo-v-praxi", "")
	want := `{"data":{"slug":"pravo-v-praxi","field":"PRÁVO","title":"Právo v praxi","lead":"Lead","hours":"8 hodin",` +
		`"meta":[],"detail_lead":"Anotace","for_whom":[],"outcome":[],"program":[],"lektor":"Lektorka"}}`
	if res.StatusCode != http.StatusOK || strings.TrimSpace(res.Body) != want {
		t.Fatalf("expected public course detail, got %d %s", res.StatusCode, res.Body)
	}
}

func TestPublicCourseDetailMissingIsNotFound(t *testing.T) {
	h := newHarness(t)
	h.db.ExpectQuery(`FROM courses`).WithArgs("neexistuje").WillReturnRows(sqlmock.NewRows(nil))

	res := h.do(http.MethodGet, "/v1/courses/neexistuje", "")
	if res.StatusCode != http.StatusNotFound || strings.TrimSpace(res.Body) != `{"message":"Course not found."}` {
		t.Fatalf("expected 404, got %d %s", res.StatusCode, res.Body)
	}
}
