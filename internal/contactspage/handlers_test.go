package contactspage

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Juliemelich/persefona-api/internal/auth"
	"github.com/Juliemelich/persefona-api/internal/staff"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

// fakeService records what the handlers pass and returns a fixed result.
type fakeService struct {
	page  *ContactsPage
	err   error
	patch *Patch
	input *TranslationInput
	calls []string
}

func (f *fakeService) call(name string, actorID int) (*ContactsPage, error) {
	if actorID != testActorID {
		return nil, errors.New("wrong actor")
	}
	f.calls = append(f.calls, name)
	return f.page, f.err
}
func (f *fakeService) GetPublic(_ context.Context, lang translation.Language) (*ContactsPage, error) {
	return f.call("get "+string(lang), testActorID)
}
func (f *fakeService) GetAdmin(context.Context) (*ContactsPage, error) { return f.page, f.err }
func (f *fakeService) Update(_ context.Context, actorID int, p Patch) (*ContactsPage, error) {
	f.patch = &p
	return f.call("patch", actorID)
}
func (f *fakeService) UpdateTranslation(_ context.Context, actorID int, lang translation.Language, in TranslationInput) (*ContactsPage, error) {
	f.input = &in
	return f.call("update "+string(lang), actorID)
}
func (f *fakeService) PublishTranslation(_ context.Context, actorID int, lang translation.Language) (*ContactsPage, error) {
	return f.call("publish "+string(lang), actorID)
}
func (f *fakeService) UnpublishTranslation(_ context.Context, actorID int, lang translation.Language) (*ContactsPage, error) {
	return f.call("unpublish "+string(lang), actorID)
}
func (f *fakeService) DeleteTranslation(_ context.Context, actorID int, lang translation.Language) (*ContactsPage, error) {
	return f.call("delete "+string(lang), actorID)
}

