package articles

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/go-chi/chi/v5"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/auth"
	"github.com/Juliemelich/persefona-api/internal/images"
	"github.com/Juliemelich/persefona-api/internal/staff"
)

var (
	publicListKeys   = []string{"cover_image_alt", "cover_image_url", "id", "perex", "published_at", "reading_minutes", "slug", "title"}
	publicDetailKeys = append(append([]string{}, publicListKeys...), "content_html", "updated_at")
	adminKeys        = []string{
		"author_id", "content_html", "cover_image_alt", "cover_image_url", "created_at", "id", "is_machine_translated",
		"language", "perex", "published_at", "reading_minutes", "slug", "status", "title", "updated_at",
	}
)

// newTestRouter mounts the handlers like server.NewRouter does. When actor is
// set it is injected as the authenticated staff member, standing in for
// auth.AuthMiddleware.Authenticate.
func newTestRouter(h *Handlers, actor *staff.Staff) http.Handler {
	r := chi.NewRouter()
	r.Get("/v1/articles", h.ListPublished)
	r.Get("/v1/articles/{slug}", h.GetPublished)
	r.Route("/v1/admin/articles", func(r chi.Router) {
		if actor != nil {
			r.Use(func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					next.ServeHTTP(w, r.WithContext(auth.ContextWithStaff(r.Context(), actor)))
				})
			})
		}
		r.Get("/", h.List)
		r.Post("/", h.Create)
		r.Get("/{id}", h.Get)
		r.Put("/{id}", h.Update)
		r.Delete("/{id}", h.Delete)
		r.Post("/{id}/publish", h.Publish)
		r.Post("/{id}/unpublish", h.Unpublish)
		r.Put("/{id}/cover", h.UploadCover)
		r.Delete("/{id}/cover", h.RemoveCover)
	})
	return r
}

type testResponse struct {
	status int
	body   string
}

const testImagesBaseURL = "https://images.example.com/persefona"

func newHandlerHarness(t *testing.T) (func(method, path, body string) testResponse, sqlmock.Sqlmock) {
	t.Helper()
	return newHandlerHarnessWithImages(t, testImagesBaseURL)
}

func newHandlerHarnessWithImages(t *testing.T, imagesBaseURL string) (func(method, path, body string) testResponse, sqlmock.Sqlmock) {
	t.Helper()
	svc, mock := newMockService(t)
	router := newTestRouter(NewHandlers(svc, images.NewURLBuilder(imagesBaseURL)), &staff.Staff{ID: staffActorID})
	return func(method, path, body string) testResponse {
		var reader io.Reader
		if body != "" {
			reader = strings.NewReader(body)
		}
		req := httptest.NewRequest(method, path, reader)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return testResponse{status: rec.Code, body: rec.Body.String()}
	}, mock
}

func decode[T any](t *testing.T, body string) T {
	t.Helper()
	var out T
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatalf("invalid JSON %q: %v", body, err)
	}
	return out
}

func assertKeys(t *testing.T, obj map[string]any, want []string) {
	t.Helper()
	got := make([]string, 0, len(obj))
	for k := range obj {
		got = append(got, k)
	}
	sort.Strings(got)
	w := append([]string{}, want...)
	sort.Strings(w)
	if strings.Join(got, ",") != strings.Join(w, ",") {
		t.Fatalf("unexpected keys\n got: %v\nwant: %v", got, w)
	}
}

func assertValidationFields(t *testing.T, res testResponse, fields ...string) {
	t.Helper()
	if res.status != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d %s", res.status, res.body)
	}
	payload := decode[struct {
		Message string `json:"message"`
		Errors  []struct {
			Field   string `json:"field"`
			Message string `json:"message"`
		} `json:"errors"`
	}](t, res.body)
	if payload.Message == "" {
		t.Fatalf("expected message, got %s", res.body)
	}
	got := []string{}
	for _, e := range payload.Errors {
		if e.Message == "" {
			t.Errorf("field %s has no message", e.Field)
		}
		got = append(got, e.Field)
	}
	if strings.Join(got, ",") != strings.Join(fields, ",") {
		t.Fatalf("expected fields %v, got %v", fields, got)
	}
}

func assertErrorMessage(t *testing.T, res testResponse, status int) {
	t.Helper()
	if res.status != status {
		t.Fatalf("expected %d, got %d %s", status, res.status, res.body)
	}
	payload := decode[map[string]any](t, res.body)
	assertKeys(t, payload, []string{"message"})
	if msg, _ := payload["message"].(string); msg == "" {
		t.Fatalf("expected non-empty message, got %s", res.body)
	}
}

