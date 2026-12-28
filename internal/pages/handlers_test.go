package pages

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Juliemelich/persefona-api/internal/auth"
	"github.com/Juliemelich/persefona-api/internal/files"
	"github.com/Juliemelich/persefona-api/internal/files/pdftest"
	"github.com/Juliemelich/persefona-api/internal/staff"
	"github.com/Juliemelich/persefona-api/internal/storage"
)

const (
	testKey   = "documents/7/0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a.pdf"
	testURL   = "https://api.example.com/files/" + testKey
	testActor = 3
)

var testTime = time.Date(2026, 1, 2, 4, 4, 5, 0, time.FixedZone("CET", 3600))

// fakeService returns fixed results and records what the handlers passed in.
type fakeService struct {
	page    *Page
	doc     *Document
	items   []*PlacementItem
	err     error
	actor   int
	pageIn  PageInput
	docIn   DocumentInput
	ids     []int
	refs    []ItemRef
	names   []string
	pdfSize int64
}

func (f *fakeService) act(actor int) error { f.actor = actor; return f.err }

func (f *fakeService) ListPublishedPages(context.Context) ([]*Page, error) {
	return []*Page{f.page}, f.err
}
func (f *fakeService) GetPublishedPage(context.Context, string) (*Page, error) { return f.page, f.err }
func (f *fakeService) ListPages(context.Context) ([]*Page, error)              { return []*Page{f.page}, f.err }
func (f *fakeService) GetPage(context.Context, int) (*Page, error)             { return f.page, f.err }
func (f *fakeService) CreatePage(_ context.Context, actor int, in PageInput) (*Page, error) {
	f.pageIn = in
	return f.page, f.act(actor)
}
func (f *fakeService) UpdatePage(_ context.Context, actor, _ int, in PageInput) (*Page, error) {
	f.pageIn = in
	return f.page, f.act(actor)
}
func (f *fakeService) SetPageDocuments(_ context.Context, actor, _ int, ids []int) (*Page, error) {
	f.ids = ids
	return f.page, f.act(actor)
}
func (f *fakeService) SetPagePlacements(_ context.Context, actor, _ int, names []string) (*Page, error) {
	f.names = names
	return f.page, f.act(actor)
}
func (f *fakeService) SetDocumentPlacements(_ context.Context, actor, _ int, names []string) (*Document, error) {
	f.names = names
	return f.doc, f.act(actor)
}
func (f *fakeService) PublishPage(_ context.Context, actor, _ int) (*Page, error) {
	return f.page, f.act(actor)
}
func (f *fakeService) UnpublishPage(_ context.Context, actor, _ int) (*Page, error) {
	return f.page, f.act(actor)
}
func (f *fakeService) DeletePage(_ context.Context, actor, _ int) error { return f.act(actor) }
func (f *fakeService) ListDocuments(context.Context) ([]*Document, error) {
	return []*Document{f.doc}, f.err
}
func (f *fakeService) GetDocument(context.Context, int) (*Document, error) { return f.doc, f.err }
func (f *fakeService) CreateDocument(_ context.Context, actor int, in DocumentInput) (*Document, error) {
	f.docIn = in
	return f.doc, f.act(actor)
}
func (f *fakeService) UpdateDocument(_ context.Context, actor, _ int, in DocumentInput) (*Document, error) {
	f.docIn = in
	return f.doc, f.act(actor)
}
func (f *fakeService) CheckUpload(context.Context, int) error { return f.err }
func (f *fakeService) SetDocumentFile(_ context.Context, actor, _ int, pdf PDF) (*Document, error) {
	f.pdfSize = pdf.Size()
	return f.doc, f.act(actor)
}
func (f *fakeService) PublishDocument(_ context.Context, actor, _ int) (*Document, error) {
	return f.doc, f.act(actor)
}
func (f *fakeService) UnpublishDocument(_ context.Context, actor, _ int) (*Document, error) {
	return f.doc, f.act(actor)
}
func (f *fakeService) DeleteDocument(_ context.Context, actor, _ int) error { return f.act(actor) }
func (f *fakeService) GetPublishedPlacement(context.Context, string) ([]*PlacementItem, error) {
	return f.items, f.err
}
func (f *fakeService) GetPlacement(context.Context, string) ([]*PlacementItem, error) {
	return f.items, f.err
}
func (f *fakeService) SetPlacement(_ context.Context, actor int, _ string, refs []ItemRef) ([]*PlacementItem, error) {
	f.refs = refs
	return f.items, f.act(actor)
}

