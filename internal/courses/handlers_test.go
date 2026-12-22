package courses

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/go-chi/chi/v5"

	"github.com/Juliemelich/persefona-api/internal/audit"
)

var (
	listKeys   = []string{"field", "hours", "lead", "slug", "title"}
	detailKeys = append(append([]string{}, listKeys...), "detail_lead", "for_whom", "lektor", "meta", "outcome", "program")
	listCols   = []string{"slug", "field", "title", "lead", "hours"}
	detailCols = append(append([]string{}, listCols...), "meta", "detail_lead", "for_whom", "outcome", "program", "lektor")
)

// The exact SQL is part of the contract: the public filter applies before
// LIMIT/OFFSET, order is position ASC, id ASC, the list selects only its
// fields, and the slug is a bound parameter.
const (
	wantListSQL = `
	SELECT slug, field, title, lead, hours
	FROM courses
	WHERE published_at IS NOT NULL AND deleted_at IS NULL
	ORDER BY position ASC, id ASC
	LIMIT $1 OFFSET $2
`
	wantDetailSQL = `
	SELECT slug, field, title, lead, hours, meta, detail_lead, for_whom, outcome, program, lektor
	FROM courses
	WHERE slug = $1 AND published_at IS NOT NULL AND deleted_at IS NULL
`
)

type testResponse struct {
	status int
	body   string
}

// newHarness mounts the handlers like server.NewRouter does, on a service
// backed by sqlmock with exact query matching.
func newHarness(t *testing.T) (func(path string) testResponse, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	t.Cleanup(func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unmet expectations: %v", err)
		}
		_ = db.Close()
	})

	h := NewHandlers(NewService(db, audit.NewService(db)))
	r := chi.NewRouter()
	r.Get("/v1/courses", h.ListPublished)
	r.Get("/v1/courses/{slug}", h.GetPublished)

	return func(path string) testResponse {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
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

func assertGenericInternalError(t *testing.T, res testResponse, leaks ...string) {
	t.Helper()
	if res.status != http.StatusInternalServerError || strings.TrimSpace(res.body) != `{"message":"Internal server error."}` {
		t.Fatalf("expected generic 500, got %d %s", res.status, res.body)
	}
	for _, leak := range leaks {
		if strings.Contains(res.body, leak) {
			t.Errorf("response leaked %q", leak)
		}
	}
}

func TestListPublishedEmptyIsEmptyArray(t *testing.T) {
	do, mock := newHarness(t)
	mock.ExpectQuery(wantListSQL).WithArgs(100, 0).WillReturnRows(sqlmock.NewRows(listCols))

	res := do("/v1/courses")
	if res.status != http.StatusOK || strings.TrimSpace(res.body) != `{"data":[]}` {
		t.Fatalf("expected empty array, got %d %s", res.status, res.body)
	}
}

func TestListPublishedShapeAndOrder(t *testing.T) {
	do, mock := newHarness(t)
	mock.ExpectQuery(wantListSQL).WithArgs(100, 0).WillReturnRows(sqlmock.NewRows(listCols).
		AddRow("b-kurz", "KOMUNIKACE", "B", "Lead B", "8 vyučovacích hodin").
		AddRow("a-kurz", "PRÁVO", "A", "Lead A", "16 hodin"))

	res := do("/v1/courses")
	if res.status != http.StatusOK {
		t.Fatalf("expected 200, got %d %s", res.status, res.body)
	}
	payload := decode[struct {
		Data []map[string]any `json:"data"`
	}](t, res.body)
	if len(payload.Data) != 2 {
		t.Fatalf("expected 2 courses, got %s", res.body)
	}
	for _, item := range payload.Data {
		assertKeys(t, item, listKeys)
	}
	// Database order (position, id) is kept; values are unchanged strings.
	first, second := payload.Data[0], payload.Data[1]
	if first["slug"] != "b-kurz" || second["slug"] != "a-kurz" {
		t.Fatalf("order not preserved: %s", res.body)
	}
	if first["field"] != "KOMUNIKACE" || first["title"] != "B" || first["lead"] != "Lead B" || first["hours"] != "8 vyučovacích hodin" {
		t.Fatalf("unexpected values: %v", first)
	}
}

func TestListPublishedPaging(t *testing.T) {
	cases := map[string]struct {
		query         string
		limit, offset int
	}{
		"defaults":     {"", 100, 0},
		"limit only":   {"?limit=6", 6, 0},
		"offset only":  {"?offset=12", 100, 12},
		"both":         {"?limit=1&offset=2", 1, 2},
		"max limit":    {"?limit=100", 100, 0},
		"max offset":   {"?offset=2147483647", 100, 2147483647},
		"unknown args": {"?page=3", 100, 0},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			do, mock := newHarness(t)
			mock.ExpectQuery(wantListSQL).WithArgs(tc.limit, tc.offset).WillReturnRows(sqlmock.NewRows(listCols))
			if res := do("/v1/courses" + tc.query); res.status != http.StatusOK {
				t.Fatalf("expected 200, got %d %s", res.status, res.body)
			}
		})
	}
}