func TestPublicListUsesDefaultPagingAndExactContract(t *testing.T) {
	do, mock := newHandlerHarness(t)
	prague := time.FixedZone("CET", 2*60*60)
	local := time.Date(2026, 3, 1, 12, 30, 0, 123456000, prague)
	row := sampleRow()
	row.publishedAt = &local
	alt := "Alt text that must not leak"
	row.coverAlt = &alt
	mock.ExpectQuery(listPublishedSQL).WithArgs("cs", 100, 0).WillReturnRows(rows(row))

	res := do(http.MethodGet, "/v1/articles", "")
	if res.status != http.StatusOK {
		t.Fatalf("expected 200, got %d %s", res.status, res.body)
	}
	payload := decode[map[string][]map[string]any](t, res.body)
	if len(payload) != 1 || len(payload["data"]) != 1 {
		t.Fatalf("expected {data:[...]} envelope, got %s", res.body)
	}
	item := payload["data"][0]
	assertKeys(t, item, publicListKeys)

	want := map[string]any{
		"id":              "42",
		"slug":            defaultSampleSlug,
		"title":           defaultSampleTitle,
		"perex":           defaultSamplePerex,
		"published_at":    "2026-03-01T10:30:00Z",
		"reading_minutes": float64(defaultSampleMinutes),
		"cover_image_url": nil,
		"cover_image_alt": nil,
	}
	for k, v := range want {
		if item[k] != v {
			t.Errorf("%s: expected %#v, got %#v", k, v, item[k])
		}
	}
	if strings.Contains(res.body, "is_featured") {
		t.Error("is_featured must be omitted entirely")
	}
}

func TestPublicListEmptyIsArrayNotNull(t *testing.T) {
	do, mock := newHandlerHarness(t)
	mock.ExpectQuery(listPublishedSQL).WithArgs("cs", 3, 6).WillReturnRows(rows())

	res := do(http.MethodGet, "/v1/articles?limit=3&offset=6", "")
	if res.status != http.StatusOK || strings.TrimSpace(res.body) != `{"data":[]}` {
		t.Fatalf("expected empty array, got %d %s", res.status, res.body)
	}
}

func TestPublicListAcceptsMaximumLimit(t *testing.T) {
	do, mock := newHandlerHarness(t)
	mock.ExpectQuery(listPublishedSQL).WithArgs("cs", 100, 0).WillReturnRows(rows())

	if res := do(http.MethodGet, "/v1/articles?limit=100", ""); res.status != http.StatusOK {
		t.Fatalf("expected 200, got %d %s", res.status, res.body)
	}
}

func TestPublicListValidatesPaging(t *testing.T) {
	cases := map[string]struct {
		query  string
		fields []string
	}{
		"zero limit":      {"limit=0", []string{"limit"}},
		"limit above max": {"limit=101", []string{"limit"}},
		"negative limit":  {"limit=-1", []string{"limit"}},
		"non numeric":     {"limit=abc", []string{"limit"}},
		"empty limit":     {"limit=", []string{"limit"}},
		"negative offset": {"offset=-1", []string{"offset"}},
		"bad offset":      {"offset=1.5", []string{"offset"}},
		"both invalid":    {"limit=x&offset=y", []string{"limit", "offset"}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			do, _ := newHandlerHarness(t)
			assertValidationFields(t, do(http.MethodGet, "/v1/articles?"+tc.query, ""), tc.fields...)
		})
	}
}

func TestPublicListInternalError(t *testing.T) {
	do, mock := newHandlerHarness(t)
	mock.ExpectQuery(listPublishedSQL).WillReturnError(errors.New("connection reset"))

	res := do(http.MethodGet, "/v1/articles", "")
	assertErrorMessage(t, res, http.StatusInternalServerError)
	if strings.Contains(res.body, "connection reset") {
		t.Fatal("internal errors must not be exposed")
	}
}

func TestPublicDetailContract(t *testing.T) {
	do, mock := newHandlerHarness(t)
	row := sampleRow().published()
	translationUpdated := time.Date(2026, 4, 5, 6, 7, 8, 0, time.UTC)
	row.translationUpdatedAt = &translationUpdated
	row.content = "<h2>Nadpis</h2>"
	mock.ExpectQuery(getPublishedSlugSQL).WithArgs("cs", defaultSampleSlug).WillReturnRows(rows(row))

	res := do(http.MethodGet, "/v1/articles/"+defaultSampleSlug, "")
	if res.status != http.StatusOK {
		t.Fatalf("expected 200, got %d %s", res.status, res.body)
	}
	payload := decode[map[string]map[string]any](t, res.body)
	item := payload["data"]
	assertKeys(t, item, publicDetailKeys)
	if item["id"] != "42" || item["content_html"] != "<h2>Nadpis</h2>" ||
		item["updated_at"] != "2026-04-05T06:07:08Z" || item["published_at"] != "2026-02-03T04:05:06Z" {
		t.Fatalf("unexpected detail %v", item)
	}
	if item["cover_image_url"] != nil || item["cover_image_alt"] != nil {
		t.Fatalf("covers must be null, got %v", item)
	}
}

func TestPublicDetailNotFound(t *testing.T) {
	do, mock := newHandlerHarness(t)
	mock.ExpectQuery(getPublishedSlugSQL).WithArgs("cs", "draft-or-deleted").WillReturnRows(rows())

	assertErrorMessage(t, do(http.MethodGet, "/v1/articles/draft-or-deleted", ""), http.StatusNotFound)
}

