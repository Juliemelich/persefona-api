//go:build integration

package server

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Juliemelich/persefona-api/internal/articles"
	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/auth"
	"github.com/Juliemelich/persefona-api/internal/config"
	"github.com/Juliemelich/persefona-api/internal/courses"
	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/health"
	"github.com/Juliemelich/persefona-api/internal/staff"
)

// Run with: DB_CONNECTION_STRING=postgres://...@localhost:5434/... go test -tags integration -run AdminCoursesLifecycle ./internal/server/
//
// Drives the real router and real course/audit services against a migrated
// local database (database.OpenLocalDB refuses any other target). Only
// authentication uses the in-memory fakes of router_test.go. Every fixture is
// synthetic and unique to the run; the test deletes its own staff, courses
// and course audit rows afterwards. It tolerates other rows in the database.
func TestAdminCoursesLifecycleAgainstPostgres(t *testing.T) {
	dsn := os.Getenv("DB_CONNECTION_STRING")
	if dsn == "" {
		t.Skip("DB_CONNECTION_STRING not set")
	}
	db, err := database.OpenLocalDB(dsn, os.LookupEnv)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()

	run := strconv.FormatInt(time.Now().UnixNano(), 36)
	email := "courses-admin-it-" + run + "@example.invalid"
	var staffID int
	if err := db.QueryRowContext(ctx, `INSERT INTO staff (full_name, email, password) VALUES ('Synthetic', $1, 'x') RETURNING id`, email).Scan(&staffID); err != nil {
		t.Fatalf("insert staff: %v", err)
	}
	t.Cleanup(func() {
		for _, q := range []string{
			`DELETE FROM audit_logs WHERE entity = 'course' AND entity_id IN (SELECT id FROM courses WHERE author_id = $1)`,
			`DELETE FROM courses WHERE author_id = $1`,
			`DELETE FROM staff WHERE id = $1`,
		} {
			if _, err := db.ExecContext(ctx, q, staffID); err != nil {
				t.Errorf("cleanup: %v", err)
			}
		}
	})

	h := newIntegrationHarness(t, db, staffID, email)
	session := h.integrationLogin(t, email)

	title := func(name string) string { return "IT " + name + " " + run }
	slugOf := func(name string) string { return "it-" + strings.ToLower(name) + "-" + run }
	courseBody := func(name string, position int) string {
		return fmt.Sprintf(`{"field":"Právo","title":%q,"lead":"Lead","hours":"8 vyučovacích hodin","meta":["b","a"],`+
			`"detail_lead":"Anotace","for_whom":["z","y"],"outcome":[],`+
			`"program":[{"no":"01","title":"Úvod","text":"A"},{"no":"02","title":"Závěr","text":"B"}],"lektor":"Lektorka","position":%d}`,
			title(name), position)
	}
	type adminCourse struct {
		ID               string  `json:"id"`
		AuthorID         int     `json:"author_id"`
		Status           string  `json:"status"`
		Position         int     `json:"position"`
		Slug             string  `json:"slug"`
		PublishedAt      *string `json:"published_at"`
		FirstPublishedAt *string `json:"first_published_at"`
		Program          []struct {
			No string `json:"no"`
		} `json:"program"`
		Meta []string `json:"meta"`
	}
	mustStatus := func(res *response, want int, what string) {
		t.Helper()
		if res.StatusCode != want {
			t.Fatalf("%s: expected %d, got %d %s", what, want, res.StatusCode, res.Body)
		}
	}
	create := func(name string, position int) adminCourse {
		t.Helper()
		res := h.do(http.MethodPost, "/v1/admin/courses", courseBody(name, position), withXRW, session)
		mustStatus(res, http.StatusCreated, "create "+name)
		return decodeJSON[struct{ Data adminCourse }](t, res.Body).Data
	}
	path := func(c adminCourse, suffix string) string { return "/v1/admin/courses/" + c.ID + suffix }
	publicStatus := func(slug string) int {
		t.Helper()
		return h.do(http.MethodGet, "/v1/courses/"+slug, "").StatusCode
	}
	// publicSlugs pages through the whole public list and keeps only this
	// run's slugs, in list order.
	publicSlugs := func() string {
		t.Helper()
		out := []string{}
		for offset := 0; ; offset += 100 {
			res := h.do(http.MethodGet, fmt.Sprintf("/v1/courses?limit=100&offset=%d", offset), "")
			mustStatus(res, http.StatusOK, "public list")
			page := decodeJSON[struct {
				Data []struct{ Slug string } `json:"data"`
			}](t, res.Body).Data
			for _, c := range page {
				if strings.HasSuffix(c.Slug, run) || strings.Contains(c.Slug, run+"-") {
					out = append(out, c.Slug)
				}
			}
			if len(page) < 100 {
				return strings.Join(out, ",")
			}
		}
	}

	// --- create drafts: invisible publicly, slug from the title, order kept.
	a := create("Alfa", 5)
	b := create("Beta", 5)
	c := create("Gama", 1)
	if a.Status != "draft" || a.AuthorID != staffID || a.Slug != slugOf("Alfa") || a.Position != 5 || a.PublishedAt != nil ||
		len(a.Program) != 2 || a.Program[0].No != "01" || strings.Join(a.Meta, ",") != "b,a" {
		t.Fatalf("unexpected draft %+v", a)
	}
	if publicStatus(a.Slug) != http.StatusNotFound || publicSlugs() != "" {
		t.Fatal("drafts must not be public")
	}
	var storedProgram string
	if err := db.QueryRowContext(ctx, `SELECT program::text FROM courses WHERE id = $1`, a.ID).Scan(&storedProgram); err != nil ||
		!strings.Contains(storedProgram, `"no": "01"`) {
		t.Fatalf("program number must be stored as the string \"01\": %q %v", storedProgram, err)
	}

	// --- invalid input changes nothing.
	countCourses := func() int {
		t.Helper()
		var n int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM courses WHERE author_id = $1`, staffID).Scan(&n); err != nil {
			t.Fatalf("count: %v", err)
		}
		return n
	}
	before := countCourses()
	mustStatus(h.do(http.MethodPost, "/v1/admin/courses", `{"title":"","position":-1}`, withXRW, session), http.StatusBadRequest, "invalid create")
	mustStatus(h.do(http.MethodPut, path(a, ""), `{"title":"x","meta":[" "]}`, withXRW, session), http.StatusBadRequest, "invalid update")
	if countCourses() != before {
		t.Fatal("invalid input must not create rows")
	}

	// --- the slug follows the title before the first publication.
	res := h.do(http.MethodPut, path(a, ""), strings.Replace(courseBody("Alef", 5), `,"position":5`, "", 1), withXRW, session)
	mustStatus(res, http.StatusOK, "rename draft")
	a = decodeJSON[struct{ Data adminCourse }](t, res.Body).Data
	if a.Slug != slugOf("Alef") || a.Position != 5 {
		t.Fatalf("draft slug must follow the title and omitted position stay: %+v", a)
	}

	// --- publish: public order is position ASC, id ASC; admin agrees.
	for _, x := range []adminCourse{a, b, c} {
		mustStatus(h.do(http.MethodPost, path(x, "/publish"), "", withXRW, session), http.StatusOK, "publish")
	}
	mustStatus(h.do(http.MethodPost, path(a, "/publish"), "", withXRW, session), http.StatusConflict, "publish twice")
	if got, want := publicSlugs(), strings.Join([]string{c.Slug, a.Slug, b.Slug}, ","); got != want {
		t.Fatalf("public order %q, want %q", got, want)
	}
	res = h.do(http.MethodGet, "/v1/admin/courses?status=published&limit=100", "", session)
	mustStatus(res, http.StatusOK, "admin list")
	var adminOrder []string
	for _, x := range decodeJSON[struct{ Data []adminCourse }](t, res.Body).Data {
		if x.AuthorID == staffID {
			adminOrder = append(adminOrder, x.Slug)
		}
	}
	if strings.Join(adminOrder, ",") != strings.Join([]string{c.Slug, a.Slug, b.Slug}, ",") {
		t.Fatalf("admin order %v must match public order", adminOrder)
	}

	// --- after publication the slug is fixed, also after unpublishing.
	mustStatus(h.do(http.MethodPut, path(a, ""), courseBody("Aleph", 5), withXRW, session), http.StatusOK, "rename published")
	if publicStatus(a.Slug) != http.StatusOK {
		t.Fatal("published slug must be preserved on rename")
	}
	res = h.do(http.MethodPost, path(a, "/unpublish"), "", withXRW, session)
	mustStatus(res, http.StatusOK, "unpublish")
	unpublished := decodeJSON[struct{ Data adminCourse }](t, res.Body).Data
	if unpublished.PublishedAt != nil || unpublished.FirstPublishedAt == nil || unpublished.Slug != a.Slug {
		t.Fatalf("unpublish must clear only published_at: %+v", unpublished)
	}
	mustStatus(h.do(http.MethodPost, path(a, "/unpublish"), "", withXRW, session), http.StatusConflict, "unpublish twice")
	if publicStatus(a.Slug) != http.StatusNotFound {
		t.Fatal("unpublished course must not be public")
	}
	res = h.do(http.MethodPut, path(a, ""), courseBody("Alpha", 0), withXRW, session)
	mustStatus(res, http.StatusOK, "rename unpublished")
	if got := decodeJSON[struct{ Data adminCourse }](t, res.Body).Data; got.Slug != a.Slug || got.Position != 0 {
		t.Fatalf("slug must stay after first publication: %+v", got)
	}
	mustStatus(h.do(http.MethodPost, path(a, "/publish"), "", withXRW, session), http.StatusOK, "republish")
	if got, want := publicSlugs(), strings.Join([]string{a.Slug, c.Slug, b.Slug}, ","); got != want {
		t.Fatalf("public order after reposition %q, want %q", got, want)
	}

	// --- soft delete: gone everywhere, slug stays reserved.
	if res := h.do(http.MethodDelete, path(b, ""), "", withXRW, session); res.StatusCode != http.StatusNoContent {
		t.Fatalf("delete: %d %s", res.StatusCode, res.Body)
	}
	for _, r := range []struct{ method, suffix string }{
		{http.MethodGet, ""}, {http.MethodPut, ""}, {http.MethodDelete, ""}, {http.MethodPost, "/publish"}, {http.MethodPost, "/unpublish"},
	} {
		mustStatus(h.do(r.method, path(b, r.suffix), courseBody("Beta", 5), withXRW, session), http.StatusNotFound, "deleted "+r.method+r.suffix)
	}
	if publicStatus(b.Slug) != http.StatusNotFound || publicSlugs() != strings.Join([]string{a.Slug, c.Slug}, ",") {
		t.Fatal("deleted course must not be public")
	}
	if again := create("Beta", 5); again.Slug != b.Slug+"-2" {
		t.Fatalf("soft-deleted slug must stay reserved, got %q", again.Slug)
	}

	// --- concurrent creates with one title all succeed with unique slugs
	// (uq_courses_slug conflicts are retried).
	const parallel = 4
	results := make([]*response, parallel)
	var wg sync.WaitGroup
	for i := range parallel {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i] = h.do(http.MethodPost, "/v1/admin/courses", courseBody("Souběh", 0), withXRW, session)
		}()
	}
	wg.Wait()
	seen := map[string]bool{}
	for _, res := range results {
		mustStatus(res, http.StatusCreated, "concurrent create")
		s := decodeJSON[struct{ Data adminCourse }](t, res.Body).Data.Slug
		if seen[s] || !strings.HasPrefix(s, "it-soubeh-"+run) {
			t.Fatalf("concurrent slugs must be unique, got %q twice or unexpected", s)
		}
		seen[s] = true
	}

	// --- concurrent updates of one course serialize on the row lock.
	for i := range parallel {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i] = h.do(http.MethodPut, path(c, ""), courseBody("Gama", 10+i), withXRW, session)
		}()
	}
	wg.Wait()
	for _, res := range results {
		mustStatus(res, http.StatusOK, "concurrent update")
	}
	var position, updates int
	if err := db.QueryRowContext(ctx, `SELECT position FROM courses WHERE id = $1`, c.ID).Scan(&position); err != nil || position < 10 || position >= 10+parallel {
		t.Fatalf("unexpected final position %d %v", position, err)
	}
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM audit_logs WHERE entity = 'course' AND entity_id = $1 AND action = 'course_updated'`, c.ID).Scan(&updates); err != nil || updates != parallel {
		t.Fatalf("expected %d update events, got %d %v", parallel, updates, err)
	}

	// --- one audit event per actual mutation, same actor/subject/entity,
	// without course text.
	rows, err := db.QueryContext(ctx, `
		SELECT action, actor_type, actor_id, subject_type, subject_id, entity_id, metadata::text
		FROM audit_logs WHERE entity = 'course' AND entity_id = $1 ORDER BY id
	`, a.ID)
	if err != nil {
		t.Fatalf("audit query: %v", err)
	}
	defer rows.Close()
	var actions []string
	for rows.Next() {
		var action, actorType, subjectType, metadata string
		var actorID, subjectID, entityID int
		if err := rows.Scan(&action, &actorType, &actorID, &subjectType, &subjectID, &entityID, &metadata); err != nil {
			t.Fatalf("audit scan: %v", err)
		}
		if actorType != "staff" || actorID != staffID || subjectType != "course" || strconv.Itoa(subjectID) != a.ID || strconv.Itoa(entityID) != a.ID {
			t.Errorf("unexpected audit row %s %s %d %s %d", action, actorType, actorID, subjectType, subjectID)
		}
		for _, forbidden := range []string{run, "Lead", "Anotace", "Lektorka", "Úvod", "Právo"} {
			if strings.Contains(metadata, forbidden) {
				t.Errorf("audit metadata of %s contains course content %q: %s", action, forbidden, metadata)
			}
		}
		actions = append(actions, action)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("audit rows: %v", err)
	}
	want := "course_created,course_updated,course_published,course_updated,course_unpublished,course_updated,course_published"
	if got := strings.Join(actions, ","); got != want {
		t.Fatalf("audit actions\n got: %s\nwant: %s", got, want)
	}
	var deleted bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM audit_logs WHERE entity = 'course' AND entity_id = $1 AND action = 'course_deleted')`, b.ID).Scan(&deleted); err != nil || !deleted {
		t.Fatalf("expected course_deleted event: %v", err)
	}
	var firstPublished sql.NullTime
	if err := db.QueryRowContext(ctx, `SELECT first_published_at FROM courses WHERE id = $1`, a.ID).Scan(&firstPublished); err != nil ||
		!firstPublished.Valid || *unpublished.FirstPublishedAt != firstPublished.Time.UTC().Format(time.RFC3339) {
		t.Fatalf("republishing must keep the first publication time: %v %v", firstPublished, err)
	}
}

// newIntegrationHarness wires the real router to db. The fake staff member
// has the synthetic database staff ID, so it is a valid course author.
func newIntegrationHarness(t *testing.T, db *sql.DB, staffID int, email string) *harness {
	t.Helper()
	cfg := &config.Config{
		JwtSecret:          strings.Repeat("j", 32),
		HmacSecretKey:      strings.Repeat("h", 32),
		CorsAllowedOrigins: []string{allowedOrigin},
	}
	throttle := &fakeThrottle{failures: map[string]int{}}
	staffSvc := &fakeStaff{members: map[int]*staff.Staff{staffID: {ID: staffID, FullName: "Synthetic", Email: email, Password: passwordHash}}}
	store := &fakeStore{tokens: map[string]*auth.RefreshToken{}, revoked: map[uuid.UUID]bool{}}
	authSvc := auth.NewService(cfg, staffSvc, store, throttle)
	auditSvc := audit.NewService(db)
	handler := NewRouter(cfg, authSvc, articles.NewService(db, auditSvc), courses.NewService(db, auditSvc), nil, health.NewReadiness(time.Second))
	return &harness{handler: handler, throttle: throttle, staff: staffSvc, store: store, cfg: cfg}
}

func (h *harness) integrationLogin(t *testing.T, email string) requestOption {
	t.Helper()
	res := h.do(http.MethodPost, "/v1/auth/staff/login", `{"email":"`+email+`","password":"`+testPassword+`"}`, withXRW)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("login failed: %d %s", res.StatusCode, res.Body)
	}
	return withCookies(cookieByName(res, auth.AccessTokenCookieName))
}
