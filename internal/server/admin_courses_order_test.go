package server

import (
	"errors"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

var (
	lockCourseOrderSQL = `^` + regexp.QuoteMeta(`SELECT id, deleted_at IS NOT NULL FROM courses WHERE deleted_at IS NULL OR id = ANY($1) ORDER BY id FOR UPDATE`) + `$`
	setCourseOrderSQL  = `^` + regexp.QuoteMeta(`UPDATE courses SET position = o.idx - 1 FROM unnest($1::int[]) WITH ORDINALITY AS o(id, idx) WHERE courses.id = o.id`) + `$`
)

// orderRows lists the rows the order lock sees: non-deleted course IDs and,
// separately, requested IDs of deleted courses.
func orderRows(current []int, deleted ...int) *sqlmock.Rows {
	rows := sqlmock.NewRows([]string{"id", "deleted"})
	for _, id := range current {
		rows.AddRow(id, false)
	}
	for _, id := range deleted {
		rows.AddRow(id, true)
	}
	return rows
}

func TestAdminCoursesReorder(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	md, got := capture()
	ts, _ := capture()

	h.db.ExpectBegin()
	h.db.ExpectQuery(lockCourseOrderSQL).WithArgs("{7,3,12}").WillReturnRows(orderRows([]int{3, 7, 12}))
	h.db.ExpectExec(setCourseOrderSQL).WithArgs("{7,3,12}").WillReturnResult(sqlmock.NewResult(0, 3))
	// One event without subject or entity ID.
	h.db.ExpectQuery(insertAuditLogSQL).
		WithArgs("staff", 1, "course", nil, "courses_reordered", "course", nil, md, ts).
		WillReturnRows(sqlmock.NewRows(auditLogColumns).
			AddRow(1, "staff", 1, "course", nil, "courses_reordered", "course", nil, []byte(`{}`), time.Now()))
	first := sampleCourse()
	first.position = 0
	second := courseFixture{id: 3, position: 1, slug: "b", title: "B"}
	third := courseFixture{id: 12, position: 2, slug: "c", title: "C"}.published()
	h.db.ExpectQuery(adminListSQL).WithArgs(3, 0).WillReturnRows(courseRows(first, second, third))
	h.db.ExpectCommit()

	res := h.do(http.MethodPut, "/v1/admin/courses/order", `{"ids":["7","3","12"]}`, withXRW, session)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d %s", res.StatusCode, res.Body)
	}
	if res.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("admin responses must not be cached")
	}
	list := decodeJSON[struct {
		Data []map[string]any `json:"data"`
	}](t, res.Body).Data
	if len(list) != 3 || list[0]["id"] != "7" || list[1]["id"] != "3" || list[2]["id"] != "12" || sortedKeys(list[0]) != strings.Join(adminCourseKeys, ",") {
		t.Fatalf("unexpected list %s", res.Body)
	}
	if *got != `{"count":3,"ids":[7,3,12]}` {
		t.Errorf("unexpected audit metadata %s", *got)
	}
}

func TestAdminCoursesReorderEmpty(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	h.db.ExpectBegin()
	h.db.ExpectQuery(lockCourseOrderSQL).WithArgs("{}").WillReturnRows(orderRows(nil))
	h.db.ExpectExec(setCourseOrderSQL).WithArgs("{}").WillReturnResult(sqlmock.NewResult(0, 0))
	expectCourseOrderAudit(h)
	h.db.ExpectQuery(adminListSQL).WithArgs(0, 0).WillReturnRows(courseRows())
	h.db.ExpectCommit()

	res := h.do(http.MethodPut, "/v1/admin/courses/order", `{"ids":[]}`, withXRW, session)
	if res.StatusCode != http.StatusOK || strings.TrimSpace(res.Body) != `{"data":[]}` {
		t.Fatalf("expected 200 with an empty list, got %d %s", res.StatusCode, res.Body)
	}
}

// expectCourseOrderAudit expects any courses_reordered event by staff 1.
func expectCourseOrderAudit(h *harness) {
	h.db.ExpectQuery(insertAuditLogSQL).
		WithArgs("staff", 1, "course", nil, "courses_reordered", "course", nil, sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows(auditLogColumns).
			AddRow(1, "staff", 1, "course", nil, "courses_reordered", "course", nil, []byte(`{}`), time.Now()))
}