func TestAdminListDefaultsAndStatusFilter(t *testing.T) {
	cases := map[string]struct {
		query string
		where string
		limit int
	}{
		"default":   {"", `WHERE a\.deleted_at IS NULL ORDER BY`, 25},
		"draft":     {"?status=draft&limit=100&offset=0", `WHERE a\.deleted_at IS NULL AND a\.published_at IS NULL ORDER BY`, 100},
		"published": {"?status=published", `WHERE a\.deleted_at IS NULL AND a\.published_at IS NOT NULL ORDER BY`, 25},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			do, mock := newHandlerHarness(t)
			mock.ExpectQuery(selectArticleSQL+tc.where).WithArgs("cs", tc.limit, 0).WillReturnRows(rows(sampleRow()))

			res := do(http.MethodGet, "/v1/admin/articles"+tc.query, "")
			if res.status != http.StatusOK {
				t.Fatalf("expected 200, got %d %s", res.status, res.body)
			}
			payload := decode[map[string][]map[string]any](t, res.body)
			if len(payload["data"]) != 1 {
				t.Fatalf("unexpected body %s", res.body)
			}
			assertKeys(t, payload["data"][0], adminKeys)
		})
	}
}

func TestAdminListEmptyIsArray(t *testing.T) {
	do, mock := newHandlerHarness(t)
	mock.ExpectQuery(selectArticleSQL).WillReturnRows(rows())

	res := do(http.MethodGet, "/v1/admin/articles", "")
	if strings.TrimSpace(res.body) != `{"data":[]}` {
		t.Fatalf("expected empty array, got %s", res.body)
	}
}

func TestAdminListValidation(t *testing.T) {
	cases := map[string]struct {
		query  string
		fields []string
	}{
		"unknown status": {"status=archived", []string{"status"}},
		"empty status":   {"status=", []string{"status"}},
		"limit too high": {"limit=101", []string{"limit"}},
		"all invalid":    {"status=x&limit=0&offset=-5", []string{"limit", "offset", "status"}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			do, _ := newHandlerHarness(t)
			assertValidationFields(t, do(http.MethodGet, "/v1/admin/articles?"+tc.query, ""), tc.fields...)
		})
	}
}

func TestAdminGetRepresentation(t *testing.T) {
	do, mock := newHandlerHarness(t)
	row := sampleRow().published()
	alt := "stored alt"
	row.coverAlt = &alt
	mock.ExpectQuery(getByIDSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(row))

	res := do(http.MethodGet, "/v1/admin/articles/42", "")
	if res.status != http.StatusOK {
		t.Fatalf("expected 200, got %d %s", res.status, res.body)
	}
	item := decode[map[string]map[string]any](t, res.body)["data"]
	assertKeys(t, item, adminKeys)
	want := map[string]any{
		"id":                    "42",
		"author_id":             float64(staffActorID),
		"status":                "published",
		"language":              "cs",
		"slug":                  defaultSampleSlug,
		"title":                 defaultSampleTitle,
		"perex":                 defaultSamplePerex,
		"content_html":          defaultSampleContent,
		"reading_minutes":       float64(defaultSampleMinutes),
		"is_machine_translated": false,
		"cover_image_url":       nil,
		"cover_image_alt":       nil,
		"published_at":          "2026-02-03T04:05:06Z",
		"created_at":            "2026-01-02T03:04:05Z",
		"updated_at":            "2026-01-02T03:04:05Z",
	}
	for k, v := range want {
		if item[k] != v {
			t.Errorf("%s: expected %#v, got %#v", k, v, item[k])
		}
	}
}

func TestAdminGetDraftHasNullPublishedAt(t *testing.T) {
	do, mock := newHandlerHarness(t)
	mock.ExpectQuery(getByIDSQL).WillReturnRows(rows(sampleRow()))

	item := decode[map[string]map[string]any](t, do(http.MethodGet, "/v1/admin/articles/42", "").body)["data"]
	if item["status"] != "draft" || item["published_at"] != nil {
		t.Fatalf("unexpected draft %v", item)
	}
	if _, ok := item["published_at"]; !ok {
		t.Fatal("published_at must be present as null")
	}
}

func TestAdminInvalidIDs(t *testing.T) {
	for _, id := range []string{"abc", "0", "-1", "1.5", "2147483648", "99999999999999999999"} {
		t.Run(id, func(t *testing.T) {
			do, _ := newHandlerHarness(t)
			for _, req := range []struct{ method, path, body string }{
				{http.MethodGet, "/v1/admin/articles/" + id, ""},
				{http.MethodPut, "/v1/admin/articles/" + id, `{"title":"x"}`},
				{http.MethodDelete, "/v1/admin/articles/" + id, ""},
				{http.MethodPost, "/v1/admin/articles/" + id + "/publish", ""},
				{http.MethodPost, "/v1/admin/articles/" + id + "/unpublish", ""},
			} {
				assertErrorMessage(t, do(req.method, req.path, req.body), http.StatusBadRequest)
			}
		})
	}
}

