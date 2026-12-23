package server

import (
	"database/sql/driver"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
)

var (
	takenCourseSlugsSQL = `^` + regexp.QuoteMeta(`SELECT slug FROM courses WHERE (slug = $1 OR slug LIKE $2) AND id <> $3`) + `$`
	insertCourseSQL     = `^` + regexp.QuoteMeta(`INSERT INTO courses (author_id, slug, field, title, lead, hours, meta, detail_lead, for_whom, outcome, program, lektor, position) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, (SELECT COALESCE(MAX(position) + 1, 0) FROM courses WHERE deleted_at IS NULL)) RETURNING id`) + `$`
	updateCourseSQL     = `^` + regexp.QuoteMeta(`UPDATE courses SET slug = $2, field = $3, title = $4, lead = $5, hours = $6, meta = $7, detail_lead = $8, for_whom = $9, outcome = $10, program = $11, lektor = $12, updated_at = NOW() WHERE id = $1`) + `$`
	lockCourseSQL       = `^` + selectAdminCourseSQL + regexp.QuoteMeta(` WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`) + `$`
	insertAuditLogSQL   = `^` + regexp.QuoteMeta(`INSERT INTO audit_logs (actor_type, actor_id, subject_type, subject_id, action, entity, entity_id, metadata, created_at)`)
	auditLogColumns     = []string{"id", "actor_type", "actor_id", "subject_type", "subject_id", "action", "entity", "entity_id", "metadata", "created_at"}
)

const fullCourseBody = `{
	"field": " Právo ",
	"title": "Právo v praxi",
	"lead": "Lead",
	"hours": "8 vyučovacích hodin",
	"meta": ["Akreditace MPSV", "Optimálně 15 účastníků"],
	"detail_lead": "Anotace",
	"for_whom": ["Sociální pracovníci"],
	"program": [{"no":"01","title":"Úvod","text":"A"},{"no":"02","title":"Závěr","text":"B"}],
	"lektor": "Lektorka"
}`

// captureArg matches any driver value and records its text form.
type captureArg struct{ got *string }

func (c captureArg) Match(v driver.Value) bool {
	switch x := v.(type) {
	case string:
		*c.got = x
	case []byte:
		*c.got = string(x)
	default:
		*c.got = fmt.Sprint(x)
	}
	return true
}

func capture() (captureArg, *string) {
	s := new(string)
	return captureArg{s}, s
}

// expectCourseAudit expects the audit insert of a course event by staff 1
// and captures its metadata JSON.
func expectCourseAudit(h *harness, action string, courseID int) *string {
	md, got := capture()
	ts, _ := capture()
	h.db.ExpectQuery(insertAuditLogSQL).
		WithArgs("staff", 1, "course", courseID, action, "course", courseID, md, ts).
		WillReturnRows(sqlmock.NewRows(auditLogColumns).
			AddRow(1, "staff", 1, "course", courseID, action, "course", courseID, []byte(`{}`), time.Now()))
	return got
}

// assertNoCourseContent fails when audit metadata carries course text.
func assertNoCourseContent(t *testing.T, metadata string) {
	t.Helper()
	for _, forbidden := range []string{"Právo", "PRÁVO", "Lead", "Anotace", "Lektorka", "Úvod", "pravo", "Nový"} {
		if strings.Contains(metadata, forbidden) {
			t.Errorf("audit metadata must not contain course content %q: %s", forbidden, metadata)
		}
	}
}

