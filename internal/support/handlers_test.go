package support

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Juliemelich/persefona-api/internal/auth"
	"github.com/Juliemelich/persefona-api/internal/images"
	"github.com/Juliemelich/persefona-api/internal/staff"
)

const (
	testImagesBaseURL = "https://api.example.com/images"
	testLogoKey       = "funders/3/0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a"
	testActorID       = 4
)

var testTime = time.Date(2026, 12, 23, 10, 0, 0, 0, time.FixedZone("CET", 3600))

// fakeService records what the handlers pass and returns fixed results.
// SetLogo runs the real logo profile, so upload tests see its errors.
type fakeService struct {
	err      error
	checkErr error
	calls    []string
	years    []*SupportYear
	funder   *Funder
	project  *Project
	year     *SupportYear

	funderIn  FunderInput
	projectIn ProjectInput
	yearIn    YearInput
	ids       []int
}

func (f *fakeService) record(name string, actorID int) error {
	f.calls = append(f.calls, name)
	if actorID != testActorID {
		return errors.New("wrong actor")
	}
	return f.err
}

func (f *fakeService) Now() time.Time { return testTime }
func (f *fakeService) ListPublishedYears(context.Context) ([]*SupportYear, error) {
	return f.years, f.err
}
func (f *fakeService) ListFunders(context.Context) ([]*Funder, error) {
	return []*Funder{f.funder}, f.err
}
func (f *fakeService) GetFunder(context.Context, int) (*Funder, error) { return f.funder, f.err }
func (f *fakeService) CreateFunder(_ context.Context, actorID int, in FunderInput) (*Funder, error) {
	f.funderIn = in
	return f.funder, f.record("create_funder", actorID)
}
func (f *fakeService) UpdateFunder(_ context.Context, actorID, _ int, in FunderInput) (*Funder, error) {
	f.funderIn = in
	return f.funder, f.record("update_funder", actorID)
}
func (f *fakeService) DeleteFunder(_ context.Context, actorID, _ int) error {
	return f.record("delete_funder", actorID)
}
func (f *fakeService) CheckLogoUpload(context.Context, int) error { return f.checkErr }
func (f *fakeService) SetLogo(ctx context.Context, actorID, _ int, src []byte) (*Funder, error) {
	if err := f.record("set_logo", actorID); err != nil {
		return nil, err
	}
	if _, err := images.ProcessLogoContext(ctx, src); err != nil {
		return nil, err
	}
	return f.funder, nil
}
func (f *fakeService) RemoveLogo(_ context.Context, actorID, _ int) (*Funder, error) {
	return f.funder, f.record("remove_logo", actorID)
}
func (f *fakeService) ListProjects(context.Context) ([]*Project, error) {
	return []*Project{f.project}, f.err
}
func (f *fakeService) GetProject(context.Context, int) (*Project, error) { return f.project, f.err }
func (f *fakeService) CreateProject(_ context.Context, actorID int, in ProjectInput) (*Project, error) {
	f.projectIn = in
	return f.project, f.record("create_project", actorID)
}
func (f *fakeService) UpdateProject(_ context.Context, actorID, _ int, in ProjectInput) (*Project, error) {
	f.projectIn = in
	return f.project, f.record("update_project", actorID)
}
func (f *fakeService) DeleteProject(_ context.Context, actorID, _ int) error {
	return f.record("delete_project", actorID)
}
func (f *fakeService) ListYears(context.Context) ([]*SupportYear, error)  { return f.years, f.err }
func (f *fakeService) GetYear(context.Context, int) (*SupportYear, error) { return f.year, f.err }
func (f *fakeService) CreateYear(_ context.Context, actorID int, in YearInput) (*SupportYear, error) {
	f.yearIn = in
	return f.year, f.record("create_year", actorID)
}
func (f *fakeService) UpdateYear(_ context.Context, actorID, _ int, in YearInput) (*SupportYear, error) {
	f.yearIn = in
	return f.year, f.record("update_year", actorID)
}
func (f *fakeService) SetYearProjects(_ context.Context, actorID, _ int, ids []int) (*SupportYear, error) {
	f.ids = ids
	return f.year, f.record("set_projects", actorID)
}
func (f *fakeService) PublishYear(_ context.Context, actorID, _ int) (*SupportYear, error) {
	return f.year, f.record("publish", actorID)
}
func (f *fakeService) UnpublishYear(_ context.Context, actorID, _ int) (*SupportYear, error) {
	return f.year, f.record("unpublish", actorID)
}
func (f *fakeService) DeleteYear(_ context.Context, actorID, _ int) error {
	return f.record("delete_year", actorID)
}