func TestAdminGetNotFound(t *testing.T) {
	do, mock := newHandlerHarness(t)
	mock.ExpectQuery(getByIDSQL).WithArgs("cs", 9).WillReturnRows(rows())

	assertErrorMessage(t, do(http.MethodGet, "/v1/admin/articles/9", ""), http.StatusNotFound)
}

func TestAdminCreateComputesReadingTimeWhenOmitted(t *testing.T) {
	do, mock := newHandlerHarness(t)
	mock.ExpectBegin()
	mock.ExpectQuery(insertArticleSQL).WithArgs(staffActorID).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(sampleArticleID))
	mock.ExpectQuery(takenSlugsSQL).WillReturnRows(sqlmock.NewRows([]string{"slug"}))
	mock.ExpectExec(insertTranslationSQL).
		WithArgs(sampleArticleID, "cs", defaultSampleTitle, defaultSamplePerex, defaultSampleSlug, "<strong>a b c</strong>", 1, nil).
		WillReturnResult(sqlmock.NewResult(0, 1))
	expectAudit(mock, audit.ArticleCreated, sampleArticleID)
	mock.ExpectQuery(getByIDSQL).WillReturnRows(rows(sampleRow()))
	mock.ExpectCommit()

	res := do(http.MethodPost, "/v1/admin/articles",
		`{"title":"Hello World","perex":"Perex","content_html":"<strong onclick=\"x\">a b c</strong><script>x</script>"}`)
	if res.status != http.StatusCreated {
		t.Fatalf("expected 201, got %d %s", res.status, res.body)
	}
	item := decode[map[string]map[string]any](t, res.body)["data"]
	assertKeys(t, item, adminKeys)
	if item["status"] != "draft" {
		t.Fatalf("new article must be a draft, got %v", item)
	}
}

func TestAdminCreateHonorsExplicitReadingMinutesAndNullMeansOmitted(t *testing.T) {
	cases := map[string]struct {
		body    string
		minutes int
	}{
		"explicit": {`{"title":"Hello World","reading_minutes":12}`, 12},
		"null":     {`{"title":"Hello World","reading_minutes":null}`, 1},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			do, mock := newHandlerHarness(t)
			mock.ExpectBegin()
			mock.ExpectQuery(insertArticleSQL).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(sampleArticleID))
			mock.ExpectQuery(takenSlugsSQL).WillReturnRows(sqlmock.NewRows([]string{"slug"}))
			mock.ExpectExec(insertTranslationSQL).
				WithArgs(sampleArticleID, "cs", defaultSampleTitle, "", defaultSampleSlug, "", tc.minutes, nil).
				WillReturnResult(sqlmock.NewResult(0, 1))
			expectAudit(mock, audit.ArticleCreated, sampleArticleID)
			mock.ExpectQuery(getByIDSQL).WillReturnRows(rows(sampleRow()))
			mock.ExpectCommit()

			if res := do(http.MethodPost, "/v1/admin/articles", tc.body); res.status != http.StatusCreated {
				t.Fatalf("expected 201, got %d %s", res.status, res.body)
			}
		})
	}
}

func TestAdminCreateAcceptsCoverAltButNeverClientStorageKey(t *testing.T) {
	cases := map[string]struct {
		body string
		alt  any
	}{
		"trimmed alt": {`{"title":"Hello World","cover_image_alt":"  Popis  ","cover_image_key":"articles/1/evil"}`, "Popis"},
		"null alt":    {`{"title":"Hello World","cover_image_alt":null,"cover_image_key":"articles/1/evil"}`, nil},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			do, mock := newHandlerHarness(t)
			mock.ExpectBegin()
			// The articles insert takes only the author: no client key is stored.
			mock.ExpectQuery(insertArticleSQL).WithArgs(staffActorID).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(sampleArticleID))
			mock.ExpectQuery(takenSlugsSQL).WillReturnRows(sqlmock.NewRows([]string{"slug"}))
			mock.ExpectExec(insertTranslationSQL).
				WithArgs(sampleArticleID, "cs", defaultSampleTitle, "", defaultSampleSlug, "", 1, tc.alt).
				WillReturnResult(sqlmock.NewResult(0, 1))
			expectAudit(mock, audit.ArticleCreated, sampleArticleID)
			mock.ExpectQuery(getByIDSQL).WillReturnRows(rows(sampleRow()))
			mock.ExpectCommit()

			res := do(http.MethodPost, "/v1/admin/articles", tc.body)
			if res.status != http.StatusCreated {
				t.Fatalf("expected 201, got %d %s", res.status, res.body)
			}
			if strings.Contains(res.body, "cover_image_key") || strings.Contains(res.body, "evil") {
				t.Fatalf("storage key must never be echoed: %s", res.body)
			}
		})
	}
}

