package server

import (
	"database/sql/driver"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"github.com/Juliemelich/persefona-api/internal/auth"
)

// Admin course SQL as matched by sqlmock (whitespace-normalized regexps).
var (
	selectAdminCourseSQL = regexp.QuoteMeta(`SELECT id, author_id, slug, field, title, lead, hours, meta, detail_lead, for_whom, outcome, program, lektor, position, published_at, first_published_at, created_at, updated_at FROM courses`)
	adminListSQL         = `^` + selectAdminCourseSQL + regexp.QuoteMeta(` WHERE deleted_at IS NULL ORDER BY position ASC, id ASC LIMIT $1 OFFSET $2`) + `$`
	adminListDraftSQL    = `^` + selectAdminCourseSQL + regexp.QuoteMeta(` WHERE deleted_at IS NULL AND published_at IS NULL ORDER BY position ASC, id ASC LIMIT $1 OFFSET $2`) + `$`
	adminListPubSQL      = `^` + selectAdminCourseSQL + regexp.QuoteMeta(` WHERE deleted_at IS NULL AND published_at IS NOT NULL ORDER BY position ASC, id ASC LIMIT $1 OFFSET $2`) + `$`
	adminGetSQL          = `^` + selectAdminCourseSQL + regexp.QuoteMeta(` WHERE id = $1 AND deleted_at IS NULL`) + `$`
)

var adminCourseColumns = []string{
	"id", "author_id", "slug", "field", "title", "lead", "hours", "meta", "detail_lead", "for_whom", "outcome",
	"program", "lektor", "position", "published_at", "first_published_at", "created_at", "updated_at",
}

var (
	courseCreatedAt   = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	coursePublishedAt = time.Date(2026, 4, 5, 6, 7, 8, 0, time.UTC)
)

// courseFixture is a synthetic courses row; zero values give a draft with
// empty arrays.
type courseFixture struct {
	id, position                int
	slug, title                 string
	field, lead, hours          string
	meta, forWhom, outcome      string // PostgreSQL array literals
	detailLead, program, lektor string
	publishedAt, firstPublished *time.Time
}

func sampleCourse() courseFixture {
	return courseFixture{
		id: 7, position: 3, slug: "pravo-v-praxi", title: "Právo v praxi",
		field: "Právo", lead: "Lead", hours: "8 vyučovacích hodin",
		meta: `{"Akreditace MPSV","Optimálně 15 účastníků"}`, forWhom: `{"Sociální pracovníci"}`, outcome: `{}`,
		detailLead: "Anotace", program: `[{"no":"01","title":"Úvod","text":"A"},{"no":"02","title":"Závěr","text":"B"}]`,
		lektor: "Lektorka",
	}
}

func (c courseFixture) published() courseFixture {
	c.publishedAt, c.firstPublished = &coursePublishedAt, &coursePublishedAt
	return c
}

func (c courseFixture) values() []driver.Value {
	orEmpty := func(s, empty string) string {
		if s == "" {
			return empty
		}
		return s
	}
	var pub, first driver.Value
	if c.publishedAt != nil {
		pub = *c.publishedAt
	}
	if c.firstPublished != nil {
		first = *c.firstPublished
	}
	return []driver.Value{
		c.id, 1, c.slug, c.field, c.title, c.lead, c.hours, orEmpty(c.meta, "{}"), c.detailLead,
		orEmpty(c.forWhom, "{}"), orEmpty(c.outcome, "{}"), orEmpty(c.program, "[]"), c.lektor, c.position,
		pub, first, courseCreatedAt, courseCreatedAt,
	}
}

func courseRows(cs ...courseFixture) *sqlmock.Rows {
	rows := sqlmock.NewRows(adminCourseColumns)
	for _, c := range cs {
		rows.AddRow(c.values()...)
	}
	return rows
}

var adminCourseRoutes = []struct{ method, path string }{
	{http.MethodGet, "/v1/admin/courses"},
	{http.MethodPost, "/v1/admin/courses"},
	{http.MethodGet, "/v1/admin/courses/x"},
	{http.MethodPut, "/v1/admin/courses/x"},
	{http.MethodDelete, "/v1/admin/courses/x"},
	{http.MethodPost, "/v1/admin/courses/x/publish"},
	{http.MethodPost, "/v1/admin/courses/x/unpublish"},
	{http.MethodPut, "/v1/admin/courses/order"},
}

var adminCourseKeys = []string{
	"author_id", "created_at", "detail_lead", "field", "first_published_at", "for_whom", "hours", "id", "lead",
	"lektor", "meta", "outcome", "position", "program", "published_at", "slug", "status", "title", "updated_at",
}

// adminSession logs in and returns the options for authenticated requests.
func adminSession(t *testing.T, h *harness) requestOption {
	t.Helper()
	access := cookieByName(h.login(t), auth.AccessTokenCookieName)
	return withCookies(access)
}

