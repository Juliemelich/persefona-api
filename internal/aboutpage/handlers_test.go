package aboutpage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Juliemelich/persefona-api/internal/auth"
	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/images"
	"github.com/Juliemelich/persefona-api/internal/staff"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

const (
	testImagesBaseURL = "https://api.example.com/images"
	testPhotoKey      = "pages/about/0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a"
	testActorID       = 7
)

// fakeService records what the handlers pass and returns a fixed result.
type fakeService struct {
	page        *AboutPage
	err         error
	patch       *Patch
	src         []byte
	alt         *string
	setCalled   bool
	removeCalls int
	lang        translation.Language
	input       *TranslationInput
	calls       []string
}

func (f *fakeService) GetPublic(_ context.Context, lang translation.Language) (*AboutPage, error) {
	f.lang = lang
	return f.page, f.err
}
func (f *fakeService) GetAdmin(context.Context) (*AboutPage, error) { return f.page, f.err }
func (f *fakeService) Update(_ context.Context, actorID int, p Patch) (*AboutPage, error) {
	if actorID != testActorID {
		return nil, errors.New("wrong actor")
	}
	f.patch = &p
	return f.page, f.err
}
func (f *fakeService) SetPhoto(_ context.Context, actorID int, src []byte, alt *string) (*AboutPage, error) {
	if actorID != testActorID {
		return nil, errors.New("wrong actor")
	}
	f.setCalled, f.src, f.alt = true, src, alt
	return f.page, f.err
}
func (f *fakeService) RemovePhoto(_ context.Context, actorID int) (*AboutPage, error) {
	if actorID != testActorID {
		return nil, errors.New("wrong actor")
	}
	f.removeCalls++
	return f.page, f.err
}

func samplePage() *AboutPage {
	ts := time.Date(2026, 12, 23, 10, 0, 0, 0, time.FixedZone("CET", 3600))
	return &AboutPage{
		TextHTML:  "<p>Text</p>",
		StatsYear: ptr(2020),
		Stats:     []Stat{{Value: "2\u00a0859", Label: "konzultací"}},
		PhotoAlt:  "Uložený popis",
		CreatedAt: ts,
		UpdatedAt: ts,
	}
}

type response struct {
	status int
	body   string
	header http.Header
}

// newRouter mounts the handlers like server.NewRouter does. actor nil means
// an unauthenticated request.
func newRouter(svc service, actor *staff.Staff) func(method, path string, body io.Reader, contentType string) response {
	h := NewHandlers(svc, images.NewURLBuilder(testImagesBaseURL))
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if actor != nil {
				req = req.WithContext(auth.ContextWithStaff(req.Context(), actor))
			}
			next.ServeHTTP(w, req)
		})
	})
	r.Get("/v1/about-page", h.GetPublic)
	r.Get("/v1/admin/about-page", h.GetAdmin)
	r.Patch("/v1/admin/about-page", h.Update)
	r.Put("/v1/admin/about-page/image", h.UploadPhoto)
	r.Delete("/v1/admin/about-page/image", h.RemovePhoto)
	r.Put("/v1/admin/about-page/translations/{lang}", h.UpdateTranslation)
	r.Delete("/v1/admin/about-page/translations/{lang}", h.DeleteTranslation)
	r.Post("/v1/admin/about-page/translations/{lang}/publish", h.PublishTranslation)
	r.Post("/v1/admin/about-page/translations/{lang}/unpublish", h.UnpublishTranslation)
	return func(method, path string, body io.Reader, contentType string) response {
		req := httptest.NewRequest(method, path, body)
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return response{status: rec.Code, body: rec.Body.String(), header: rec.Header()}
	}
}

func decodeData(t *testing.T, body string) map[string]any {
	t.Helper()
	var out struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil || out.Data == nil {
		t.Fatalf("invalid body %q: %v", body, err)
	}
	return out.Data
}

func keys(m map[string]any) string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return strings.Join(out, ",")
}

func TestGetPublicWithoutPhotoAndFigures(t *testing.T) {
	page := samplePage()
	page.Stats = []Stat{}
	do := newRouter(&fakeService{page: page}, nil)

	res := do(http.MethodGet, "/v1/about-page", nil, "")
	if res.status != http.StatusOK {
		t.Fatalf("status %d %s", res.status, res.body)
	}
	data := decodeData(t, res.body)
	if got := keys(data); got != "photo_alt,photo_url,photo_url_large,stats,stats_year,text_html,updated_at" {
		t.Fatalf("keys %s", got)
	}
	for _, k := range []string{"photo_alt", "photo_url", "photo_url_large", "stats_year"} {
		if data[k] != nil {
			t.Errorf("%s: expected null, got %v", k, data[k])
		}
	}
	if stats, ok := data["stats"].([]any); !ok || len(stats) != 0 {
		t.Errorf("stats must be [], got %#v", data["stats"])
	}
	if data["updated_at"] != "2026-12-23T09:00:00Z" {
		t.Errorf("updated_at must be RFC 3339 UTC, got %v", data["updated_at"])
	}
}