func TestAdminUpdateAcceptsCoverAltButNeverClientStorageKey(t *testing.T) {
	do, mock := newHandlerHarness(t)
	mock.ExpectBegin()
	mock.ExpectQuery(getByIDForUpdateSQL).WillReturnRows(rows(sampleRow().published()))
	mock.ExpectExec(updateTranslationSQL).
		WithArgs(sampleTranslationID, defaultSampleTitle, "", defaultSampleSlug, "", 1, "Popis").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(touchArticleSQL).WithArgs(sampleArticleID).WillReturnResult(sqlmock.NewResult(0, 1))
	expectAudit(mock, audit.ArticleUpdated, sampleArticleID)
	mock.ExpectQuery(getByIDSQL).WillReturnRows(rows(sampleRow().published()))
	mock.ExpectCommit()

	res := do(http.MethodPut, "/v1/admin/articles/42", `{"title":"Hello World","cover_image_alt":" Popis ","cover_image_key":"articles/1/evil"}`)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200, got %d %s", res.status, res.body)
	}
	if strings.Contains(res.body, "cover_image_key") || strings.Contains(res.body, "evil") {
		t.Fatalf("storage key must never be echoed: %s", res.body)
	}
}

func TestAdminCreateRejectsInvalidBodies(t *testing.T) {
	do, _ := newHandlerHarness(t)
	for _, body := range []string{``, `{`, `[]`, `{"title":1}`, `{"reading_minutes":"5"}`, `{"title":"a","cover_image_alt":5}`, `{"title":"a"} {"title":"b"}`} {
		assertErrorMessage(t, do(http.MethodPost, "/v1/admin/articles", body), http.StatusBadRequest)
	}
}

func TestAdminCreateValidationErrors(t *testing.T) {
	do, _ := newHandlerHarness(t)
	assertValidationFields(t, do(http.MethodPost, "/v1/admin/articles", `{"title":" ","reading_minutes":0}`), "title", "reading_minutes")
}

func TestAdminCreateRequiresAuthenticatedStaff(t *testing.T) {
	svc, _ := newMockService(t)
	router := newTestRouter(NewHandlers(svc, images.NewURLBuilder(testImagesBaseURL)), nil)
	for _, req := range []struct{ method, path, body string }{
		{http.MethodPost, "/v1/admin/articles", `{"title":"x"}`},
		{http.MethodPut, "/v1/admin/articles/42", `{"title":"x"}`},
		{http.MethodDelete, "/v1/admin/articles/42", ""},
		{http.MethodPost, "/v1/admin/articles/42/publish", ""},
		{http.MethodPost, "/v1/admin/articles/42/unpublish", ""},
	} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(req.method, req.path, strings.NewReader(req.body)))
		assertErrorMessage(t, testResponse{status: rec.Code, body: rec.Body.String()}, http.StatusUnauthorized)
	}
}

func TestAdminCreateSlugConflictAfterRetries(t *testing.T) {
	do, mock := newHandlerHarness(t)
	for i := 0; i < maxSlugAttempts; i++ {
		mock.ExpectBegin()
		mock.ExpectQuery(insertArticleSQL).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(sampleArticleID))
		mock.ExpectQuery(takenSlugsSQL).WillReturnRows(sqlmock.NewRows([]string{"slug"}))
		mock.ExpectExec(insertTranslationSQL).WillReturnError(slugViolation())
		mock.ExpectRollback()
	}

	assertErrorMessage(t, do(http.MethodPost, "/v1/admin/articles", `{"title":"Hello World"}`), http.StatusConflict)
}

func TestAdminUpdate(t *testing.T) {
	do, mock := newHandlerHarness(t)
	mock.ExpectBegin()
	mock.ExpectQuery(getByIDForUpdateSQL).WithArgs("cs", sampleArticleID).WillReturnRows(rows(sampleRow().published()))
	mock.ExpectExec(updateTranslationSQL).
		WithArgs(sampleTranslationID, "New Title", "New perex", defaultSampleSlug, "<em>x</em>", 4, nil).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(touchArticleSQL).WillReturnResult(sqlmock.NewResult(0, 1))
	expectAudit(mock, audit.ArticleUpdated, sampleArticleID)
	mock.ExpectQuery(getByIDSQL).WillReturnRows(rows(sampleRow().published()))
	mock.ExpectCommit()

	res := do(http.MethodPut, "/v1/admin/articles/42",
		`{"title":"New Title","perex":"New perex","content_html":"<em style=\"x\">x</em>","reading_minutes":4}`)
	if res.status != http.StatusOK {
		t.Fatalf("expected 200, got %d %s", res.status, res.body)
	}
	assertKeys(t, decode[map[string]map[string]any](t, res.body)["data"], adminKeys)
}