type fakeObjects struct{}

func (fakeObjects) Get(context.Context, string) (*storage.Object, error) {
	return &storage.Object{Body: io.NopCloser(strings.NewReader("%PDF")), Size: 4}, nil
}

func samples() *fakeService {
	effective := time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC)
	doc := &Document{ID: 7, Title: "Formulář", Language: "cs", FileKey: ptr(testKey), FileSizeBytes: ptr(int64(1024)), FileSHA256: ptr("abc"),
		Placements: []string{"legal"}, UsedInPages: []PageRef{{ID: 3, Title: "Stížnosti", Status: StatusDraft}}, PublishedAt: &testTime, CreatedAt: testTime, UpdatedAt: testTime}
	page := &Page{ID: 3, Slug: "stiznosti", Title: "Stížnosti", Lead: "Perex", ContentHTML: "<p>x</p>", EffectiveOn: &effective,
		Documents: []*Document{doc}, PublishedAt: &testTime, CreatedAt: testTime, UpdatedAt: testTime}
	return &fakeService{page: page, doc: doc, items: []*PlacementItem{{Page: page}, {Document: doc}}}
}

func router(svc service) http.Handler {
	h := NewHandlers(svc, files.NewURLBuilder("https://api.example.com/files"), "", fakeObjects{})
	r := chi.NewRouter()
	r.Get("/pages", h.ListPublishedPages)
	r.Get("/pages/{slug}", h.GetPublishedPage)
	r.Get("/placements/{placement}", h.GetPublishedPlacement)
	r.Route("/admin", func(r chi.Router) {
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-Anonymous") == "" {
					r = r.WithContext(auth.ContextWithStaff(r.Context(), &staff.Staff{ID: testActor}))
				}
				next.ServeHTTP(w, r)
			})
		})
		r.Get("/pages", h.ListPages)
		r.Post("/pages", h.CreatePage)
		r.Get("/pages/{id}", h.GetPage)
		r.Put("/pages/{id}", h.UpdatePage)
		r.Delete("/pages/{id}", h.DeletePage)
		r.Put("/pages/{id}/documents", h.SetPageDocuments)
		r.Put("/pages/{id}/placements", h.SetPagePlacements)
		r.Post("/pages/{id}/publish", h.PublishPage)
		r.Post("/pages/{id}/unpublish", h.UnpublishPage)
		r.Get("/documents", h.ListDocuments)
		r.Post("/documents", h.CreateDocument)
		r.Get("/documents/{id}", h.GetDocument)
		r.Get("/documents/{id}/file", h.GetDocumentFile)
		r.Put("/documents/{id}/file", h.UploadDocumentFile)
		r.Put("/documents/{id}", h.UpdateDocument)
		r.Delete("/documents/{id}", h.DeleteDocument)
		r.Put("/documents/{id}/placements", h.SetDocumentPlacements)
		r.Post("/documents/{id}/publish", h.PublishDocument)
		r.Post("/documents/{id}/unpublish", h.UnpublishDocument)
		r.Get("/placements/{placement}", h.GetPlacement)
		r.Put("/placements/{placement}", h.SetPlacement)
	})
	return r
}

func do(svc service, method, path, body string, headers ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	router(svc).ServeHTTP(rec, req)
	return rec
}

func TestPublicResponses(t *testing.T) {
	const document = `"title":"Formulář","language":"cs"`
	for path, want := range map[string]string{
		"/pages":                    `{"data":[{"slug":"stiznosti","title":"Stížnosti","updated_at":"2026-01-02T03:04:05Z"}]}`,
		"/pages/stiznosti":          `{"data":{"slug":"stiznosti","title":"Stížnosti","updated_at":"2026-01-02T03:04:05Z","lead":"Perex","content_html":"\u003cp\u003ex\u003c/p\u003e","effective_on":"2027-01-31","documents":[{` + document + `,"file_url":"` + testURL + `","file_size_bytes":1024}]}}`,
		"/placements/help_violence": `{"data":[{"kind":"page","title":"Stížnosti","language":"cs","slug":"stiznosti","file_url":null,"file_size_bytes":null},{"kind":"document",` + document + `,"slug":null,"file_url":"` + testURL + `","file_size_bytes":1024}]}`,
	} {
		res := do(samples(), http.MethodGet, path, "")
		got := strings.NewReplacer("<", `\u003c`, ">", `\u003e`).Replace(strings.TrimSpace(res.Body.String()))
		if res.Code != http.StatusOK || got != want {
			t.Errorf("%s: got %d\n%s\nwant\n%s", path, res.Code, got, want)
		}
	}
	empty := samples()
	empty.items = []*PlacementItem{}
	if res := do(empty, http.MethodGet, "/placements/help_violence", ""); strings.TrimSpace(res.Body.String()) != `{"data":[]}` {
		t.Errorf("an empty placement must be an empty array, got %s", res.Body)
	}
}