func TestListPublishedRejectsInvalidPaging(t *testing.T) {
	cases := map[string]struct {
		query  string
		fields []string
	}{
		"zero limit":      {"?limit=0", []string{"limit"}},
		"limit over max":  {"?limit=101", []string{"limit"}},
		"text limit":      {"?limit=abc", []string{"limit"}},
		"empty limit":     {"?limit=", []string{"limit"}},
		"negative offset": {"?offset=-1", []string{"offset"}},
		"huge offset":     {"?offset=2147483648", []string{"offset"}},
		"empty offset":    {"?offset=", []string{"offset"}},
		"both invalid":    {"?limit=0&offset=x", []string{"limit", "offset"}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			do, _ := newHarness(t) // no query may run
			res := do("/v1/courses" + tc.query)
			if res.status != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d %s", res.status, res.body)
			}
			payload := decode[struct {
				Message string `json:"message"`
				Errors  []struct {
					Field string `json:"field"`
				} `json:"errors"`
			}](t, res.body)
			got := make([]string, 0, len(payload.Errors))
			for _, e := range payload.Errors {
				got = append(got, e.Field)
			}
			if payload.Message != "Validation failed." || strings.Join(got, ",") != strings.Join(tc.fields, ",") {
				t.Fatalf("unexpected validation response %s", res.body)
			}
		})
	}
}

func TestListPublishedDatabaseErrorIsGeneric(t *testing.T) {
	do, mock := newHarness(t)
	mock.ExpectQuery(wantListSQL).WithArgs(100, 0).WillReturnError(errors.New(`pq: relation "courses" does not exist`))
	assertGenericInternalError(t, do("/v1/courses"), "pq:", "courses", "relation")
}

func TestGetPublishedShape(t *testing.T) {
	do, mock := newHarness(t)
	program := `[{"no":"01","title":"Úvod","text":"První blok."},{"no":"02","title":"Praxe","text":"Druhý blok."}]`
	mock.ExpectQuery(wantDetailSQL).WithArgs("pravo-v-praxi").WillReturnRows(sqlmock.NewRows(detailCols).AddRow(
		"pravo-v-praxi", "PRÁVO", "Právo v praxi", "Lead", "8 vyučovacích hodin",
		`{"8 vyučovacích hodin","Akreditace MPSV","max. 16 účastníků"}`, "Anotace kurzu.",
		`{"Sociální pracovníci","Pečující"}`, `{"Orientace v právu"}`, program, "Kurz vede zkušená lektorka.",
	))

	res := do("/v1/courses/pravo-v-praxi")
	if res.status != http.StatusOK {
		t.Fatalf("expected 200, got %d %s", res.status, res.body)
	}
	raw := decode[struct {
		Data map[string]any `json:"data"`
	}](t, res.body)
	assertKeys(t, raw.Data, detailKeys)
	if program := raw.Data["program"].([]any); len(program) > 0 {
		assertKeys(t, program[0].(map[string]any), []string{"no", "text", "title"})
	}

	got := decode[struct {
		Data struct {
			Slug, Field, Title, Lead, Hours string
			Meta                            []string `json:"meta"`
			DetailLead                      string   `json:"detail_lead"`
			ForWhom                         []string `json:"for_whom"`
			Outcome                         []string `json:"outcome"`
			Program                         []ProgramBlock
			Lektor                          string
		} `json:"data"`
	}](t, res.body).Data
	if got.Slug != "pravo-v-praxi" || got.Field != "PRÁVO" || got.Title != "Právo v praxi" || got.Lead != "Lead" ||
		got.Hours != "8 vyučovacích hodin" || got.DetailLead != "Anotace kurzu." || got.Lektor != "Kurz vede zkušená lektorka." {
		t.Fatalf("unexpected scalar values: %+v", got)
	}
	if strings.Join(got.Meta, "|") != "8 vyučovacích hodin|Akreditace MPSV|max. 16 účastníků" ||
		strings.Join(got.ForWhom, "|") != "Sociální pracovníci|Pečující" || strings.Join(got.Outcome, "|") != "Orientace v právu" {
		t.Fatalf("unexpected arrays: %+v", got)
	}
	if len(got.Program) != 2 || got.Program[0] != (ProgramBlock{No: "01", Title: "Úvod", Text: "První blok."}) ||
		got.Program[1] != (ProgramBlock{No: "02", Title: "Praxe", Text: "Druhý blok."}) {
		t.Fatalf("unexpected program: %+v", got.Program)
	}
	if !strings.Contains(res.body, `"no":"01"`) {
		t.Fatalf("program number must stay the string \"01\": %s", res.body)
	}
}

