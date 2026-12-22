package server

import (
	"errors"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

var (
	publishCourseSQL    = `^` + regexp.QuoteMeta(`UPDATE courses SET published_at = NOW(), first_published_at = COALESCE(first_published_at, NOW()), updated_at = NOW() WHERE id = $1`) + `$`
	unpublishCourseSQL  = `^` + regexp.QuoteMeta(`UPDATE courses SET published_at = NULL, updated_at = NOW() WHERE id = $1`) + `$`
	softDeleteCourseSQL = `^` + regexp.QuoteMeta(`UPDATE courses SET deleted_at = NOW(), updated_at = NOW() WHERE id = $1`) + `$`
)

func TestAdminCoursePublishDraft(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	h.db.ExpectBegin()
	h.db.ExpectQuery(lockCourseSQL).WithArgs(7).WillReturnRows(courseRows(sampleCourse()))
	h.db.ExpectExec(publishCourseSQL).WithArgs(7).WillReturnResult(sqlmock.NewResult(0, 1))
	md := expectCourseAudit(h, "course_published", 7)
	h.db.ExpectQuery(adminGetSQL).WithArgs(7).WillReturnRows(courseRows(sampleCourse().published()))
	h.db.ExpectCommit()

	res := h.do(http.MethodPost, "/v1/admin/courses/7/publish", "", withXRW, session)
	if res.StatusCode != http.StatusOK || !strings.Contains(res.Body, `"status":"published"`) ||
		!strings.Contains(res.Body, `"published_at":"2026-04-05T06:07:08Z"`) {
		t.Fatalf("expected published course, got %d %s", res.StatusCode, res.Body)
	}
	if *md != `{"first_publication":true}` {
		t.Errorf("unexpected audit metadata %s", *md)
	}
}

func TestAdminCourseRepublishIsNotFirstPublication(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	current := sampleCourse()
	current.firstPublished = &coursePublishedAt
	h.db.ExpectBegin()
	h.db.ExpectQuery(lockCourseSQL).WithArgs(7).WillReturnRows(courseRows(current))
	h.db.ExpectExec(publishCourseSQL).WithArgs(7).WillReturnResult(sqlmock.NewResult(0, 1))
	md := expectCourseAudit(h, "course_published", 7)
	h.db.ExpectQuery(adminGetSQL).WithArgs(7).WillReturnRows(courseRows(sampleCourse().published()))
	h.db.ExpectCommit()

	if res := h.do(http.MethodPost, "/v1/admin/courses/7/publish", "", withXRW, session); res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d %s", res.StatusCode, res.Body)
	}
	if *md != `{"first_publication":false}` {
		t.Errorf("unexpected audit metadata %s", *md)
	}
}

func TestAdminCoursePublishAlreadyPublishedIsConflict(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	h.db.ExpectBegin()
	h.db.ExpectQuery(lockCourseSQL).WithArgs(7).WillReturnRows(courseRows(sampleCourse().published()))
	h.db.ExpectRollback()

	res := h.do(http.MethodPost, "/v1/admin/courses/7/publish", "", withXRW, session)
	if res.StatusCode != http.StatusConflict || strings.TrimSpace(res.Body) != `{"message":"Course is already published."}` {
		t.Fatalf("expected 409, got %d %s", res.StatusCode, res.Body)
	}
}

func TestAdminCoursePublishRequiresDisplayedTexts(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	h.db.ExpectBegin()
	h.db.ExpectQuery(lockCourseSQL).WithArgs(9).WillReturnRows(courseRows(courseFixture{id: 9, slug: "a", title: "A"}))
	h.db.ExpectRollback()

	res := h.do(http.MethodPost, "/v1/admin/courses/9/publish", "", withXRW, session)
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d %s", res.StatusCode, res.Body)
	}
	if got := validationFields(t, res.Body); got != "field,lead,hours,detail_lead,lektor,program" {
		t.Fatalf("unexpected fields %q", got)
	}
}

func TestAdminCoursePublishRequiresAProgramBlock(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	noProgram := sampleCourse()
	noProgram.program = `[]`
	h.db.ExpectBegin()
	h.db.ExpectQuery(lockCourseSQL).WithArgs(7).WillReturnRows(courseRows(noProgram))
	h.db.ExpectRollback()

	res := h.do(http.MethodPost, "/v1/admin/courses/7/publish", "", withXRW, session)
	if res.StatusCode != http.StatusBadRequest || strings.TrimSpace(res.Body) !=
		`{"message":"Validation failed.","errors":[{"field":"program","message":"At least one program block is required for publishing."}]}` {
		t.Fatalf("expected 400 on program, got %d %s", res.StatusCode, res.Body)
	}
}