func TestGetPublicWithPhotoAndFigures(t *testing.T) {
	page := samplePage()
	page.PhotoKey = ptr(testPhotoKey)
	do := newRouter(&fakeService{page: page}, nil)

	res := do(http.MethodGet, "/v1/about-page", nil, "")
	data := decodeData(t, res.body)
	if data["photo_url"] != testImagesBaseURL+"/"+testPhotoKey+"/md.jpg" || data["photo_url_large"] != testImagesBaseURL+"/"+testPhotoKey+"/lg.jpg" {
		t.Fatalf("unexpected photo URLs %v %v", data["photo_url"], data["photo_url_large"])
	}
	if data["photo_alt"] != "Uložený popis" || data["stats_year"] != float64(2020) {
		t.Fatalf("unexpected %v", data)
	}
	if strings.Contains(res.body, "photo_key") || strings.Contains(res.body, `"pages/about`) {
		t.Fatal("the storage key must never be returned")
	}
	stats := data["stats"].([]any)
	if stats[0].(map[string]any)["value"] != "2\u00a0859" {
		t.Fatalf("unexpected stats %v", stats)
	}
}

func TestGetAdminReturnsStoredYearAndAlt(t *testing.T) {
	page := samplePage()
	page.Stats = []Stat{}
	do := newRouter(&fakeService{page: page}, &staff.Staff{ID: testActorID})

	data := decodeData(t, do(http.MethodGet, "/v1/admin/about-page", nil, "").body)
	if got := keys(data); got != "created_at,photo_alt,photo_url,photo_url_large,stats,stats_year,text_html,translations,updated_at" {
		t.Fatalf("keys %s", got)
	}
	if data["stats_year"] != float64(2020) || data["photo_alt"] != "Uložený popis" || data["photo_url"] != nil {
		t.Fatalf("unexpected %v", data)
	}
}

func TestGetErrorsAreGeneric(t *testing.T) {
	do := newRouter(&fakeService{err: errors.New("pq: secret detail")}, nil)
	res := do(http.MethodGet, "/v1/about-page", nil, "")
	if res.status != http.StatusInternalServerError || strings.TrimSpace(res.body) != `{"message":"Internal server error."}` {
		t.Fatalf("got %d %s", res.status, res.body)
	}

	// A photo URL that cannot be built is an internal error, not a missing photo.
	page := samplePage()
	page.PhotoKey = ptr(testPhotoKey)
	h := NewHandlers(&fakeService{page: page}, images.NewURLBuilder(""))
	rec := httptest.NewRecorder()
	h.GetPublic(rec, httptest.NewRequest(http.MethodGet, "/v1/about-page", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 without images base URL, got %d", rec.Code)
	}
}

func TestPatchPassesOnlySentFields(t *testing.T) {
	cases := map[string]struct {
		body  string
		check func(t *testing.T, p *Patch)
	}{
		"text only": {`{"text_html":"<p>x</p>"}`, func(t *testing.T, p *Patch) {
			if p.TextHTML == nil || *p.TextHTML != "<p>x</p>" || p.StatsYearSet || p.Stats != nil || p.PhotoAlt != nil {
				t.Fatalf("unexpected %+v", p)
			}
		}},
		"year null clears": {`{"stats_year":null}`, func(t *testing.T, p *Patch) {
			if !p.StatsYearSet || p.StatsYear != nil || p.TextHTML != nil || p.Stats != nil {
				t.Fatalf("unexpected %+v", p)
			}
		}},
		"stats and year": {`{"stats_year":2021,"stats":[{"value":"1","label":"a"}]}`, func(t *testing.T, p *Patch) {
			if !p.StatsYearSet || *p.StatsYear != 2021 || p.Stats == nil || (*p.Stats)[0] != (Stat{Value: "1", Label: "a"}) {
				t.Fatalf("unexpected %+v", p)
			}
		}},
		"empty stats list": {`{"stats":[]}`, func(t *testing.T, p *Patch) {
			if p.Stats == nil || len(*p.Stats) != 0 {
				t.Fatalf("unexpected %+v", p)
			}
		}},
		"missing fields are not changed": {`{}`, func(t *testing.T, p *Patch) {
			if p.TextHTML != nil || p.StatsYearSet || p.Stats != nil || p.PhotoAlt != nil || len(p.Nulls) != 0 {
				t.Fatalf("unexpected %+v", p)
			}
		}},
		"null is recorded for non-nullable fields": {`{"text_html":null,"stats": null ,"photo_alt":null,"stats_year":null}`, func(t *testing.T, p *Patch) {
			if p.TextHTML != nil || p.Stats != nil || p.PhotoAlt != nil || !p.StatsYearSet || p.StatsYear != nil {
				t.Fatalf("unexpected %+v", p)
			}
			if strings.Join(p.Nulls, ",") != "text_html,stats,photo_alt" {
				t.Fatalf("unexpected nulls %v", p.Nulls)
			}
		}},
		"unknown fields ignored": {`{"photo_alt":"a","photo_key":"x","id":2}`, func(t *testing.T, p *Patch) {
			if p.PhotoAlt == nil || *p.PhotoAlt != "a" || p.TextHTML != nil || p.StatsYearSet {
				t.Fatalf("unexpected %+v", p)
			}
		}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			svc := &fakeService{page: samplePage()}
			res := newRouter(svc, &staff.Staff{ID: testActorID})(http.MethodPatch, "/v1/admin/about-page", strings.NewReader(tc.body), "application/json")
			if res.status != http.StatusOK || svc.patch == nil {
				t.Fatalf("status %d %s", res.status, res.body)
			}
			tc.check(t, svc.patch)
		})
	}
}