func TestGetPublishedEmptyArraysAreNotNull(t *testing.T) {
	do, mock := newHarness(t)
	mock.ExpectQuery(wantDetailSQL).WithArgs("prazdny").WillReturnRows(sqlmock.NewRows(detailCols).
		AddRow("prazdny", "F", "T", "L", "H", "{}", "D", "{}", "{}", "[]", "K"))

	res := do("/v1/courses/prazdny")
	want := `{"data":{"slug":"prazdny","field":"F","title":"T","lead":"L","hours":"H",` +
		`"meta":[],"detail_lead":"D","for_whom":[],"outcome":[],"program":[],"lektor":"K"}}`
	if res.status != http.StatusOK || strings.TrimSpace(res.body) != want {
		t.Fatalf("expected empty arrays, got %d %s", res.status, res.body)
	}
}

func TestGetPublishedPassesSlugAsParameter(t *testing.T) {
	do, mock := newHarness(t)
	// The raw slug reaches the query only as $1, never in the SQL text.
	mock.ExpectQuery(wantDetailSQL).WithArgs("x';DROP-TABLE-courses;--").WillReturnRows(sqlmock.NewRows(detailCols))

	if res := do("/v1/courses/x';DROP-TABLE-courses;--"); res.status != http.StatusNotFound {
		t.Fatalf("expected 404, got %d %s", res.status, res.body)
	}
}

func TestGetPublishedNotFoundIsUniform(t *testing.T) {
	// Missing, draft and deleted courses all produce no row for the public
	// query, so they share one response.
	for _, slug := range []string{"neexistuje", "koncept", "smazany"} {
		t.Run(slug, func(t *testing.T) {
			do, mock := newHarness(t)
			mock.ExpectQuery(wantDetailSQL).WithArgs(slug).WillReturnRows(sqlmock.NewRows(detailCols))

			res := do("/v1/courses/" + slug)
			if res.status != http.StatusNotFound || strings.TrimSpace(res.body) != `{"message":"Course not found."}` {
				t.Fatalf("expected uniform 404, got %d %s", res.status, res.body)
			}
		})
	}
}

func TestGetPublishedDatabaseErrorIsGeneric(t *testing.T) {
	do, mock := newHarness(t)
	mock.ExpectQuery(wantDetailSQL).WithArgs("kurz").WillReturnError(errors.New(`pq: column "lektor" does not exist`))
	assertGenericInternalError(t, do("/v1/courses/kurz"), "pq:", "lektor", "column")
}

func TestGetPublishedMalformedProgramIsGeneric(t *testing.T) {
	do, mock := newHarness(t)
	mock.ExpectQuery(wantDetailSQL).WithArgs("kurz").WillReturnRows(sqlmock.NewRows(detailCols).
		AddRow("kurz", "F", "T", "L", "H", "{}", "D", "{}", "{}", `[{"no":1,"title":"tajny obsah"}]`, "K"))
	assertGenericInternalError(t, do("/v1/courses/kurz"), "tajny obsah", "program", "json")
}