func TestAdminCourseUnpublishKeepsFirstPublication(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	after := sampleCourse()
	after.firstPublished = &coursePublishedAt
	h.db.ExpectBegin()
	h.db.ExpectQuery(lockCourseSQL).WithArgs(7).WillReturnRows(courseRows(sampleCourse().published()))
	h.db.ExpectExec(unpublishCourseSQL).WithArgs(7).WillReturnResult(sqlmock.NewResult(0, 1))
	md := expectCourseAudit(h, "course_unpublished", 7)
	h.db.ExpectQuery(adminGetSQL).WithArgs(7).WillReturnRows(courseRows(after))
	h.db.ExpectCommit()

	res := h.do(http.MethodPost, "/v1/admin/courses/7/unpublish", "", withXRW, session)
	if res.StatusCode != http.StatusOK || !strings.Contains(res.Body, `"status":"draft"`) || !strings.Contains(res.Body, `"published_at":null`) ||
		!strings.Contains(res.Body, `"first_published_at":"2026-04-05T06:07:08Z"`) || !strings.Contains(res.Body, `"slug":"pravo-v-praxi"`) {
		t.Fatalf("expected draft with first publication kept, got %d %s", res.StatusCode, res.Body)
	}
	if *md != `{}` {
		t.Errorf("unexpected audit metadata %s", *md)
	}
}

func TestAdminCourseUnpublishDraftIsConflict(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	h.db.ExpectBegin()
	h.db.ExpectQuery(lockCourseSQL).WithArgs(7).WillReturnRows(courseRows(sampleCourse()))
	h.db.ExpectRollback()

	res := h.do(http.MethodPost, "/v1/admin/courses/7/unpublish", "", withXRW, session)
	if res.StatusCode != http.StatusConflict || strings.TrimSpace(res.Body) != `{"message":"Course is not published."}` {
		t.Fatalf("expected 409, got %d %s", res.StatusCode, res.Body)
	}
}

func TestAdminCourseDeleteSoftDeletes(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	h.db.ExpectBegin()
	h.db.ExpectQuery(lockCourseSQL).WithArgs(7).WillReturnRows(courseRows(sampleCourse().published()))
	h.db.ExpectExec(softDeleteCourseSQL).WithArgs(7).WillReturnResult(sqlmock.NewResult(0, 1))
	md := expectCourseAudit(h, "course_deleted", 7)
	h.db.ExpectCommit()

	res := h.do(http.MethodDelete, "/v1/admin/courses/7", "", withXRW, session)
	if res.StatusCode != http.StatusNoContent || res.Body != "" {
		t.Fatalf("expected 204, got %d %s", res.StatusCode, res.Body)
	}
	if *md != `{"was_published":true}` {
		t.Errorf("unexpected audit metadata %s", *md)
	}
	assertNoCourseContent(t, *md)
}

func TestAdminCourseLifecycleMissingOrDeletedIsNotFound(t *testing.T) {
	for _, route := range []struct{ method, path string }{
		{http.MethodPost, "/v1/admin/courses/8/publish"},
		{http.MethodPost, "/v1/admin/courses/8/unpublish"},
		{http.MethodDelete, "/v1/admin/courses/8"},
	} {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			h := newHarness(t)
			session := adminSession(t, h)
			// A deleted course is excluded by the lock query, like a missing one.
			h.db.ExpectBegin()
			h.db.ExpectQuery(lockCourseSQL).WithArgs(8).WillReturnRows(courseRows())
			h.db.ExpectRollback()

			res := h.do(route.method, route.path, "", withXRW, session)
			if res.StatusCode != http.StatusNotFound || strings.TrimSpace(res.Body) != `{"message":"Course not found."}` {
				t.Fatalf("expected 404, got %d %s", res.StatusCode, res.Body)
			}
		})
	}
}

func TestAdminCourseLifecycleAuditFailureRollsBack(t *testing.T) {
	cases := []struct {
		method, path, sql string
		row               courseFixture
	}{
		{http.MethodPost, "/v1/admin/courses/7/publish", publishCourseSQL, sampleCourse()},
		{http.MethodPost, "/v1/admin/courses/7/unpublish", unpublishCourseSQL, sampleCourse().published()},
		{http.MethodDelete, "/v1/admin/courses/7", softDeleteCourseSQL, sampleCourse()},
	}
	for _, tc := range cases {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			h := newHarness(t)
			session := adminSession(t, h)
			h.db.ExpectBegin()
			h.db.ExpectQuery(lockCourseSQL).WithArgs(7).WillReturnRows(courseRows(tc.row))
			h.db.ExpectExec(tc.sql).WithArgs(7).WillReturnResult(sqlmock.NewResult(0, 1))
			h.db.ExpectQuery(insertAuditLogSQL).WillReturnError(errors.New("audit insert failed"))
			h.db.ExpectRollback()

			res := h.do(tc.method, tc.path, "", withXRW, session)
			if res.StatusCode != http.StatusInternalServerError || strings.TrimSpace(res.Body) != `{"message":"Internal server error."}` {
				t.Fatalf("expected generic 500, got %d %s", res.StatusCode, res.Body)
			}
		})
	}
}