func TestAdminResponsesNeverLeakStorage(t *testing.T) {
	for path, want := range map[string]string{
		"/admin/pages":                    `"placements":[],`,
		"/admin/pages/3":                  `"documents":[{"id":"7","title":"Formulář","language":"cs","status":"published"}]`,
		"/admin/documents":                `"used_in":{"pages":[{"id":"3","title":"Stížnosti","status":"draft"}],"placements":["legal"]}`,
		"/admin/documents/7":              `"file_url":"` + testURL + `","file_size_bytes":1024`,
		"/admin/placements/help_violence": `{"data":{"placement":"help_violence","items":[{"kind":"page","id":"3","title":"Stížnosti","status":"published"},{"kind":"document","id":"7","title":"Formulář","status":"published"}]}}`,
	} {
		res := do(samples(), http.MethodGet, path, "")
		if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), want) || strings.Contains(res.Body.String(), "sha") {
			t.Errorf("%s: got %d %s", path, res.Code, res.Body)
		}
	}
	if res := do(samples(), http.MethodGet, "/admin/pages", ""); strings.Contains(res.Body.String(), "content_html") {
		t.Error("the list must not carry the texts")
	}
	res := do(samples(), http.MethodGet, "/admin/documents/7/file", "")
	if res.Code != http.StatusOK || res.Header().Get("Cache-Control") != "no-store" || res.Header().Get("Content-Disposition") != `inline; filename="formular.pdf"` {
		t.Errorf("file: got %d %v", res.Code, res.Header())
	}
}

func TestMutations(t *testing.T) {
	for _, tc := range []struct {
		method, path, body string
		status             int
		check              func(f *fakeService) bool
	}{
		{"POST", "/admin/pages", `{"title":" A ","lead":"b","content_html":"<p>c","effective_on":null}`, 201, func(f *fakeService) bool {
			return f.pageIn == PageInput{Title: "A", Lead: "b", ContentHTML: "<p>c</p>"}
		}},
		{"PUT", "/admin/pages/3", `{"title":"A"}`, 200, func(f *fakeService) bool { return f.pageIn.Title == "A" }},
		{"PUT", "/admin/pages/3/documents", `{"document_ids":["7"]}`, 200, func(f *fakeService) bool { return len(f.ids) == 1 && f.ids[0] == 7 }},
		{"PUT", "/admin/pages/3/placements", `{"placements":["legal","help_anger"]}`, 200, func(f *fakeService) bool { return slices.Equal(f.names, []string{"legal", "help_anger"}) }},
		{"POST", "/admin/pages/3/publish", "", 200, nil},
		{"POST", "/admin/pages/3/unpublish", "", 200, nil},
		{"DELETE", "/admin/pages/3", "", 204, nil},
		{"POST", "/admin/documents", `{"title":"A"}`, 201, func(f *fakeService) bool { return f.docIn == DocumentInput{"A", "cs"} }},
		{"PUT", "/admin/documents/7", `{"title":"A","language":"en"}`, 200, func(f *fakeService) bool { return f.docIn == DocumentInput{"A", "en"} }},
		{"PUT", "/admin/documents/7/placements", `{"placements":[]}`, 200, func(f *fakeService) bool { return f.names != nil && len(f.names) == 0 }},
		{"POST", "/admin/documents/7/publish", "", 200, nil},
		{"POST", "/admin/documents/7/unpublish", "", 200, nil},
		{"DELETE", "/admin/documents/7", "", 204, nil},
		{"PUT", "/admin/placements/help_violence", `{"items":[{"kind":"document","id":"7"}]}`, 200, func(f *fakeService) bool {
			return len(f.refs) == 1 && f.refs[0] == ItemRef{KindDocument, 7}
		}},
	} {
		f := samples()
		res := do(f, tc.method, tc.path, tc.body)
		if res.Code != tc.status || f.actor != testActor || (tc.check != nil && !tc.check(f)) {
			t.Errorf("%s %s: got %d %s, %+v", tc.method, tc.path, res.Code, res.Body, f)
		}
		if res := do(samples(), tc.method, tc.path, tc.body, "X-Anonymous", "1"); res.Code != http.StatusUnauthorized {
			t.Errorf("%s %s: expected 401 without staff, got %d", tc.method, tc.path, res.Code)
		}
		if tc.body != "" {
			for _, body := range []string{`{`, `[]`, tc.body + `{}`} {
				if res := do(samples(), tc.method, tc.path, body); res.Code != http.StatusBadRequest {
					t.Errorf("%s %s: expected 400 for %q, got %d", tc.method, tc.path, body, res.Code)
				}
			}
		}
		if strings.Contains(tc.path, "/3") || strings.Contains(tc.path, "/7") {
			path := strings.NewReplacer("/3", "/x", "/7", "/0").Replace(tc.path)
			if res := do(samples(), tc.method, path, tc.body); res.Code != http.StatusBadRequest {
				t.Errorf("%s %s: expected 400, got %d", tc.method, path, res.Code)
			}
		}
	}
}