func TestAdminUpdateNotFoundAndValidation(t *testing.T) {
	do, mock := newHandlerHarness(t)
	mock.ExpectBegin()
	mock.ExpectQuery(getByIDForUpdateSQL).WithArgs("cs", 9).WillReturnRows(rows())
	mock.ExpectRollback()

	assertErrorMessage(t, do(http.MethodPut, "/v1/admin/articles/9", `{"title":"x"}`), http.StatusNotFound)
	assertValidationFields(t, do(http.MethodPut, "/v1/admin/articles/9", `{"title":""}`), "title")
	assertErrorMessage(t, do(http.MethodPut, "/v1/admin/articles/9", `{`), http.StatusBadRequest)
}

func TestAdminPublish(t *testing.T) {
	do, mock := newHandlerHarness(t)
	mock.ExpectBegin()
	mock.ExpectQuery(getByIDForUpdateSQL).WillReturnRows(rows(sampleRow()))
	mock.ExpectExec(publishArticleSQL).WithArgs(sampleArticleID).WillReturnResult(sqlmock.NewResult(0, 1))
	expectAudit(mock, audit.ArticlePublished, sampleArticleID)
	mock.ExpectQuery(getByIDSQL).WillReturnRows(rows(sampleRow().published()))
	mock.ExpectCommit()

	res := do(http.MethodPost, "/v1/admin/articles/42/publish", "")
	if res.status != http.StatusOK {
		t.Fatalf("expected 200, got %d %s", res.status, res.body)
	}
	item := decode[map[string]map[string]any](t, res.body)["data"]
	if item["status"] != "published" || item["published_at"] == nil {
		t.Fatalf("unexpected %v", item)
	}
}

func TestAdminPublishErrors(t *testing.T) {
	do, mock := newHandlerHarness(t)

	mock.ExpectBegin()
	mock.ExpectQuery(getByIDForUpdateSQL).WillReturnRows(rows(sampleRow().published()))
	mock.ExpectRollback()
	assertErrorMessage(t, do(http.MethodPost, "/v1/admin/articles/42/publish", ""), http.StatusConflict)

	incomplete := sampleRow()
	incomplete.perex, incomplete.content = "", ""
	mock.ExpectBegin()
	mock.ExpectQuery(getByIDForUpdateSQL).WillReturnRows(rows(incomplete))
	mock.ExpectRollback()
	assertValidationFields(t, do(http.MethodPost, "/v1/admin/articles/42/publish", ""), "perex", "content_html")

	mock.ExpectBegin()
	mock.ExpectQuery(getByIDForUpdateSQL).WillReturnRows(rows())
	mock.ExpectRollback()
	assertErrorMessage(t, do(http.MethodPost, "/v1/admin/articles/42/publish", ""), http.StatusNotFound)
}

func TestAdminUnpublish(t *testing.T) {
	do, mock := newHandlerHarness(t)
	mock.ExpectBegin()
	mock.ExpectQuery(getByIDForUpdateSQL).WillReturnRows(rows(sampleRow().published()))
	mock.ExpectExec(unpublishArticleSQL).WithArgs(sampleArticleID).WillReturnResult(sqlmock.NewResult(0, 1))
	expectAudit(mock, audit.ArticleUnpublished, sampleArticleID)
	mock.ExpectQuery(getByIDSQL).WillReturnRows(rows(sampleRow()))
	mock.ExpectCommit()

	res := do(http.MethodPost, "/v1/admin/articles/42/unpublish", "")
	if res.status != http.StatusOK {
		t.Fatalf("expected 200, got %d %s", res.status, res.body)
	}
	if item := decode[map[string]map[string]any](t, res.body)["data"]; item["status"] != "draft" || item["published_at"] != nil {
		t.Fatalf("unexpected %v", item)
	}

	mock.ExpectBegin()
	mock.ExpectQuery(getByIDForUpdateSQL).WillReturnRows(rows(sampleRow()))
	mock.ExpectRollback()
	assertErrorMessage(t, do(http.MethodPost, "/v1/admin/articles/42/unpublish", ""), http.StatusConflict)
}

func TestAdminDelete(t *testing.T) {
	do, mock := newHandlerHarness(t)
	mock.ExpectBegin()
	mock.ExpectQuery(getByIDForUpdateSQL).WillReturnRows(rows(sampleRow()))
	mock.ExpectExec(softDeleteArticleSQL).WithArgs(sampleArticleID).WillReturnResult(sqlmock.NewResult(0, 1))
	expectAudit(mock, audit.ArticleDeleted, sampleArticleID)
	mock.ExpectCommit()

	res := do(http.MethodDelete, "/v1/admin/articles/42", "")
	if res.status != http.StatusNoContent || res.body != "" {
		t.Fatalf("expected empty 204, got %d %q", res.status, res.body)
	}

	mock.ExpectBegin()
	mock.ExpectQuery(getByIDForUpdateSQL).WillReturnRows(rows())
	mock.ExpectRollback()
	assertErrorMessage(t, do(http.MethodDelete, "/v1/admin/articles/42", ""), http.StatusNotFound)
}

const (
	cardURL   = testImagesBaseURL + "/" + sampleCoverKey + "/card.jpg"
	detailURL = testImagesBaseURL + "/" + sampleCoverKey + "/detail.jpg"
)