func newFake() *fakeService {
	return &fakeService{
		funder:  &Funder{ID: 3, Name: "Kraj", LogoKey: ptr(testLogoKey), ProjectCount: 2, CreatedAt: testTime, UpdatedAt: testTime},
		project: &Project{ID: 12, Title: "Projekt", Perex: "Popis", StartsOn: date("2026-01-01"), FunderID: ptr(3), FunderName: ptr("Kraj"), Years: []int{2025, 2026}, CreatedAt: testTime, UpdatedAt: testTime},
		year:    &SupportYear{ID: 5, Year: 2026, Projects: []YearProject{}, CreatedAt: testTime, UpdatedAt: testTime},
	}
}

func date(s string) time.Time {
	d, _ := time.Parse(dateLayout, s)
	return d
}

type response struct {
	status int
	body   string
}

func (r response) json(t *testing.T) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal([]byte(r.body), &out); err != nil {
		t.Fatalf("decode %q: %v", r.body, err)
	}
	return out
}

func serve(svc service, actor *staff.Staff, method, path string, body io.Reader, contentType string) response {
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
	r.Get("/v1/support-years", h.ListPublishedYears)
	r.Get("/v1/admin/funders", h.ListFunders)
	r.Post("/v1/admin/funders", h.CreateFunder)
	r.Patch("/v1/admin/funders/{id}", h.UpdateFunder)
	r.Delete("/v1/admin/funders/{id}", h.DeleteFunder)
	r.Put("/v1/admin/funders/{id}/logo", h.UploadLogo)
	r.Delete("/v1/admin/funders/{id}/logo", h.RemoveLogo)
	r.Get("/v1/admin/projects", h.ListProjects)
	r.Post("/v1/admin/projects", h.CreateProject)
	r.Patch("/v1/admin/projects/{id}", h.UpdateProject)
	r.Delete("/v1/admin/projects/{id}", h.DeleteProject)
	r.Get("/v1/admin/support-years", h.ListYears)
	r.Post("/v1/admin/support-years", h.CreateYear)
	r.Patch("/v1/admin/support-years/{id}", h.UpdateYear)
	r.Put("/v1/admin/support-years/{id}/projects", h.SetYearProjects)
	r.Post("/v1/admin/support-years/{id}/publish", h.PublishYear)
	r.Delete("/v1/admin/support-years/{id}", h.DeleteYear)

	if body == nil {
		body = http.NoBody
	}
	req := httptest.NewRequest(method, path, body)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return response{status: rec.Code, body: rec.Body.String()}
}

var actor = &staff.Staff{ID: testActorID}

func call(svc service, method, path, body string) response {
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	return serve(svc, actor, method, path, r, "application/json")
}

func TestPublicYearsShape(t *testing.T) {
	svc := newFake()
	svc.years = []*SupportYear{{
		Year: 2026, Intro: "Úvod",
		Projects: []YearProject{
			{ID: 12, Title: "S logem", Perex: "A", StartsOn: date("2026-01-01"), EndsOn: ptr(date("2026-12-31")),
				FunderName: ptr("Kraj"), FunderLogoKey: ptr(testLogoKey), FunderLogoAlt: ptr("EU – ESF+")},
			{ID: 7, Title: "Bez poskytovatele", Perex: "B", StartsOn: date("2025-03-01")},
		},
	}}
	res := call(svc, http.MethodGet, "/v1/support-years", "")
	if res.status != http.StatusOK {
		t.Fatalf("expected 200, got %d %s", res.status, res.body)
	}
	want := `{"data":[{"year":2026,"intro":"Úvod","projects":[` +
		`{"id":"12","title":"S logem","perex":"A","starts_on":"2026-01-01","ends_on":"2026-12-31","funder_name":"Kraj",` +
		`"funder_logo_url":"https://api.example.com/images/` + testLogoKey + `/logo.png","funder_logo_alt":"EU – ESF+"},` +
		`{"id":"7","title":"Bez poskytovatele","perex":"B","starts_on":"2025-03-01","ends_on":null,"funder_name":null,` +
		`"funder_logo_url":null,"funder_logo_alt":null}]}]}`
	if strings.TrimSpace(res.body) != want {
		t.Errorf("unexpected body\n got %s\nwant %s", res.body, want)
	}
	if strings.Contains(res.body, `"`+testLogoKey+`"`) {
		t.Error("the storage key must never be returned on its own")
	}

	svc.years = []*SupportYear{}
	if res := call(svc, http.MethodGet, "/v1/support-years", ""); strings.TrimSpace(res.body) != `{"data":[]}` {
		t.Errorf("empty list must be [], got %s", res.body)
	}
	svc.err = errors.New("db down: secret detail")
	res = call(svc, http.MethodGet, "/v1/support-years", "")
	if res.status != http.StatusInternalServerError || strings.Contains(res.body, "secret") {
		t.Errorf("expected a generic 500, got %d %s", res.status, res.body)
	}
}