func TestAdminCoursesReorderRejectsMalformedList(t *testing.T) {
	cases := map[string]string{
		"missing ids":   `{}`,
		"null ids":      `{"ids":null}`,
		"not a number":  `{"ids":["7","x"]}`,
		"leading zero":  `{"ids":["07"]}`,
		"plus sign":     `{"ids":["+7"]}`,
		"zero":          `{"ids":["0"]}`,
		"negative":      `{"ids":["-3"]}`,
		"over INT":      `{"ids":["2147483648"]}`,
		"duplicate ID":  `{"ids":["7","3","7"]}`,
		"blank ID":      `{"ids":[""]}`,
		"null ID":       `{"ids":[null]}`,
		"spaces inside": `{"ids":[" 7"]}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t) // no query may run
			session := adminSession(t, h)
			res := h.do(http.MethodPut, "/v1/admin/courses/order", body, withXRW, session)
			if res.StatusCode != http.StatusBadRequest || strings.TrimSpace(res.Body) !=
				`{"message":"Validation failed.","errors":[{"field":"ids","message":"Must list every course exactly once."}]}` {
				t.Fatalf("expected 400 on ids, got %d %s", res.StatusCode, res.Body)
			}
		})
	}
}

func TestAdminCoursesReorderRejectsInvalidBody(t *testing.T) {
	for name, body := range map[string]string{
		"malformed":     `{`,
		"numeric IDs":   `{"ids":[7,3]}`,
		"trailing data": `{"ids":[]} {}`,
		"too large":     `{"ids":["` + strings.Repeat("1", 1<<20) + `"]}`,
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t) // no query may run
			session := adminSession(t, h)
			res := h.do(http.MethodPut, "/v1/admin/courses/order", body, withXRW, session)
			if res.StatusCode != http.StatusBadRequest || strings.TrimSpace(res.Body) != `{"message":"Invalid request body."}` {
				t.Fatalf("expected 400 invalid body, got %d %s", res.StatusCode, res.Body)
			}
		})
	}
}

func TestAdminCoursesReorderUnknownIDIsBadRequest(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	h.db.ExpectBegin()
	// 99 never existed: the client sent an ID it cannot have loaded.
	h.db.ExpectQuery(lockCourseOrderSQL).WithArgs("{3,7,99}").WillReturnRows(orderRows([]int{3, 7}))
	h.db.ExpectRollback()

	res := h.do(http.MethodPut, "/v1/admin/courses/order", `{"ids":["3","7","99"]}`, withXRW, session)
	if res.StatusCode != http.StatusBadRequest || validationFields(t, res.Body) != "ids" {
		t.Fatalf("expected 400 on ids, got %d %s", res.StatusCode, res.Body)
	}
}

func TestAdminCoursesReorderUnknownIDWinsOverChangedList(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	h.db.ExpectBegin()
	h.db.ExpectQuery(lockCourseOrderSQL).WithArgs("{12,99}").WillReturnRows(orderRows([]int{3}, 12))
	h.db.ExpectRollback()

	res := h.do(http.MethodPut, "/v1/admin/courses/order", `{"ids":["12","99"]}`, withXRW, session)
	if res.StatusCode != http.StatusBadRequest || validationFields(t, res.Body) != "ids" {
		t.Fatalf("expected 400 on ids, got %d %s", res.StatusCode, res.Body)
	}
}

func TestAdminCoursesReorderChangedListIsConflict(t *testing.T) {
	cases := map[string]struct {
		body, ids string
		rows      *sqlmock.Rows
	}{
		// 12 was created after the admin loaded the list.
		"missing course": {`{"ids":["7","3"]}`, "{7,3}", orderRows([]int{3, 7, 12})},
		// 12 was deleted after the admin loaded the list.
		"deleted course": {`{"ids":["7","3","12"]}`, "{7,3,12}", orderRows([]int{3, 7}, 12)},
		// One added and one deleted: same length, different set.
		"swapped course": {`{"ids":["7","12"]}`, "{7,12}", orderRows([]int{7, 15}, 12)},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			session := adminSession(t, h)
			h.db.ExpectBegin()
			h.db.ExpectQuery(lockCourseOrderSQL).WithArgs(tc.ids).WillReturnRows(tc.rows)
			h.db.ExpectRollback()

			res := h.do(http.MethodPut, "/v1/admin/courses/order", tc.body, withXRW, session)
			if res.StatusCode != http.StatusConflict || strings.TrimSpace(res.Body) != `{"message":"Course list changed; reload and try again."}` {
				t.Fatalf("expected 409, got %d %s", res.StatusCode, res.Body)
			}
		})
	}
}

func TestAdminCoursesReorderAuditFailureRollsBack(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	h.db.ExpectBegin()
	h.db.ExpectQuery(lockCourseOrderSQL).WillReturnRows(orderRows([]int{3, 7}))
	h.db.ExpectExec(setCourseOrderSQL).WillReturnResult(sqlmock.NewResult(0, 2))
	h.db.ExpectQuery(insertAuditLogSQL).WillReturnError(errors.New("audit insert failed"))
	h.db.ExpectRollback()

	res := h.do(http.MethodPut, "/v1/admin/courses/order", `{"ids":["7","3"]}`, withXRW, session)
	if res.StatusCode != http.StatusInternalServerError || strings.TrimSpace(res.Body) != `{"message":"Internal server error."}` {
		t.Fatalf("expected generic 500, got %d %s", res.StatusCode, res.Body)
	}
}