func TestPatchRejectsInvalidBodies(t *testing.T) {
	for _, body := range []string{"", "null", "[]", `{"stats_year":"2020"}`, `{"stats":{}}`, `{"text_html":1}`, `{} {}`, `{"a":1}x`, strings.Repeat(" ", maxRequestBodyBytes) + "{}"} {
		svc := &fakeService{page: samplePage()}
		res := newRouter(svc, &staff.Staff{ID: testActorID})(http.MethodPatch, "/v1/admin/about-page", strings.NewReader(body), "application/json")
		if res.status != http.StatusBadRequest || strings.TrimSpace(res.body) != `{"message":"Invalid request body."}` || svc.patch != nil {
			t.Errorf("%.20q: got %d %s", body, res.status, res.body)
		}
	}
}

func TestPatchValidationErrorShape(t *testing.T) {
	svc := &fakeService{err: &ValidationError{Errors: []domain.ValidationError{
		{Field: "text_html", Message: textRequiredMessage},
		{Field: "stats[2].label", Message: duplicateItemMessage},
	}}}
	res := newRouter(svc, &staff.Staff{ID: testActorID})(http.MethodPatch, "/v1/admin/about-page", strings.NewReader(`{"text_html":""}`), "application/json")
	want := `{"message":"Validation failed.","errors":[{"field":"text_html","message":"Text is required."},{"field":"stats[2].label","message":"Duplicate item."}]}`
	if res.status != http.StatusBadRequest || strings.TrimSpace(res.body) != want {
		t.Fatalf("got %d %s", res.status, res.body)
	}
}

func TestAdminMutationsRequireStaff(t *testing.T) {
	svc := &fakeService{page: samplePage()}
	do := newRouter(svc, nil)
	for _, req := range []struct{ method, path string }{
		{http.MethodPatch, "/v1/admin/about-page"},
		{http.MethodPut, "/v1/admin/about-page/image"},
		{http.MethodDelete, "/v1/admin/about-page/image"},
	} {
		if res := do(req.method, req.path, strings.NewReader("{}"), "application/json"); res.status != http.StatusUnauthorized {
			t.Errorf("%s %s: got %d", req.method, req.path, res.status)
		}
	}
	if svc.patch != nil || svc.setCalled || svc.removeCalls != 0 {
		t.Fatal("service must not be called without staff")
	}
}