func TestErrorResponses(t *testing.T) {
	for err, want := range map[error]struct {
		status  int
		message string
	}{
		ErrPageNotFound:         {404, "Page not found."},
		ErrDocumentNotFound:     {404, "Document not found."},
		ErrPlacementNotFound:    {404, "Placement not found."},
		ErrPageAlreadyPublished: {409, "Page is already published."},
		ErrPageNotPublished:     {409, "Page is not published."},
		ErrPageInUse:            {409, "Page is in use."},
		ErrSystemPage:           {409, "This page cannot be deleted."},
		ErrSlugConflict:         {409, "Could not allocate a unique slug. Try again."},
		ErrDocumentPublished:    {409, "Document is already published."},
		ErrDocumentNotPublished: {409, "Document is not published."},
		ErrDocumentInUse:        {409, "Document is in use."},
		ErrStorageUnavailable:   {503, "File storage is temporarily unavailable."},
		errors.New("secret"):    {500, "Internal server error."},
	} {
		f := samples()
		f.err = err
		res := do(f, http.MethodDelete, "/admin/documents/7", "")
		if res.Code != want.status || strings.TrimSpace(res.Body.String()) != `{"message":"`+want.message+`"}` {
			t.Errorf("%v: got %d %s", err, res.Code, res.Body)
		}
	}
	f := samples()
	f.err = fieldError("lead", msgLeadRequired)
	if res := do(f, http.MethodPost, "/admin/pages/3/publish", ""); res.Code != 400 || !strings.Contains(res.Body.String(), `"errors":[{"field":"lead","message":"Lead is required for publishing."}]`) {
		t.Errorf("got %d %s", res.Code, res.Body)
	}
}

func TestUpload(t *testing.T) {
	upload := func(field string, data []byte) (*fakeService, *httptest.ResponseRecorder) {
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		part, _ := mw.CreateFormFile(field, "smlouva Jana Nováková.pdf")
		_, _ = part.Write(data)
		_ = mw.Close()
		f := samples()
		return f, do(f, http.MethodPut, "/admin/documents/7/file", body.String(), "Content-Type", mw.FormDataContentType())
	}
	valid := pdftest.PDF(pdftest.Options{Lines: []string{"test"}})
	f, res := upload("file", valid)
	if res.Code != http.StatusOK || f.pdfSize != int64(len(valid)) || f.actor != testActor || strings.Contains(res.Body.String(), "Nov") {
		t.Fatalf("got %d %s", res.Code, res.Body)
	}
	for name, tc := range map[string]struct {
		field string
		data  []byte
		want  string
	}{
		"other field": {"document", valid, "PDF file is required"},
		"not a PDF":   {"file", []byte("PK\x03\x04 docx"), files.MsgFileInvalid},
		"encrypted":   {"file", pdftest.PDF(pdftest.Options{Encrypt: true}), files.MsgFileEncrypted},
	} {
		if f, res := upload(tc.field, tc.data); res.Code != http.StatusBadRequest || !strings.Contains(res.Body.String(), tc.want) || f.pdfSize != 0 {
			t.Errorf("%s: got %d %s", name, res.Code, res.Body)
		}
	}
}