// assertCover checks the cover fields and that the storage key is never
// serialized as its own field or as the bare base-key URL.
func assertCover(t *testing.T, res testResponse, item map[string]any, wantURL, wantAlt any) {
	t.Helper()
	if item["cover_image_url"] != wantURL {
		t.Errorf("cover_image_url: expected %#v, got %#v", wantURL, item["cover_image_url"])
	}
	if item["cover_image_alt"] != wantAlt {
		t.Errorf("cover_image_alt: expected %#v, got %#v", wantAlt, item["cover_image_alt"])
	}
	if s, ok := item["cover_image_url"].(string); ok && !strings.HasPrefix(s, "https://") {
		t.Errorf("cover_image_url must be absolute, got %q", s)
	}
	if strings.Contains(res.body, "cover_image_key") || strings.Contains(res.body, `"`+sampleCoverKey+`"`) ||
		strings.Contains(res.body, `/`+sampleCoverKey+`"`) {
		t.Errorf("storage key must not be serialized: %s", res.body)
	}
}

func TestPublicListUsesAbsoluteCardURL(t *testing.T) {
	do, mock := newHandlerHarness(t)
	mock.ExpectQuery(listPublishedSQL).WillReturnRows(rows(sampleRow().published().withCover(strPtr("Popis")), sampleRow().published()))

	res := do(http.MethodGet, "/v1/articles", "")
	if res.status != http.StatusOK {
		t.Fatalf("expected 200, got %d %s", res.status, res.body)
	}
	items := decode[map[string][]map[string]any](t, res.body)["data"]
	assertKeys(t, items[0], publicListKeys)
	assertCover(t, res, items[0], cardURL, "Popis")
	assertCover(t, res, items[1], nil, nil)
}

func TestPublicDetailUsesAbsoluteDetailURL(t *testing.T) {
	do, mock := newHandlerHarness(t)
	mock.ExpectQuery(getPublishedSlugSQL).WillReturnRows(rows(sampleRow().published().withCover(strPtr("Popis"))))

	res := do(http.MethodGet, "/v1/articles/"+defaultSampleSlug, "")
	if res.status != http.StatusOK {
		t.Fatalf("expected 200, got %d %s", res.status, res.body)
	}
	item := decode[map[string]map[string]any](t, res.body)["data"]
	assertKeys(t, item, publicDetailKeys)
	assertCover(t, res, item, detailURL, "Popis")
}

func TestAdminListUsesCardURLAndSingleArticleUsesDetailURL(t *testing.T) {
	do, mock := newHandlerHarness(t)
	mock.ExpectQuery(selectArticleSQL).WillReturnRows(rows(sampleRow().withCover(nil)))
	res := do(http.MethodGet, "/v1/admin/articles", "")
	if res.status != http.StatusOK {
		t.Fatalf("expected 200, got %d %s", res.status, res.body)
	}
	item := decode[map[string][]map[string]any](t, res.body)["data"][0]
	assertKeys(t, item, adminKeys)
	// A draft may have a cover without alt; the alt is only enforced on publish.
	assertCover(t, res, item, cardURL, nil)

	mock.ExpectQuery(getByIDSQL).WillReturnRows(rows(sampleRow().withCover(strPtr("Popis"))))
	res = do(http.MethodGet, "/v1/admin/articles/42", "")
	if res.status != http.StatusOK {
		t.Fatalf("expected 200, got %d %s", res.status, res.body)
	}
	single := decode[map[string]map[string]any](t, res.body)["data"]
	assertKeys(t, single, adminKeys)
	assertCover(t, res, single, detailURL, "Popis")
}