// request sends one request to the handlers mounted like in server.NewRouter
// and returns the status and the trimmed body.
func request(svc service, actor *staff.Staff, method, path, body string) (int, string) {
	h := NewHandlers(svc)
	r := chi.NewRouter()
	r.Get("/v1/contacts-page", h.GetPublic)
	r.Get("/v1/admin/contacts-page", h.GetAdmin)
	r.Patch("/v1/admin/contacts-page", h.Update)
	r.Put("/v1/admin/contacts-page/translations/{lang}", h.UpdateTranslation)
	r.Delete("/v1/admin/contacts-page/translations/{lang}", h.DeleteTranslation)
	r.Post("/v1/admin/contacts-page/translations/{lang}/publish", h.PublishTranslation)
	r.Post("/v1/admin/contacts-page/translations/{lang}/unpublish", h.UnpublishTranslation)
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if actor != nil {
		req = req.WithContext(auth.ContextWithStaff(req.Context(), actor))
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec.Code, strings.TrimSpace(rec.Body.String())
}

const (
	publicPath = "/v1/contacts-page"
	adminPath  = "/v1/admin/contacts-page"
	enPath     = adminPath + "/translations/en"
)

var actor = &staff.Staff{ID: testActorID}

func TestPublicShape(t *testing.T) {
	ts := time.Date(2026, 12, 23, 10, 0, 0, 0, time.FixedZone("CET", 3600))
	page := &ContactsPage{NoteLanguage: translation.Czech, UpdatedAt: ts}
	want := `{"data":{"office_hours":[],"office_note":"","office_note_language":null,"directions_html":"","outreach_html":"","updated_at":"2026-12-23T09:00:00Z"}}`
	if status, body := request(&fakeService{page: page}, nil, http.MethodGet, publicPath, ""); status != http.StatusOK || body != want {
		t.Errorf("empty page: got %d %s", status, body)
	}

	page.OfficeHours = []OfficeHours{{1, "09:00", "17:00"}}
	page.OfficeNote, page.NoteLanguage = "Closed", translation.English
	want = `{"data":{"office_hours":[{"day":1,"opens_at":"09:00","closes_at":"17:00"}],"office_note":"Closed","office_note_language":"en","directions_html":"","outreach_html":"","updated_at":"2026-12-23T09:00:00Z"}}`
	if status, body := request(&fakeService{page: page}, nil, http.MethodGet, publicPath+"?lang=en", ""); status != http.StatusOK || body != want {
		t.Errorf("got %d %s", status, body)
	}
}

func TestPublicLanguage(t *testing.T) {
	for query, want := range map[string]string{"": "get cs", "?lang=cs": "get cs", "?lang=en": "get en"} {
		svc := &fakeService{page: basePage()}
		if status, _ := request(svc, nil, http.MethodGet, publicPath+query, ""); status != http.StatusOK || !slices.Equal(svc.calls, []string{want}) {
			t.Errorf("%q: got %d %v", query, status, svc.calls)
		}
	}
	svc := &fakeService{page: basePage()}
	if status, body := request(svc, nil, http.MethodGet, publicPath+"?lang=de", ""); status != http.StatusBadRequest || body != `{"message":"Unsupported language."}` || svc.calls != nil {
		t.Errorf("got %d %s", status, body)
	}
}

func TestAdminShape(t *testing.T) {
	page := &ContactsPage{}
	want := `{"data":{"office_hours":[],"office_note":"","directions_html":"","outreach_html":"","created_at":"0001-01-01T00:00:00Z","updated_at":"0001-01-01T00:00:00Z","translations":{"en":{"status":"missing","is_outdated":false,"office_note":"","directions_html":"","outreach_html":"","published_at":null,"created_at":null,"updated_at":null}}}}`
	if status, body := request(&fakeService{page: page}, actor, http.MethodGet, adminPath, ""); status != http.StatusOK || body != want {
		t.Errorf("got %d %s", status, body)
	}

	page = basePage()
	page.Translations = map[translation.Language]*Translation{translation.English: translated(true)}
	if _, body := request(&fakeService{page: page}, actor, http.MethodGet, adminPath, ""); !strings.Contains(body, `"en":{"status":"published","is_outdated":false,"office_note":"Closed 24 December"`) || !strings.Contains(body, `"published_at":"2026-02-01T00:00:00Z"`) {
		t.Errorf("got %s", body)
	}
	page.OfficeNote = "Změna"
	page.Translations[translation.English].PublishedAt = nil
	if _, body := request(&fakeService{page: page}, actor, http.MethodGet, adminPath, ""); !strings.Contains(body, `"en":{"status":"draft","is_outdated":true`) {
		t.Errorf("got %s", body)
	}
}

func TestPatchPassesOnlySentFields(t *testing.T) {
	for body, want := range map[string]Patch{
		`{}`:                         {},
		`{"office_hours":[],"id":2}`: {OfficeHours: &[]OfficeHours{}},
		`{"office_hours":[{"day":1,"opens_at":"09:00","closes_at":"12:00"}],"office_note":""}`: {
			OfficeHours: &[]OfficeHours{{1, "09:00", "12:00"}}, OfficeNote: ptr(""),
		},
		`{"directions_html":"a","outreach_html":"b"}`:                                          {DirectionsHTML: ptr("a"), OutreachHTML: ptr("b")},
		`{"office_hours":null,"office_note":null,"directions_html":null,"outreach_html":null}`: {Nulls: []string{"office_hours", "office_note", "directions_html", "outreach_html"}},
	} {
		svc := &fakeService{page: basePage()}
		if status, res := request(svc, actor, http.MethodPatch, adminPath, body); status != http.StatusOK || !reflect.DeepEqual(*svc.patch, want) {
			t.Errorf("%s: got %d %s, patch %+v", body, status, res, svc.patch)
		}
	}
}

func TestInvalidBodies(t *testing.T) {
	invalid := []string{"", "null", "[]", `{"office_note":1}`, `{} {}`, strings.Repeat(" ", maxRequestBodyBytes) + "{}"}
	for method, bodies := range map[string][]string{
		http.MethodPatch: append([]string{`{"office_hours":{}}`, `{"office_hours":[{"day":"1"}]}`, `{"office_hours":[{"day":1.5}]}`}, invalid...),
		http.MethodPut:   invalid,
	} {
		path := adminPath
		if method == http.MethodPut {
			path = enPath
		}
		for _, body := range bodies {
			svc := &fakeService{page: basePage()}
			if status, res := request(svc, actor, method, path, body); status != http.StatusBadRequest || res != `{"message":"Invalid request body."}` || svc.calls != nil {
				t.Errorf("%s %.30q: got %d %s", method, body, status, res)
			}
		}
	}
}

func TestTranslationHandlers(t *testing.T) {
	svc := &fakeService{page: basePage()}
	for _, req := range []struct{ method, path, body string }{
		{http.MethodPut, enPath, `{"office_note":"a","directions_html":"b","outreach_html":null}`},
		{http.MethodPost, enPath + "/publish", ""},
		{http.MethodPost, enPath + "/unpublish", ""},
		{http.MethodDelete, enPath, ""},
	} {
		if status, body := request(svc, actor, req.method, req.path, req.body); status != http.StatusOK {
			t.Errorf("%s %s: got %d %s", req.method, req.path, status, body)
		}
		if status, _ := request(svc, nil, req.method, req.path, req.body); status != http.StatusUnauthorized {
			t.Errorf("%s %s without staff: got %d", req.method, req.path, status)
		}
	}
	if want := []string{"update en", "publish en", "unpublish en", "delete en"}; !slices.Equal(svc.calls, want) {
		t.Errorf("got calls %v", svc.calls)
	}
	if want := (TranslationInput{OfficeNote: ptr("a"), DirectionsHTML: ptr("b")}); !reflect.DeepEqual(*svc.input, want) {
		t.Errorf("unexpected input %+v", svc.input)
	}
	for _, lang := range []string{"cs", "de"} {
		if status, body := request(svc, actor, http.MethodDelete, adminPath+"/translations/"+lang, ""); status != http.StatusBadRequest || body != `{"message":"Unsupported language."}` {
			t.Errorf("%s: got %d %s", lang, status, body)
		}
	}
	if status, _ := request(svc, nil, http.MethodPatch, adminPath, "{}"); status != http.StatusUnauthorized {
		t.Errorf("patch without staff: got %d", status)
	}
}

func TestErrorResponses(t *testing.T) {
	_, validation := apply(basePage(), Patch{OfficeHours: &[]OfficeHours{{1, "09:00", "08:00"}}})
	for _, tc := range []struct {
		err    error
		status int
		body   string
	}{
		{validation, http.StatusBadRequest, `{"message":"Validation failed.","errors":[{"field":"office_hours[0].closes_at","message":"Closing time must be after opening time."}]}`},
		{errNoText, http.StatusBadRequest, `{"message":"Translation has no text."}`},
		{translation.ErrNotFound, http.StatusNotFound, `{"message":"Translation not found."}`},
		{translation.ErrAlreadyPublished, http.StatusConflict, `{"message":"Translation is already published."}`},
		{translation.ErrNotPublished, http.StatusConflict, `{"message":"Translation is not published."}`},
		{errors.New("pq: secret detail"), http.StatusInternalServerError, `{"message":"Internal server error."}`},
	} {
		svc := &fakeService{err: tc.err}
		if status, body := request(svc, actor, http.MethodPost, enPath+"/publish", ""); status != tc.status || body != tc.body {
			t.Errorf("%v: got %d %s", tc.err, status, body)
		}
	}
	svc := &fakeService{err: errors.New("pq: secret detail")}
	for _, path := range []string{publicPath, adminPath} {
		if status, body := request(svc, actor, http.MethodGet, path, ""); status != http.StatusInternalServerError || strings.Contains(body, "secret") {
			t.Errorf("%s: got %d %s", path, status, body)
		}
	}
}