func TestAdminCourseCreateDraft(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	metaArg, meta := capture()
	forWhomArg, forWhom := capture()
	outcomeArg, outcome := capture()
	programArg, program := capture()

	h.db.ExpectBegin()
	h.db.ExpectQuery(takenCourseSlugsSQL).WithArgs("pravo-v-praxi", "pravo-v-praxi-%", 0).
		WillReturnRows(sqlmock.NewRows([]string{"slug"}).AddRow("pravo-v-praxi"))
	h.db.ExpectQuery(insertCourseSQL).
		WithArgs(1, "pravo-v-praxi-2", "Právo", "Právo v praxi", "Lead", "8 vyučovacích hodin", metaArg, "Anotace",
			forWhomArg, outcomeArg, programArg, "Lektorka").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(7))
	md := expectCourseAudit(h, "course_created", 7)
	created := sampleCourse()
	created.slug, created.position = "pravo-v-praxi-2", 0
	h.db.ExpectQuery(adminGetSQL).WithArgs(7).WillReturnRows(courseRows(created))
	h.db.ExpectCommit()

	res := h.do(http.MethodPost, "/v1/admin/courses", fullCourseBody, withXRW, session)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201, got %d %s", res.StatusCode, res.Body)
	}
	got := decodeJSON[struct {
		Data map[string]any `json:"data"`
	}](t, res.Body).Data
	if got["id"] != "7" || got["status"] != "draft" || got["slug"] != "pravo-v-praxi-2" || got["position"] != float64(0) ||
		got["published_at"] != nil || got["first_published_at"] != nil {
		t.Fatalf("unexpected created course %v", got)
	}

	// Arrays keep their order; program numbers stay the exact strings.
	if *meta != `{"Akreditace MPSV","Optimálně 15 účastníků"}` || *forWhom != `{"Sociální pracovníci"}` || *outcome != `{}` {
		t.Errorf("unexpected array args meta=%s for_whom=%s outcome=%s", *meta, *forWhom, *outcome)
	}
	if *program != `[{"no":"01","title":"Úvod","text":"A"},{"no":"02","title":"Závěr","text":"B"}]` {
		t.Errorf("unexpected program arg %s", *program)
	}
	if *md != `{}` {
		t.Errorf("course_created needs no metadata, got %s", *md)
	}
}

func TestAdminCourseCreateMinimalDefaults(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	metaArg, meta := capture()
	programArg, program := capture()

	h.db.ExpectBegin()
	// A title without slug characters falls back to "kurz".
	h.db.ExpectQuery(takenCourseSlugsSQL).WithArgs("kurz", "kurz-%", 0).WillReturnRows(sqlmock.NewRows([]string{"slug"}))
	h.db.ExpectQuery(insertCourseSQL).
		WithArgs(1, "kurz", "", "!!!", "", "", metaArg, "", sqlmock.AnyArg(), sqlmock.AnyArg(), programArg, "").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(8))
	expectCourseAudit(h, "course_created", 8)
	h.db.ExpectQuery(adminGetSQL).WithArgs(8).WillReturnRows(courseRows(courseFixture{id: 8, slug: "kurz", title: "!!!", position: 12}))
	h.db.ExpectCommit()

	// position is no longer part of the request and is ignored like any
	// unknown field; the new course goes to the end.
	res := h.do(http.MethodPost, "/v1/admin/courses", `{"title":"!!!","meta":null,"position":-1}`, withXRW, session)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201, got %d %s", res.StatusCode, res.Body)
	}
	if *meta != `{}` || *program != `[]` {
		t.Errorf("omitted arrays must be stored empty, got meta=%s program=%s", *meta, *program)
	}
}