// uploadBody builds a multipart form with the given parts in order.
func uploadBody(t *testing.T, parts ...[2]string) (io.Reader, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for _, p := range parts {
		var part io.Writer
		var err error
		if p[0] == photoFormField {
			part, err = w.CreateFormFile(p[0], "foto.txt")
		} else {
			part, err = w.CreateFormField(p[0])
		}
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write([]byte(p[1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return &buf, w.FormDataContentType()
}

func TestUploadPassesFileAndAltInAnyOrder(t *testing.T) {
	cases := map[string]struct {
		parts [][2]string
		alt   *string
	}{
		"alt after file":  {[][2]string{{"file", "IMG"}, {"alt", "Poradna"}}, ptr("Poradna")},
		"alt before file": {[][2]string{{"alt", "Poradna"}, {"other", "x"}, {"file", "IMG"}}, ptr("Poradna")},
		"without alt":     {[][2]string{{"file", "IMG"}}, nil},
		"empty alt":       {[][2]string{{"file", "IMG"}, {"alt", ""}}, ptr("")},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			page := samplePage()
			page.PhotoKey = ptr(testPhotoKey)
			svc := &fakeService{page: page}
			body, contentType := uploadBody(t, tc.parts...)
			res := newRouter(svc, &staff.Staff{ID: testActorID})(http.MethodPut, "/v1/admin/about-page/image", body, contentType)
			if res.status != http.StatusOK {
				t.Fatalf("status %d %s", res.status, res.body)
			}
			if string(svc.src) != "IMG" {
				t.Fatalf("file bytes %q", svc.src)
			}
			if (svc.alt == nil) != (tc.alt == nil) || (svc.alt != nil && *svc.alt != *tc.alt) {
				t.Fatalf("alt %v, want %v", svc.alt, tc.alt)
			}
			if data := decodeData(t, res.body); data["photo_url"] == nil {
				t.Fatal("expected the photo URL in the response")
			}
		})
	}
}

func TestUploadWithoutFileIs400OnFile(t *testing.T) {
	svc := &fakeService{page: samplePage()}
	body, contentType := uploadBody(t, [2]string{"alt", "Poradna"})
	res := newRouter(svc, &staff.Staff{ID: testActorID})(http.MethodPut, "/v1/admin/about-page/image", body, contentType)
	want := `{"message":"Validation failed.","errors":[{"field":"file","message":"A JPEG, PNG or WebP image is required in the \"file\" field."}]}`
	if res.status != http.StatusBadRequest || strings.TrimSpace(res.body) != want || svc.setCalled {
		t.Fatalf("got %d %s", res.status, res.body)
	}

	res = newRouter(svc, &staff.Staff{ID: testActorID})(http.MethodPut, "/v1/admin/about-page/image", strings.NewReader("{}"), "application/json")
	if res.status != http.StatusBadRequest || svc.setCalled {
		t.Fatalf("non-multipart body: got %d %s", res.status, res.body)
	}
}

func TestUploadMapsServiceErrors(t *testing.T) {
	cases := map[string]struct {
		err    error
		status int
		body   string
	}{
		"missing alt": {&ValidationError{Errors: []domain.ValidationError{{Field: "photo_alt", Message: photoAltRequiredMessage}}}, http.StatusBadRequest,
			`{"message":"Validation failed.","errors":[{"field":"photo_alt","message":"Alt text is required for the photo."}]}`},
		"unsupported": {images.ErrUnsupportedImage, http.StatusBadRequest,
			`{"message":"Validation failed.","errors":[{"field":"file","message":"File must be a JPEG, PNG or WebP image."}]}`},
		"dimensions": {images.ErrImageDimensions, http.StatusBadRequest,
			`{"message":"Validation failed.","errors":[{"field":"file","message":"Image must be at most 8000×8000 pixels."}]}`},
		"no storage": {ErrStorageUnavailable, http.StatusServiceUnavailable, `{"message":"Image storage is temporarily unavailable."}`},
		"other":      {errors.New("s3: secret"), http.StatusInternalServerError, `{"message":"Internal server error."}`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			body, contentType := uploadBody(t, [2]string{"file", "IMG"})
			res := newRouter(&fakeService{err: tc.err}, &staff.Staff{ID: testActorID})(http.MethodPut, "/v1/admin/about-page/image", body, contentType)
			if res.status != tc.status || strings.TrimSpace(res.body) != tc.body {
				t.Fatalf("got %d %s", res.status, res.body)
			}
		})
	}
}

func TestUploadRejectsOversizedFile(t *testing.T) {
	svc := &fakeService{page: samplePage()}
	body, contentType := uploadBody(t, [2]string{"file", strings.Repeat("x", images.MaxUploadBytes+1)})
	res := newRouter(svc, &staff.Staff{ID: testActorID})(http.MethodPut, "/v1/admin/about-page/image", body, contentType)
	if res.status != http.StatusBadRequest || !strings.Contains(res.body, "File must not exceed 10 MiB.") || svc.setCalled {
		t.Fatalf("got %d %s", res.status, res.body)
	}
}

func TestRemovePhotoReturnsPage(t *testing.T) {
	svc := &fakeService{page: samplePage()}
	res := newRouter(svc, &staff.Staff{ID: testActorID})(http.MethodDelete, "/v1/admin/about-page/image", nil, "")
	data := decodeData(t, res.body)
	if res.status != http.StatusOK || svc.removeCalls != 1 || data["photo_url"] != nil || data["photo_alt"] != "Uložený popis" {
		t.Fatalf("got %d %s", res.status, res.body)
	}
}