func TestAdminMutationResponsesUseDetailURL(t *testing.T) {
	withCover := sampleRow().withCover(strPtr("Popis"))
	cases := map[string]struct {
		method, path, body string
		status             int
		expect             func(mock sqlmock.Sqlmock)
	}{
		"create": {http.MethodPost, "/v1/admin/articles", `{"title":"Hello World"}`, http.StatusCreated, func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery(insertArticleSQL).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(sampleArticleID))
			mock.ExpectQuery(takenSlugsSQL).WillReturnRows(sqlmock.NewRows([]string{"slug"}))
			mock.ExpectExec(insertTranslationSQL).WillReturnResult(sqlmock.NewResult(0, 1))
			expectAudit(mock, audit.ArticleCreated, sampleArticleID)
			mock.ExpectQuery(getByIDSQL).WillReturnRows(rows(withCover))
		}},
		"update": {http.MethodPut, "/v1/admin/articles/42", `{"title":"Hello World","cover_image_alt":"Popis"}`, http.StatusOK, func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery(getByIDForUpdateSQL).WillReturnRows(rows(withCover.published()))
			mock.ExpectExec(updateTranslationSQL).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec(touchArticleSQL).WillReturnResult(sqlmock.NewResult(0, 1))
			expectAudit(mock, audit.ArticleUpdated, sampleArticleID)
			mock.ExpectQuery(getByIDSQL).WillReturnRows(rows(withCover.published()))
		}},
		"publish": {http.MethodPost, "/v1/admin/articles/42/publish", "", http.StatusOK, func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery(getByIDForUpdateSQL).WillReturnRows(rows(withCover))
			mock.ExpectExec(publishArticleSQL).WillReturnResult(sqlmock.NewResult(0, 1))
			expectAudit(mock, audit.ArticlePublished, sampleArticleID)
			mock.ExpectQuery(getByIDSQL).WillReturnRows(rows(withCover.published()))
		}},
		"unpublish": {http.MethodPost, "/v1/admin/articles/42/unpublish", "", http.StatusOK, func(mock sqlmock.Sqlmock) {
			mock.ExpectQuery(getByIDForUpdateSQL).WillReturnRows(rows(withCover.published()))
			mock.ExpectExec(unpublishArticleSQL).WillReturnResult(sqlmock.NewResult(0, 1))
			expectAudit(mock, audit.ArticleUnpublished, sampleArticleID)
			mock.ExpectQuery(getByIDSQL).WillReturnRows(rows(withCover))
		}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			do, mock := newHandlerHarness(t)
			mock.ExpectBegin()
			tc.expect(mock)
			mock.ExpectCommit()

			res := do(tc.method, tc.path, tc.body)
			if res.status != tc.status {
				t.Fatalf("expected %d, got %d %s", tc.status, res.status, res.body)
			}
			item := decode[map[string]map[string]any](t, res.body)["data"]
			assertKeys(t, item, adminKeys)
			assertCover(t, res, item, detailURL, "Popis")
		})
	}
}

func TestAdminPublishWithCoverButBlankAltIsFieldValidationError(t *testing.T) {
	do, mock := newHandlerHarness(t)
	mock.ExpectBegin()
	mock.ExpectQuery(getByIDForUpdateSQL).WillReturnRows(rows(sampleRow().withCover(strPtr("   "))))
	mock.ExpectRollback()

	assertValidationFields(t, do(http.MethodPost, "/v1/admin/articles/42/publish", ""), "cover_image_alt")
}

func TestNoCoverKeyGivesNullCoverFieldsEvenWithoutImagesBaseURL(t *testing.T) {
	do, mock := newHandlerHarnessWithImages(t, "")
	alt := "Stored alt"
	row := sampleRow().published()
	row.coverAlt = &alt
	mock.ExpectQuery(listPublishedSQL).WillReturnRows(rows(row))
	mock.ExpectQuery(getPublishedSlugSQL).WillReturnRows(rows(row))
	mock.ExpectQuery(getByIDSQL).WillReturnRows(rows(row))

	for _, path := range []string{"/v1/articles", "/v1/articles/" + defaultSampleSlug, "/v1/admin/articles/42"} {
		res := do(http.MethodGet, path, "")
		if res.status != http.StatusOK {
			t.Fatalf("%s: expected 200, got %d %s", path, res.status, res.body)
		}
		if strings.Contains(res.body, "Stored alt") || strings.Count(res.body, `"cover_image_url":null`) != 1 ||
			strings.Count(res.body, `"cover_image_alt":null`) != 1 {
			t.Fatalf("%s: expected null cover fields, got %s", path, res.body)
		}
	}
}

func TestCoverKeyWithoutValidImagesBaseURLFailsClosed(t *testing.T) {
	for _, base := range []string{"", "http://images.example.com", "/relative"} {
		t.Run(base, func(t *testing.T) {
			do, mock := newHandlerHarnessWithImages(t, base)
			row := sampleRow().published().withCover(strPtr("Popis"))
			mock.ExpectQuery(listPublishedSQL).WillReturnRows(rows(row))
			mock.ExpectQuery(getPublishedSlugSQL).WillReturnRows(rows(row))
			mock.ExpectQuery(selectArticleSQL).WillReturnRows(rows(row))
			mock.ExpectQuery(getByIDSQL).WillReturnRows(rows(row))

			for _, path := range []string{"/v1/articles", "/v1/articles/" + defaultSampleSlug, "/v1/admin/articles", "/v1/admin/articles/42"} {
				res := do(http.MethodGet, path, "")
				assertErrorMessage(t, res, http.StatusInternalServerError)
				if strings.Contains(res.body, sampleCoverKey) {
					t.Fatalf("%s: internal error must not expose the key: %s", path, res.body)
				}
			}
		})
	}
}

func TestAdminMutationAuditFailureIsInternalError(t *testing.T) {
	do, mock := newHandlerHarness(t)
	mock.ExpectBegin()
	mock.ExpectQuery(getByIDForUpdateSQL).WillReturnRows(rows(sampleRow()))
	mock.ExpectExec(softDeleteArticleSQL).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(insertAuditSQL).WillReturnError(errors.New("audit down"))
	mock.ExpectRollback()

	assertErrorMessage(t, do(http.MethodDelete, "/v1/admin/articles/42", ""), http.StatusInternalServerError)
}
