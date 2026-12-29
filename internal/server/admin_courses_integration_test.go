//go:build integration

package server

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Juliemelich/persefona-api/internal/aboutpage"
	"github.com/Juliemelich/persefona-api/internal/annualreports"
	"github.com/Juliemelich/persefona-api/internal/articles"
	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/auth"
	"github.com/Juliemelich/persefona-api/internal/config"
	"github.com/Juliemelich/persefona-api/internal/contactspage"
	"github.com/Juliemelich/persefona-api/internal/coursefeedbacks"
	"github.com/Juliemelich/persefona-api/internal/courses"
	"github.com/Juliemelich/persefona-api/internal/educationpage"
	"github.com/Juliemelich/persefona-api/internal/health"
	"github.com/Juliemelich/persefona-api/internal/mediaitems"
	"github.com/Juliemelich/persefona-api/internal/pages"
	"github.com/Juliemelich/persefona-api/internal/services"
	"github.com/Juliemelich/persefona-api/internal/staff"
	"github.com/Juliemelich/persefona-api/internal/support"
	"github.com/Juliemelich/persefona-api/internal/testenv"
)

// Run with: make test-integration
//
// Drives the real router and real course/audit services against the
// test database (testenv refuses any other target). Only authentication uses the in-memory fakes of router_test.go. Every fixture is
// synthetic and unique to the run; the test deletes its own staff, courses
// and course audit rows afterwards. It tolerates other rows in the database.
func TestAdminCoursesLifecycleAgainstPostgres(t *testing.T) {
	db := testenv.Postgres(t)
	ctx := context.Background()

	run := strconv.FormatInt(time.Now().UnixNano(), 36)
	email := "courses-admin-it-" + run + "@example.invalid"
	var staffID int
	if err := db.QueryRowContext(ctx, `INSERT INTO staff (full_name, email, password) VALUES ('Synthetic', $1, 'x') RETURNING id`, email).Scan(&staffID); err != nil {
		t.Fatalf("insert staff: %v", err)
	}
	// Reordering renumbers every non-deleted course, so remember the
	// positions of courses that are not this run's and restore them.
	otherPositions := coursePositions(t, db)
	t.Cleanup(func() {
		for id, position := range otherPositions {
			if _, err := db.ExecContext(ctx, `UPDATE courses SET position = $2 WHERE id = $1`, id, position); err != nil {
				t.Errorf("restore position: %v", err)
			}
		}
		for _, q := range []string{
			`DELETE FROM audit_logs WHERE action = 'courses_reordered' AND actor_type = 'staff' AND actor_id = $1`,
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
	courseBody := func(name string) string {
		return fmt.Sprintf(`{"field":"Právo","title":%q,"lead":"Lead","hours":"8 vyučovacích hodin","meta":["b","a"],`+
			`"detail_lead":"Anotace","for_whom":["z","y"],"outcome":[],`+
			`"program":[{"no":"01","title":"Úvod","text":"A"},{"no":"02","title":"Závěr","text":"B"}],"lektor":"Lektorka"}`,
			title(name))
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
	create := func(name string) adminCourse {
		t.Helper()
		res := h.do(http.MethodPost, "/v1/admin/courses", courseBody(name), withXRW, session)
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

	// adminIDs pages through the whole admin list and returns every
	// non-deleted course ID in admin order, plus this run's slugs.
	adminIDs := func() (ids []string, runSlugs string) {
		t.Helper()
		slugs := []string{}
		for offset := 0; ; offset += 100 {
			res := h.do(http.MethodGet, fmt.Sprintf("/v1/admin/courses?limit=100&offset=%d", offset), "", session)
			mustStatus(res, http.StatusOK, "admin list")
			page := decodeJSON[struct{ Data []adminCourse }](t, res.Body).Data
			for _, x := range page {
				ids = append(ids, x.ID)
				if x.AuthorID == staffID {
					slugs = append(slugs, x.Slug)
				}
			}
			if len(page) < 100 {
				return ids, strings.Join(slugs, ",")
			}
		}
	}
	// reorderBody puts first at the front, keeping every other course in
	// its current admin order.
	reorderBody := func(first ...adminCourse) string {
		t.Helper()
		all, _ := adminIDs()
		front := make([]string, 0, len(first))
		isFront := map[string]bool{}
		for _, x := range first {
			front = append(front, x.ID)
			isFront[x.ID] = true
		}
		for _, id := range all {
			if !isFront[id] {
				front = append(front, id)
			}
		}
		return `{"ids":["` + strings.Join(front, `","`) + `"]}`
	}

	// --- create drafts: invisible publicly, slug from the title, each new
	// course at the end of the order.
	a := create("Alfa")
	b := create("Beta")
	c := create("Gama")
	if a.Status != "draft" || a.AuthorID != staffID || a.Slug != slugOf("Alfa") || a.PublishedAt != nil ||
		len(a.Program) != 2 || a.Program[0].No != "01" || strings.Join(a.Meta, ",") != "b,a" {
		t.Fatalf("unexpected draft %+v", a)
	}
	if a.Position >= b.Position || b.Position >= c.Position {
		t.Fatalf("new courses must go to the end: %d %d %d", a.Position, b.Position, c.Position)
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
	mustStatus(h.do(http.MethodPost, "/v1/admin/courses", `{"title":""}`, withXRW, session), http.StatusBadRequest, "invalid create")
	mustStatus(h.do(http.MethodPut, path(a, ""), `{"title":"x","meta":[" "]}`, withXRW, session), http.StatusBadRequest, "invalid update")
	if countCourses() != before {
		t.Fatal("invalid input must not create rows")
	}

	// --- the slug follows the title before the first publication.
	positionBefore := a.Position
	res := h.do(http.MethodPut, path(a, ""), courseBody("Alef"), withXRW, session)
	mustStatus(res, http.StatusOK, "rename draft")
	a = decodeJSON[struct{ Data adminCourse }](t, res.Body).Data
	if a.Slug != slugOf("Alef") || a.Position != positionBefore {
		t.Fatalf("draft slug must follow the title and the position stay: %+v", a)
	}

	// --- publish: public order is the creation order so far.
	for _, x := range []adminCourse{a, b, c} {
		mustStatus(h.do(http.MethodPost, path(x, "/publish"), "", withXRW, session), http.StatusOK, "publish")
	}
	mustStatus(h.do(http.MethodPost, path(a, "/publish"), "", withXRW, session), http.StatusConflict, "publish twice")
	if got, want := publicSlugs(), strings.Join([]string{a.Slug, b.Slug, c.Slug}, ","); got != want {
		t.Fatalf("public order %q, want %q", got, want)
	}

	// --- reorder: malformed lists are 400, a stale list is 409, and a full
	// list sets the public and admin order in one audit event.
	all, _ := adminIDs()
	mustStatus(h.do(http.MethodPut, "/v1/admin/courses/order", `{"ids":["`+strings.Join(append(all, all[0]), `","`)+`"]}`, withXRW, session),
		http.StatusBadRequest, "duplicate ID")
	mustStatus(h.do(http.MethodPut, "/v1/admin/courses/order", `{"ids":["`+strings.Join(append(all, "2147483647"), `","`)+`"]}`, withXRW, session),
		http.StatusBadRequest, "unknown ID")
	mustStatus(h.do(http.MethodPut, "/v1/admin/courses/order", `{"ids":["`+strings.Join(all[1:], `","`)+`"]}`, withXRW, session),
		http.StatusConflict, "missing ID")
	order := reorderBody(c, a, b)
	res = h.do(http.MethodPut, "/v1/admin/courses/order", order, withXRW, session)
	mustStatus(res, http.StatusOK, "reorder")
	reordered := decodeJSON[struct{ Data []adminCourse }](t, res.Body).Data
	if len(reordered) != len(all) || reordered[0].ID != c.ID || reordered[1].ID != a.ID || reordered[2].ID != b.ID {
		t.Fatalf("reorder response must list every course in the new order: %+v", reordered)
	}
	for i, x := range reordered {
		if x.Position != i {
			t.Fatalf("positions must follow the list index: %+v", reordered)
		}
	}
	if got, want := publicSlugs(), strings.Join([]string{c.Slug, a.Slug, b.Slug}, ","); got != want {
		t.Fatalf("public order after reorder %q, want %q", got, want)
	}
	var reorderSubject, reorderEntity sql.NullInt64
	var reorderMetadata string
	if err := db.QueryRowContext(ctx, `
		SELECT subject_id, entity_id, metadata::text FROM audit_logs
		WHERE action = 'courses_reordered' AND actor_type = 'staff' AND actor_id = $1 AND subject_type = 'course' AND entity = 'course'
	`, staffID).Scan(&reorderSubject, &reorderEntity, &reorderMetadata); err != nil {
		t.Fatalf("expected exactly one courses_reordered event: %v", err)
	}
	wantIDs := strings.Join(decodeJSON[struct{ IDs []string }](t, order).IDs, ", ")
	if reorderSubject.Valid || reorderEntity.Valid ||
		reorderMetadata != fmt.Sprintf(`{"ids": [%s], "count": %d}`, wantIDs, len(all)) {
		t.Fatalf("unexpected courses_reordered event %v %v %s", reorderSubject, reorderEntity, reorderMetadata)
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
	mustStatus(h.do(http.MethodPut, path(a, ""), courseBody("Aleph"), withXRW, session), http.StatusOK, "rename published")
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
	res = h.do(http.MethodPut, path(a, ""), courseBody("Alpha"), withXRW, session)
	mustStatus(res, http.StatusOK, "rename unpublished")
	if got := decodeJSON[struct{ Data adminCourse }](t, res.Body).Data; got.Slug != a.Slug || got.Position != 1 {
		t.Fatalf("slug and position must stay after first publication: %+v", got)
	}
	mustStatus(h.do(http.MethodPost, path(a, "/publish"), "", withXRW, session), http.StatusOK, "republish")
	if got, want := publicSlugs(), strings.Join([]string{c.Slug, a.Slug, b.Slug}, ","); got != want {
		t.Fatalf("public order after republishing %q, want %q", got, want)
	}

	// --- soft delete: gone everywhere, slug stays reserved.
	if res := h.do(http.MethodDelete, path(b, ""), "", withXRW, session); res.StatusCode != http.StatusNoContent {
		t.Fatalf("delete: %d %s", res.StatusCode, res.Body)
	}
	for _, r := range []struct{ method, suffix string }{
		{http.MethodGet, ""}, {http.MethodPut, ""}, {http.MethodDelete, ""}, {http.MethodPost, "/publish"}, {http.MethodPost, "/unpublish"},
	} {
		mustStatus(h.do(r.method, path(b, r.suffix), courseBody("Beta"), withXRW, session), http.StatusNotFound, "deleted "+r.method+r.suffix)
	}
	if publicStatus(b.Slug) != http.StatusNotFound || publicSlugs() != strings.Join([]string{c.Slug, a.Slug}, ",") {
		t.Fatal("deleted course must not be public")
	}
	// The order the admin loaded before the delete is stale now.
	mustStatus(h.do(http.MethodPut, "/v1/admin/courses/order", order, withXRW, session), http.StatusConflict, "reorder with deleted course")
	if again := create("Beta"); again.Slug != b.Slug+"-2" {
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
			results[i] = h.do(http.MethodPost, "/v1/admin/courses", courseBody("Souběh"), withXRW, session)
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
			results[i] = h.do(http.MethodPut, path(c, ""), courseBody(fmt.Sprintf("Gama %d", i)), withXRW, session)
		}()
	}
	wg.Wait()
	for _, res := range results {
		mustStatus(res, http.StatusOK, "concurrent update")
	}
	var position, updates int
	if err := db.QueryRowContext(ctx, `SELECT position FROM courses WHERE id = $1`, c.ID).Scan(&position); err != nil || position != 0 {
		t.Fatalf("updates must keep the position, got %d %v", position, err)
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

func coursePositions(t *testing.T, db *sql.DB) map[int]int {
	t.Helper()
	rows, err := db.QueryContext(context.Background(), `SELECT id, position FROM courses`)
	if err != nil {
		t.Fatalf("read positions: %v", err)
	}
	defer func() { _ = rows.Close() }()
	positions := map[int]int{}
	for rows.Next() {
		var id, position int
		if err := rows.Scan(&id, &position); err != nil {
			t.Fatalf("scan positions: %v", err)
		}
		positions[id] = position
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read positions: %v", err)
	}
	return positions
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
	handler := NewRouter(cfg, authSvc, articles.NewService(db, auditSvc), courses.NewService(db, auditSvc), aboutpage.NewService(db, auditSvc), contactspage.NewService(db, auditSvc), annualreports.NewService(db, auditSvc), support.NewService(db, auditSvc), pages.NewService(db, auditSvc), services.NewService(db, auditSvc), educationpage.NewService(db, auditSvc), coursefeedbacks.NewService(db, auditSvc), mediaitems.NewService(db, auditSvc), nil, health.NewReadiness(time.Second))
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