func TestAdminCourseCreateRejectsInvalidBody(t *testing.T) {
	cases := map[string]string{
		"malformed":     `{`,
		"trailing data": `{"title":"A"} {}`,
		"array":         `[]`,
		"numeric no":    `{"title":"A","program":[{"no":1,"title":"Úvod"}]}`,
		"too large":     `{"title":"A","lead":"` + strings.Repeat("a", 1<<20) + `"}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t) // no query may run
			session := adminSession(t, h)
			res := h.do(http.MethodPost, "/v1/admin/courses", body, withXRW, session)
			if res.StatusCode != http.StatusBadRequest || strings.TrimSpace(res.Body) != `{"message":"Invalid request body."}` {
				t.Fatalf("expected 400 invalid body, got %d %s", res.StatusCode, res.Body)
			}
		})
	}
}

func TestAdminCourseCreateValidatesFields(t *testing.T) {
	tooMany := make([]string, 51)
	for i := range tooMany {
		tooMany[i] = `"x"`
	}
	cases := map[string]struct{ body, fields string }{
		"missing title":       {`{}`, "title"},
		"blank title":         {`{"title":"   "}`, "title"},
		"long title":          {`{"title":"` + strings.Repeat("á", 121) + `"}`, "title"},
		"long field":          {`{"title":"A","field":"` + strings.Repeat("á", 61) + `"}`, "field"},
		"long hours":          {`{"title":"A","hours":"` + strings.Repeat("á", 61) + `"}`, "hours"},
		"long lead":           {`{"title":"A","lead":"` + strings.Repeat("á", 301) + `"}`, "lead"},
		"long detail lead":    {`{"title":"A","detail_lead":"` + strings.Repeat("a", 10001) + `"}`, "detail_lead"},
		"long lektor":         {`{"title":"A","lektor":"` + strings.Repeat("a", 2001) + `"}`, "lektor"},
		"blank meta item":     {`{"title":"A","meta":["ok"," "]}`, "meta[1]"},
		"too many meta":       {`{"title":"A","meta":["a","b","c","d","e","f","g"]}`, "meta"},
		"long meta item":      {`{"title":"A","meta":["` + strings.Repeat("á", 61) + `"]}`, "meta[0]"},
		"too many for_whom":   {`{"title":"A","for_whom":[` + strings.Join(tooMany, ",") + `]}`, "for_whom"},
		"long block no":       {`{"title":"A","program":[{"no":"01234","title":"T"}]}`, "program[0].no"},
		"long for_whom item":  {`{"title":"A","for_whom":["` + strings.Repeat("a", 1001) + `"]}`, "for_whom[0]"},
		"blank outcome item":  {`{"title":"A","outcome":[""]}`, "outcome[0]"},
		"program block":       {`{"title":"A","program":[{"no":" ","title":"","text":"t"}]}`, "program[0].no,program[0].title"},
		"long program text":   {`{"title":"A","program":[{"no":"01","title":"T","text":"` + strings.Repeat("a", 5001) + `"}]}`, "program[0].text"},
		"several fields":      {`{"title":"","meta":[""],"field":"PRÁVO A PSYCHOLOGIE"}`, "field,title,meta[0]"},
		"null items rejected": {`{"title":"A","for_whom":[null]}`, "for_whom[0]"},
		"all caps field":      {`{"title":"A","field":"PSYCHOLOGIE · PRÁCE S AGRESÍ"}`, "field"},
		"hours in meta":       {`{"title":"A","hours":"8 hodin","meta":["Akreditace","8 HODIN"]}`, "meta[1]"},
		"duplicate meta":      {`{"title":"A","meta":["Akreditace MPSV","x"," akreditace  mpsv "]}`, "meta[2]"},
		"duplicate for_whom":  {`{"title":"A","for_whom":["Policisté","POLICISTÉ","Policisté"]}`, "for_whom[1],for_whom[2]"},
		"duplicate outcome":   {`{"title":"A","outcome":["Víte, kam předat","víte,  kam předat"]}`, "outcome[1]"},
		"duplicate block no":  {`{"title":"A","program":[{"no":"01","title":"A"},{"no":"02","title":"B"},{"no":" 01","title":"C"}]}`, "program[2].no"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t) // validation runs before any query
			session := adminSession(t, h)
			res := h.do(http.MethodPost, "/v1/admin/courses", tc.body, withXRW, session)
			if res.StatusCode != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d %s", res.StatusCode, res.Body)
			}
			if got := validationFields(t, res.Body); got != tc.fields {
				t.Fatalf("expected fields %q, got %q (%s)", tc.fields, got, res.Body)
			}
		})
	}
}

func TestAdminCourseCreateRetriesSlugConflictsThenGivesUp(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	for range 5 {
		h.db.ExpectBegin()
		h.db.ExpectQuery(takenCourseSlugsSQL).WithArgs("a", "a-%", 0).WillReturnRows(sqlmock.NewRows([]string{"slug"}))
		h.db.ExpectQuery(insertCourseSQL).WillReturnError(&pq.Error{Code: "23505", Constraint: "uq_courses_slug"})
		h.db.ExpectRollback()
	}

	res := h.do(http.MethodPost, "/v1/admin/courses", `{"title":"A"}`, withXRW, session)
	if res.StatusCode != http.StatusConflict || strings.TrimSpace(res.Body) != `{"message":"Could not allocate a unique slug. Try again."}` {
		t.Fatalf("expected 409, got %d %s", res.StatusCode, res.Body)
	}
}

func TestAdminCourseCreateRetrySucceedsWithNextSlug(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	h.db.ExpectBegin()
	h.db.ExpectQuery(takenCourseSlugsSQL).WithArgs("a", "a-%", 0).WillReturnRows(sqlmock.NewRows([]string{"slug"}))
	h.db.ExpectQuery(insertCourseSQL).WillReturnError(&pq.Error{Code: "23505", Constraint: "uq_courses_slug"})
	h.db.ExpectRollback()
	// The concurrent winner is now visible, so the retry picks "a-2".
	h.db.ExpectBegin()
	h.db.ExpectQuery(takenCourseSlugsSQL).WithArgs("a", "a-%", 0).WillReturnRows(sqlmock.NewRows([]string{"slug"}).AddRow("a"))
	h.db.ExpectQuery(insertCourseSQL).WithArgs(1, "a-2", "", "A", "", "", sqlmock.AnyArg(), "", sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), "").
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(9))
	expectCourseAudit(h, "course_created", 9)
	h.db.ExpectQuery(adminGetSQL).WithArgs(9).WillReturnRows(courseRows(courseFixture{id: 9, slug: "a-2", title: "A"}))
	h.db.ExpectCommit()

	res := h.do(http.MethodPost, "/v1/admin/courses", `{"title":"A"}`, withXRW, session)
	if res.StatusCode != http.StatusCreated || !strings.Contains(res.Body, `"slug":"a-2"`) {
		t.Fatalf("expected 201 with a-2, got %d %s", res.StatusCode, res.Body)
	}
}

func TestAdminCourseCreateOtherUniqueViolationIsNotRetried(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	h.db.ExpectBegin()
	h.db.ExpectQuery(takenCourseSlugsSQL).WillReturnRows(sqlmock.NewRows([]string{"slug"}))
	h.db.ExpectQuery(insertCourseSQL).WillReturnError(&pq.Error{Code: "23505", Constraint: "some_other_index"})
	h.db.ExpectRollback()

	res := h.do(http.MethodPost, "/v1/admin/courses", `{"title":"A"}`, withXRW, session)
	if res.StatusCode != http.StatusInternalServerError || strings.Contains(res.Body, "some_other_index") {
		t.Fatalf("expected generic 500, got %d %s", res.StatusCode, res.Body)
	}
}

func TestAdminCourseCreateAuditFailureRollsBack(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	h.db.ExpectBegin()
	h.db.ExpectQuery(takenCourseSlugsSQL).WillReturnRows(sqlmock.NewRows([]string{"slug"}))
	h.db.ExpectQuery(insertCourseSQL).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(7))
	h.db.ExpectQuery(insertAuditLogSQL).WillReturnError(errors.New("audit insert failed"))
	h.db.ExpectRollback()

	res := h.do(http.MethodPost, "/v1/admin/courses", `{"title":"A"}`, withXRW, session)
	if res.StatusCode != http.StatusInternalServerError || strings.TrimSpace(res.Body) != `{"message":"Internal server error."}` {
		t.Fatalf("expected generic 500, got %d %s", res.StatusCode, res.Body)
	}
}

func TestAdminCourseUpdateDraftRegeneratesSlug(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	current := sampleCourse() // draft, never published
	updated := current
	updated.title, updated.slug, updated.lead = "Nový název", "novy-nazev", "Jiný lead"

	h.db.ExpectBegin()
	h.db.ExpectQuery(lockCourseSQL).WithArgs(7).WillReturnRows(courseRows(current))
	h.db.ExpectQuery(takenCourseSlugsSQL).WithArgs("novy-nazev", "novy-nazev-%", 7).WillReturnRows(sqlmock.NewRows([]string{"slug"}))
	h.db.ExpectExec(updateCourseSQL).
		WithArgs(7, "novy-nazev", "Právo", "Nový název", "Jiný lead", "8 vyučovacích hodin", sqlmock.AnyArg(), "Anotace",
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), "Lektorka").
		WillReturnResult(sqlmock.NewResult(0, 1))
	md := expectCourseAudit(h, "course_updated", 7)
	h.db.ExpectQuery(adminGetSQL).WithArgs(7).WillReturnRows(courseRows(updated))
	h.db.ExpectCommit()

	body := strings.Replace(strings.Replace(fullCourseBody, `"Právo v praxi"`, `"Nový název"`, 1), `"lead": "Lead"`, `"lead": "Jiný lead"`, 1)
	res := h.do(http.MethodPut, "/v1/admin/courses/7", body, withXRW, session)
	if res.StatusCode != http.StatusOK || !strings.Contains(res.Body, `"slug":"novy-nazev"`) {
		t.Fatalf("expected 200 with new slug, got %d %s", res.StatusCode, res.Body)
	}
	got := decodeJSON[map[string]any](t, *md)
	if fmt.Sprint(got["changed_fields"]) != "[title lead]" || got["slug_changed"] != true {
		t.Errorf("unexpected audit metadata %s", *md)
	}
	assertNoCourseContent(t, *md)
}

func TestAdminCourseUpdateKeepsSlugAfterFirstPublication(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	// Unpublished again, but it was published once: the slug is fixed.
	current := sampleCourse()
	current.firstPublished = &coursePublishedAt

	h.db.ExpectBegin()
	h.db.ExpectQuery(lockCourseSQL).WithArgs(7).WillReturnRows(courseRows(current))
	h.db.ExpectExec(updateCourseSQL).
		WithArgs(7, "pravo-v-praxi", "Právo", "Nový název", "Lead", "8 vyučovacích hodin", sqlmock.AnyArg(), "Anotace",
			sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), "Lektorka").
		WillReturnResult(sqlmock.NewResult(0, 1))
	md := expectCourseAudit(h, "course_updated", 7)
	h.db.ExpectQuery(adminGetSQL).WithArgs(7).WillReturnRows(courseRows(current))
	h.db.ExpectCommit()

	body := strings.Replace(fullCourseBody, `"Právo v praxi"`, `"Nový název"`, 1)
	res := h.do(http.MethodPut, "/v1/admin/courses/7", body, withXRW, session)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d %s", res.StatusCode, res.Body)
	}
	got := decodeJSON[map[string]any](t, *md)
	if fmt.Sprint(got["changed_fields"]) != "[title]" || got["slug_changed"] != false {
		t.Errorf("unexpected audit metadata %s", *md)
	}
}

func TestAdminCourseUpdateUnchangedTitleKeepsSlug(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	h.db.ExpectBegin()
	h.db.ExpectQuery(lockCourseSQL).WithArgs(7).WillReturnRows(courseRows(sampleCourse()))
	h.db.ExpectExec(updateCourseSQL).WithArgs(7, "pravo-v-praxi", "Právo", "Právo v praxi", "Lead", "8 vyučovacích hodin",
		sqlmock.AnyArg(), "Anotace", sqlmock.AnyArg(), sqlmock.AnyArg(), sqlmock.AnyArg(), "Lektorka").
		WillReturnResult(sqlmock.NewResult(0, 1))
	md := expectCourseAudit(h, "course_updated", 7)
	h.db.ExpectQuery(adminGetSQL).WithArgs(7).WillReturnRows(courseRows(sampleCourse()))
	h.db.ExpectCommit()

	if res := h.do(http.MethodPut, "/v1/admin/courses/7", fullCourseBody, withXRW, session); res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d %s", res.StatusCode, res.Body)
	}
	if got := decodeJSON[map[string]any](t, *md); fmt.Sprint(got["changed_fields"]) != "[]" || got["slug_changed"] != false {
		t.Errorf("unexpected audit metadata %s", *md)
	}
}

func TestAdminCourseUpdateMissingOrDeletedIsNotFound(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	h.db.ExpectBegin()
	h.db.ExpectQuery(lockCourseSQL).WithArgs(8).WillReturnRows(courseRows())
	h.db.ExpectRollback()

	res := h.do(http.MethodPut, "/v1/admin/courses/8", `{"title":"A"}`, withXRW, session)
	if res.StatusCode != http.StatusNotFound || strings.TrimSpace(res.Body) != `{"message":"Course not found."}` {
		t.Fatalf("expected 404, got %d %s", res.StatusCode, res.Body)
	}
}

func TestAdminCourseUpdateValidatesBeforeTransaction(t *testing.T) {
	h := newHarness(t) // no query may run
	session := adminSession(t, h)
	res := h.do(http.MethodPut, "/v1/admin/courses/7", `{"title":"","meta":["a","A"]}`, withXRW, session)
	if res.StatusCode != http.StatusBadRequest || validationFields(t, res.Body) != "title,meta[1]" {
		t.Fatalf("expected field validation, got %d %s", res.StatusCode, res.Body)
	}
}

func TestAdminCourseUpdateAuditFailureRollsBack(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	h.db.ExpectBegin()
	h.db.ExpectQuery(lockCourseSQL).WithArgs(7).WillReturnRows(courseRows(sampleCourse()))
	h.db.ExpectExec(updateCourseSQL).WillReturnResult(sqlmock.NewResult(0, 1))
	h.db.ExpectQuery(insertAuditLogSQL).WillReturnError(errors.New("audit insert failed"))
	h.db.ExpectRollback()

	res := h.do(http.MethodPut, "/v1/admin/courses/7", fullCourseBody, withXRW, session)
	if res.StatusCode != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d %s", res.StatusCode, res.Body)
	}
}

func TestAdminCourseUpdatePublishedKeepsPublishRequirements(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	h.db.ExpectBegin()
	h.db.ExpectQuery(lockCourseSQL).WithArgs(7).WillReturnRows(courseRows(sampleCourse().published()))
	h.db.ExpectRollback()

	// Valid for a draft, but it would empty the published card and detail.
	res := h.do(http.MethodPut, "/v1/admin/courses/7", `{"title":"Právo v praxi","field":"Právo","hours":"8 hodin","lektor":"L"}`, withXRW, session)
	if res.StatusCode != http.StatusBadRequest || validationFields(t, res.Body) != "lead,detail_lead,program" {
		t.Fatalf("expected publish requirements, got %d %s", res.StatusCode, res.Body)
	}
	if !strings.Contains(res.Body, `"message":"Lead is required for publishing."`) ||
		!strings.Contains(res.Body, `"message":"At least one program block is required for publishing."`) {
		t.Fatalf("expected the publishing messages, got %s", res.Body)
	}
}

func TestAdminCourseUpdatePublishedWithCompleteContent(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	current := sampleCourse().published()
	h.db.ExpectBegin()
	h.db.ExpectQuery(lockCourseSQL).WithArgs(7).WillReturnRows(courseRows(current))
	h.db.ExpectExec(updateCourseSQL).WillReturnResult(sqlmock.NewResult(0, 1))
	expectCourseAudit(h, "course_updated", 7)
	h.db.ExpectQuery(adminGetSQL).WithArgs(7).WillReturnRows(courseRows(current))
	h.db.ExpectCommit()

	if res := h.do(http.MethodPut, "/v1/admin/courses/7", fullCourseBody, withXRW, session); res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d %s", res.StatusCode, res.Body)
	}
}