func decodeJSON[T any](t *testing.T, body string) T {
	t.Helper()
	var out T
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatalf("invalid JSON %q: %v", body, err)
	}
	return out
}

func sortedKeys(m map[string]any) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return strings.Join(keys, ",")
}

func validationFields(t *testing.T, body string) string {
	t.Helper()
	payload := decodeJSON[struct {
		Message string `json:"message"`
		Errors  []struct {
			Field string `json:"field"`
		} `json:"errors"`
	}](t, body)
	if payload.Message != "Validation failed." {
		t.Fatalf("expected validation response, got %s", body)
	}
	fields := make([]string, 0, len(payload.Errors))
	for _, e := range payload.Errors {
		fields = append(fields, e.Field)
	}
	return strings.Join(fields, ",")
}

func TestAdminCoursesRequireAuthentication(t *testing.T) {
	h := newHarness(t)
	for _, route := range adminCourseRoutes {
		res := h.do(route.method, route.path, `{"title":"x"}`, withXRW)
		if res.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s %s: expected 401 without session, got %d", route.method, route.path, res.StatusCode)
		}
	}
}

func TestAdminCourseMutationsRequireXRequestedWith(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	for _, route := range adminCourseRoutes {
		if route.method == http.MethodGet {
			continue
		}
		if res := h.do(route.method, route.path, `{"title":"x"}`, session); res.StatusCode != http.StatusForbidden {
			t.Errorf("%s %s: expected 403 without X-Requested-With, got %d", route.method, route.path, res.StatusCode)
		}
	}
}

func TestAdminCoursesReachHandlersWhenAuthenticated(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	for _, route := range adminCourseRoutes {
		if route.path == "/v1/admin/courses" || route.path == "/v1/admin/courses/order" {
			continue // covered by their own tests
		}
		// The non-numeric ID is rejected by the handler before any database
		// access, proving the route exists behind authentication and CSRF.
		res := h.do(route.method, route.path, `{"title":"x"}`, withXRW, session)
		if res.StatusCode != http.StatusBadRequest || strings.TrimSpace(res.Body) != `{"message":"Invalid course ID."}` {
			t.Errorf("%s %s: expected 400 from handler, got %d %s", route.method, route.path, res.StatusCode, res.Body)
		}
		if res.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("%s %s: admin responses must not be cached", route.method, route.path)
		}
	}
}

func TestAdminCoursesListShapeAndOrder(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	second := courseFixture{id: 9, position: 3, slug: "b", title: "B"}.published()
	h.db.ExpectQuery(adminListSQL).WithArgs(25, 0).WillReturnRows(courseRows(sampleCourse(), second))

	res := h.do(http.MethodGet, "/v1/admin/courses", "", session)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d %s", res.StatusCode, res.Body)
	}
	if res.Header.Get("Cache-Control") != "no-store" {
		t.Error("admin responses must not be cached")
	}
	payload := decodeJSON[struct {
		Data []map[string]any `json:"data"`
	}](t, res.Body)
	if len(payload.Data) != 2 {
		t.Fatalf("expected 2 courses, got %s", res.Body)
	}
	for _, item := range payload.Data {
		if got := sortedKeys(item); got != strings.Join(adminCourseKeys, ",") {
			t.Fatalf("unexpected keys %s", got)
		}
	}
	// Database order (position ASC, id ASC) is kept as returned.
	first, last := payload.Data[0], payload.Data[1]
	if first["id"] != "7" || last["id"] != "9" {
		t.Fatalf("order not preserved: %s", res.Body)
	}
	if first["status"] != "draft" || first["published_at"] != nil || first["first_published_at"] != nil ||
		first["position"] != float64(3) || first["author_id"] != float64(1) || first["slug"] != "pravo-v-praxi" {
		t.Fatalf("unexpected draft fields %v", first)
	}
	if last["status"] != "published" || last["published_at"] != "2026-04-05T06:07:08Z" ||
		last["first_published_at"] != "2026-04-05T06:07:08Z" || last["created_at"] != "2026-03-04T05:06:07Z" {
		t.Fatalf("unexpected published fields %v", last)
	}
	if !strings.Contains(res.Body, `"program":[{"no":"01","title":"Úvod","text":"A"},{"no":"02","title":"Závěr","text":"B"}]`) ||
		!strings.Contains(res.Body, `"meta":["Akreditace MPSV","Optimálně 15 účastníků"]`) || !strings.Contains(res.Body, `"outcome":[]`) {
		t.Fatalf("lists must keep order and render empty arrays: %s", res.Body)
	}
}