func TestAdminShapesUseStringIDsAndArrays(t *testing.T) {
	svc := newFake()
	svc.project.Years = nil
	res := call(svc, http.MethodGet, "/v1/admin/projects", "")
	body := res.json(t)
	p := body["data"].([]any)[0].(map[string]any)
	if p["id"] != "12" || p["funder_id"] != "3" || p["ends_on"] != nil {
		t.Errorf("unexpected project %v", p)
	}
	if years, ok := p["years"].([]any); !ok || len(years) != 0 {
		t.Errorf("years must be [], got %v", p["years"])
	}

	res = call(svc, http.MethodGet, "/v1/admin/funders", "")
	f := res.json(t)["data"].([]any)[0].(map[string]any)
	if f["id"] != "3" || f["logo_url"] != testImagesBaseURL+"/"+testLogoKey+"/logo.png" || f["logo_alt"] != nil || f["project_count"] != float64(2) {
		t.Errorf("unexpected funder %v", f)
	}
	if _, ok := f["logo_key"]; ok {
		t.Error("logo_key must not be returned")
	}

	svc.years = []*SupportYear{svc.year}
	res = call(svc, http.MethodGet, "/v1/admin/support-years", "")
	y := res.json(t)["data"].([]any)[0].(map[string]any)
	if y["id"] != "5" || y["status"] != "draft" || y["published_at"] != nil {
		t.Errorf("unexpected year %v", y)
	}
	if projects, ok := y["projects"].([]any); !ok || len(projects) != 0 {
		t.Errorf("projects must be [], got %v", y["projects"])
	}
}

func TestMutationsRequireStaffAndValidIDs(t *testing.T) {
	svc := newFake()
	res := serve(svc, nil, http.MethodPost, "/v1/admin/funders", strings.NewReader(`{"name":"A"}`), "application/json")
	if res.status != http.StatusUnauthorized || len(svc.calls) != 0 {
		t.Errorf("expected 401 without staff, got %d %v", res.status, svc.calls)
	}
	for path, msg := range map[string]string{
		"/v1/admin/funders/abc":         invalidFunderID,
		"/v1/admin/projects/0":          invalidProjectID,
		"/v1/admin/support-years/-1":    invalidYearID,
		"/v1/admin/funders/99999999999": invalidFunderID,
	} {
		res := call(svc, http.MethodDelete, path, "")
		if res.status != http.StatusBadRequest || res.json(t)["message"] != msg {
			t.Errorf("%s: expected 400 %q, got %d %s", path, msg, res.status, res.body)
		}
	}
	if len(svc.calls) != 0 {
		t.Errorf("service must not be called, got %v", svc.calls)
	}
	for _, body := range []string{`[]`, `{"name":"A"} {}`, `{"name":1}`, `null`, ``} {
		res := call(svc, http.MethodPost, "/v1/admin/funders", body)
		if res.status != http.StatusBadRequest || res.json(t)["message"] != "Invalid request body." {
			t.Errorf("%q: expected invalid body, got %d %s", body, res.status, res.body)
		}
	}
}

func TestFunderValidationAndConflicts(t *testing.T) {
	svc := newFake()
	res := call(svc, http.MethodPost, "/v1/admin/funders", `{"name":null}`)
	if res.status != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", res.status)
	}
	errs := res.json(t)["errors"].([]any)
	if len(errs) != 1 || errs[0].(map[string]any)["field"] != "name" || errs[0].(map[string]any)["message"] != msgNull {
		t.Errorf("unexpected errors %v", errs)
	}

	res = call(svc, http.MethodPatch, "/v1/admin/funders/3", `{"logo_alt":null}`)
	if res.status != http.StatusOK || !svc.funderIn.LogoAltSet || svc.funderIn.LogoAlt != nil || svc.funderIn.Name != nil {
		t.Errorf("PATCH with null logo_alt: %d %+v", res.status, svc.funderIn)
	}

	svc.err = ErrFunderInUse
	res = call(svc, http.MethodDelete, "/v1/admin/funders/3", "")
	if res.status != http.StatusConflict || res.json(t)["message"] != "Funder is used by projects." {
		t.Errorf("expected 409, got %d %s", res.status, res.body)
	}
	svc.err = fieldError("name", msgNameDuplicate)
	res = call(svc, http.MethodPost, "/v1/admin/funders", `{"name":"Kraj"}`)
	if res.status != http.StatusBadRequest || !strings.Contains(res.body, msgNameDuplicate) {
		t.Errorf("expected duplicate name 400, got %d %s", res.status, res.body)
	}
	svc.err = ErrFunderNotFound
	if res := call(svc, http.MethodDelete, "/v1/admin/funders/3", ""); res.status != http.StatusNotFound {
		t.Errorf("expected 404, got %d", res.status)
	}
}

func TestProjectRequests(t *testing.T) {
	svc := newFake()
	res := call(svc, http.MethodPost, "/v1/admin/projects", `{"title":"T","perex":"P","starts_on":"2026-01-01","ends_on":null,"funder_id":"3"}`)
	if res.status != http.StatusCreated || svc.projectIn.FunderID == nil || *svc.projectIn.FunderID != 3 || !svc.projectIn.EndsOnSet {
		t.Errorf("create: %d %+v", res.status, svc.projectIn)
	}

	res = call(svc, http.MethodPatch, "/v1/admin/projects/12", `{"ends_on":null,"funder_id":null}`)
	if res.status != http.StatusOK || !svc.projectIn.EndsOnSet || svc.projectIn.EndsOn != nil || !svc.projectIn.FunderIDSet || svc.projectIn.FunderID != nil || svc.projectIn.Title != nil {
		t.Errorf("PATCH clearing end and funder: %d %+v", res.status, svc.projectIn)
	}

	svc.calls = nil
	res = call(svc, http.MethodPatch, "/v1/admin/projects/12", `{"title":null,"perex":"","starts_on":"2026-13-01"}`)
	if res.status != http.StatusBadRequest || len(svc.calls) != 0 {
		t.Fatalf("expected 400 before the service, got %d %v", res.status, svc.calls)
	}
	for _, want := range []string{`"field":"title","message":"Must not be null."`, `"field":"perex","message":"Perex is required."`, `"field":"starts_on","message":"Enter a date as YYYY-MM-DD."`} {
		if !strings.Contains(res.body, want) {
			t.Errorf("missing %s in %s", want, res.body)
		}
	}

	svc.err = fieldError("funder_id", msgFunderNotFound)
	if res := call(svc, http.MethodPatch, "/v1/admin/projects/12", `{"funder_id":"99"}`); res.status != http.StatusBadRequest || !strings.Contains(res.body, msgFunderNotFound) {
		t.Errorf("unknown funder: %d %s", res.status, res.body)
	}
	svc.err = nil
	if res := call(svc, http.MethodDelete, "/v1/admin/projects/12", ""); res.status != http.StatusNoContent {
		t.Errorf("delete: expected 204, got %d", res.status)
	}
}