func TestAdminCoursesListEmpty(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	h.db.ExpectQuery(adminListSQL).WithArgs(25, 0).WillReturnRows(courseRows())

	res := h.do(http.MethodGet, "/v1/admin/courses", "", session)
	if res.StatusCode != http.StatusOK || strings.TrimSpace(res.Body) != `{"data":[]}` {
		t.Fatalf("expected empty array, got %d %s", res.StatusCode, res.Body)
	}
}

func TestAdminCoursesListFiltersAndPaging(t *testing.T) {
	cases := map[string]struct {
		query, sql    string
		limit, offset int
	}{
		"draft":     {"?status=draft", adminListDraftSQL, 25, 0},
		"published": {"?status=published&limit=100&offset=5", adminListPubSQL, 100, 5},
		"paging":    {"?limit=1&offset=2147483647", adminListSQL, 1, 2147483647},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			session := adminSession(t, h)
			h.db.ExpectQuery(tc.sql).WithArgs(tc.limit, tc.offset).WillReturnRows(courseRows())
			if res := h.do(http.MethodGet, "/v1/admin/courses"+tc.query, "", session); res.StatusCode != http.StatusOK {
				t.Fatalf("expected 200, got %d %s", res.StatusCode, res.Body)
			}
		})
	}
}

func TestAdminCoursesListRejectsInvalidQuery(t *testing.T) {
	cases := map[string]struct{ query, fields string }{
		"status":       {"?status=deleted", "status"},
		"empty status": {"?status=", "status"},
		"limit":        {"?limit=101", "limit"},
		"offset":       {"?offset=-1", "offset"},
		"all":          {"?limit=0&offset=x&status=all", "limit,offset,status"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t) // no query may run
			session := adminSession(t, h)
			res := h.do(http.MethodGet, "/v1/admin/courses"+tc.query, "", session)
			if res.StatusCode != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d %s", res.StatusCode, res.Body)
			}
			if got := validationFields(t, res.Body); got != tc.fields {
				t.Fatalf("expected fields %q, got %q", tc.fields, got)
			}
		})
	}
}

func TestAdminCourseDetail(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	h.db.ExpectQuery(adminGetSQL).WithArgs(7).WillReturnRows(courseRows(sampleCourse()))

	res := h.do(http.MethodGet, "/v1/admin/courses/7", "", session)
	want := `{"data":{"id":"7","author_id":1,"status":"draft","position":3,"slug":"pravo-v-praxi","field":"Právo",` +
		`"title":"Právo v praxi","lead":"Lead","hours":"8 vyučovacích hodin","meta":["Akreditace MPSV","Optimálně 15 účastníků"],` +
		`"detail_lead":"Anotace","for_whom":["Sociální pracovníci"],"outcome":[],` +
		`"program":[{"no":"01","title":"Úvod","text":"A"},{"no":"02","title":"Závěr","text":"B"}],"lektor":"Lektorka",` +
		`"published_at":null,"first_published_at":null,"created_at":"2026-03-04T05:06:07Z","updated_at":"2026-03-04T05:06:07Z"}}`
	if res.StatusCode != http.StatusOK || strings.TrimSpace(res.Body) != want {
		t.Fatalf("unexpected detail\n got: %d %s\nwant: %s", res.StatusCode, res.Body, want)
	}
}

func TestAdminCourseDetailMissingOrDeletedIsNotFound(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	// Deleted rows are excluded by the query, so they look missing.
	h.db.ExpectQuery(adminGetSQL).WithArgs(8).WillReturnRows(courseRows())

	res := h.do(http.MethodGet, "/v1/admin/courses/8", "", session)
	if res.StatusCode != http.StatusNotFound || strings.TrimSpace(res.Body) != `{"message":"Course not found."}` {
		t.Fatalf("expected 404, got %d %s", res.StatusCode, res.Body)
	}
}

func TestAdminCourseDetailRejectsOutOfRangeID(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	for _, id := range []string{"0", "-1", "2147483648", "1.5"} {
		res := h.do(http.MethodGet, "/v1/admin/courses/"+id, "", session)
		if res.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: expected 400, got %d %s", id, res.StatusCode, res.Body)
		}
	}
}

func TestAdminCourseDatabaseErrorIsGeneric(t *testing.T) {
	h := newHarness(t)
	session := adminSession(t, h)
	h.db.ExpectQuery(adminListSQL).WithArgs(25, 0).WillReturnError(errPQ(`pq: relation "courses" does not exist`))

	res := h.do(http.MethodGet, "/v1/admin/courses", "", session)
	if res.StatusCode != http.StatusInternalServerError || strings.TrimSpace(res.Body) != `{"message":"Internal server error."}` {
		t.Fatalf("expected generic 500, got %d %s", res.StatusCode, res.Body)
	}
}

type errPQ string

func (e errPQ) Error() string { return string(e) }