func TestYearRequests(t *testing.T) {
	svc := newFake()
	res := call(svc, http.MethodPost, "/v1/admin/support-years", `{"year":2028}`)
	if res.status != http.StatusBadRequest || !strings.Contains(res.body, msgYearRange) || len(svc.calls) != 0 {
		t.Errorf("year after next year: %d %s", res.status, res.body)
	}
	res = call(svc, http.MethodPost, "/v1/admin/support-years", `{"year":2027,"intro":" Úvod "}`)
	if res.status != http.StatusCreated || *svc.yearIn.Year != 2027 || *svc.yearIn.Intro != "Úvod" {
		t.Errorf("create: %d %+v", res.status, svc.yearIn)
	}

	svc.calls = nil
	for body, field := range map[string]string{
		`{}`:                          "project_ids",
		`{"project_ids":null}`:        "project_ids",
		`{"project_ids":["1","1"]}`:   "project_ids[1]",
		`{"project_ids":["1","abc"]}`: "project_ids[1]",
	} {
		res := call(svc, http.MethodPut, "/v1/admin/support-years/5/projects", body)
		if res.status != http.StatusBadRequest || !strings.Contains(res.body, `"field":"`+field+`"`) {
			t.Errorf("%s: expected 400 on %s, got %d %s", body, field, res.status, res.body)
		}
	}
	if len(svc.calls) != 0 {
		t.Errorf("invalid lists must not reach the service, got %v", svc.calls)
	}
	res = call(svc, http.MethodPut, "/v1/admin/support-years/5/projects", `{"project_ids":["12","7"]}`)
	if res.status != http.StatusOK || len(svc.ids) != 2 || svc.ids[0] != 12 || svc.ids[1] != 7 {
		t.Errorf("set projects: %d %v", res.status, svc.ids)
	}
	res = call(svc, http.MethodPut, "/v1/admin/support-years/5/projects", `{"project_ids":[]}`)
	if res.status != http.StatusOK || svc.ids == nil || len(svc.ids) != 0 {
		t.Errorf("empty list: %d %v", res.status, svc.ids)
	}

	svc.err = fieldError("projects", msgPublishNeedsProject)
	res = call(svc, http.MethodPost, "/v1/admin/support-years/5/publish", "")
	if res.status != http.StatusBadRequest || !strings.Contains(res.body, `"field":"projects","message":"Add at least one project before publishing."`) {
		t.Errorf("publish empty year: %d %s", res.status, res.body)
	}
	svc.err = ErrAlreadyPublished
	if res := call(svc, http.MethodPost, "/v1/admin/support-years/5/publish", ""); res.status != http.StatusConflict {
		t.Errorf("already published: expected 409, got %d", res.status)
	}
}

func logoForm(t *testing.T, field, name string, data []byte) (io.Reader, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, err := mw.CreateFormFile(field, name)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write(data)
	_ = mw.Close()
	return &buf, mw.FormDataContentType()
}

func pngLogo(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 40, 20))
	img.SetNRGBA(1, 1, color.NRGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestLogoUpload(t *testing.T) {
	upload := func(svc *fakeService, field, name string, data []byte) response {
		body, ct := logoForm(t, field, name, data)
		return serve(svc, actor, http.MethodPut, "/v1/admin/funders/3/logo", body, ct)
	}

	svc := newFake()
	if res := upload(svc, "file", "logo.png", pngLogo(t)); res.status != http.StatusOK {
		t.Errorf("png: expected 200, got %d %s", res.status, res.body)
	}

	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"><rect width="10" height="10"/></svg>`)
	res := upload(newFake(), "file", "logo.png", svg)
	if res.status != http.StatusBadRequest || !strings.Contains(res.body, `"field":"file","message":"File must be a PNG, WebP or JPEG image. Convert SVG to PNG."`) {
		t.Errorf("svg: expected 400, got %d %s", res.status, res.body)
	}

	big := append(pngLogo(t), make([]byte, images.MaxLogoUploadBytes)...)
	svc = newFake()
	res = upload(svc, "file", "logo.png", big)
	if res.status != http.StatusBadRequest || !strings.Contains(res.body, "File must not exceed 5 MiB.") || len(svc.calls) != 0 {
		t.Errorf("over 5 MiB: expected 400 before the service, got %d %s %v", res.status, res.body, svc.calls)
	}

	res = upload(newFake(), "logo", "logo.png", pngLogo(t))
	if res.status != http.StatusBadRequest || !strings.Contains(res.body, `required in the \"file\" field`) {
		t.Errorf("wrong field: expected 400, got %d %s", res.status, res.body)
	}

	svc = newFake()
	svc.checkErr = ErrFunderNotFound
	if res := upload(svc, "file", "logo.png", pngLogo(t)); res.status != http.StatusNotFound || len(svc.calls) != 0 {
		t.Errorf("missing funder: expected 404 before reading, got %d %v", res.status, svc.calls)
	}
	svc.checkErr = ErrStorageUnavailable
	if res := upload(svc, "file", "logo.png", pngLogo(t)); res.status != http.StatusServiceUnavailable {
		t.Errorf("no storage: expected 503, got %d", res.status)
	}

	svc = newFake()
	if res := call(svc, http.MethodDelete, "/v1/admin/funders/3/logo", ""); res.status != http.StatusOK || svc.calls[0] != "remove_logo" {
		t.Errorf("remove: %d %v", res.status, svc.calls)
	}
}
