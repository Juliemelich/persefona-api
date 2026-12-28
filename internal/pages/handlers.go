package pages

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/render"

	"github.com/Juliemelich/persefona-api/internal/auth"
	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/files"
)

// maxRequestBodyBytes follows the admin articles and courses API.
const maxRequestBodyBytes = 1 << 20

// service is what the handlers need; *Service implements it and tests use a
// fake.
type service interface {
	ListPublishedPages(ctx context.Context) ([]*Page, error)
	GetPublishedPage(ctx context.Context, slug string) (*Page, error)
	ListPages(ctx context.Context) ([]*Page, error)
	GetPage(ctx context.Context, id int) (*Page, error)
	CreatePage(ctx context.Context, actorID int, in PageInput) (*Page, error)
	UpdatePage(ctx context.Context, actorID, id int, in PageInput) (*Page, error)
	SetPageDocuments(ctx context.Context, actorID, id int, ids []int) (*Page, error)
	SetPagePlacements(ctx context.Context, actorID, id int, names []string) (*Page, error)
	PublishPage(ctx context.Context, actorID, id int) (*Page, error)
	UnpublishPage(ctx context.Context, actorID, id int) (*Page, error)
	DeletePage(ctx context.Context, actorID, id int) error

	ListDocuments(ctx context.Context) ([]*Document, error)
	GetDocument(ctx context.Context, id int) (*Document, error)
	CreateDocument(ctx context.Context, actorID int, in DocumentInput) (*Document, error)
	UpdateDocument(ctx context.Context, actorID, id int, in DocumentInput) (*Document, error)
	CheckUpload(ctx context.Context, id int) error
	SetDocumentFile(ctx context.Context, actorID, id int, pdf PDF) (*Document, error)
	SetDocumentPlacements(ctx context.Context, actorID, id int, names []string) (*Document, error)
	PublishDocument(ctx context.Context, actorID, id int) (*Document, error)
	UnpublishDocument(ctx context.Context, actorID, id int) (*Document, error)
	DeleteDocument(ctx context.Context, actorID, id int) error

	GetPublishedPlacement(ctx context.Context, placement string) ([]*PlacementItem, error)
	GetPlacement(ctx context.Context, placement string) ([]*PlacementItem, error)
	SetPlacement(ctx context.Context, actorID int, placement string, refs []ItemRef) ([]*PlacementItem, error)
}

var _ service = (*Service)(nil)

type Handlers struct {
	service  service
	fileURLs *files.URLBuilder
	// store reads stored PDFs for the staff preview; nil without object
	// storage.
	store files.ObjectReader
	// tempDir holds the temporary files of PDF uploads; empty means
	// os.TempDir().
	tempDir string
}

func NewHandlers(svc service, fileURLs *files.URLBuilder, tempDir string, store files.ObjectReader) *Handlers {
	return &Handlers{service: svc, fileURLs: fileURLs, tempDir: tempDir, store: store}
}

// ListPublishedPages returns the published pages.
//
//	@Summary		List published pages
//	@Description	Returns every published page by title, without paging and without texts. It is meant for the sitemap; what the website links to is in the placements.
//	@Tags			pages
//	@Produce		json
//	@Success		200	{object}	domain.Response[[]domain.PageMinimal]	"Pages retrieved"
//	@Failure		500	{object}	domain.ErrorResponse	"Internal server error"
//	@Router			/v1/pages [get]
func (h *Handlers) ListPublishedPages(w http.ResponseWriter, r *http.Request) {
	list, err := h.service.ListPublishedPages(r.Context())
	if err != nil {
		renderInternalError(w, r, err, "failed to list published pages")
		return
	}
	items := make([]domain.PageMinimal, 0, len(list))
	for _, page := range list {
		items = append(items, toPageMinimal(page))
	}
	renderData(w, r, http.StatusOK, items)
}

// GetPublishedPage returns a published page.
//
//	@Summary		Get published page
//	@Description	Returns a published page with its published attachments in order. Drafts and deleted pages are not found.
//	@Tags			pages
//	@Produce		json
//	@Param			slug	path	string	true	"Page slug"
//	@Success		200	{object}	domain.Response[domain.Page]	"Page retrieved"
//	@Failure		404	{object}	domain.ErrorResponse	"Page not found"
//	@Failure		500	{object}	domain.ErrorResponse	"Internal server error"
//	@Router			/v1/pages/{slug} [get]
func (h *Handlers) GetPublishedPage(w http.ResponseWriter, r *http.Request) {
	page, err := h.service.GetPublishedPage(r.Context(), chi.URLParam(r, "slug"))
	if err != nil {
		renderServiceError(w, r, err, "failed to get published page")
		return
	}
	out := domain.Page{
		PageMinimal: toPageMinimal(page),
		Lead:        page.Lead,
		ContentHTML: page.ContentHTML,
		EffectiveOn: formatOptionalDate(page.EffectiveOn),
		Documents:   make([]domain.Document, 0, len(page.Documents)),
	}
	for _, doc := range page.Documents {
		url, size, err := h.publicFile(doc)
		if err != nil {
			renderInternalError(w, r, err, "invalid published document")
			return
		}
		out.Documents = append(out.Documents, domain.Document{Title: doc.Title, Language: string(doc.Language), FileURL: url, FileSizeBytes: size})
	}
	renderData(w, r, http.StatusOK, out)
}

// GetPublishedPlacement returns what a place of the website links to.
//
//	@Summary		Get placement
//	@Description	Returns the published pages and documents of a place of the website in order: legal is the list at /informace, help_violence and help_anger are the two tabs of Jak pomáháme, education is on Vzdělávání. Drafts are left out; an empty placement is an empty array.
//	@Tags			pages
//	@Produce		json
//	@Param			placement	path	string	true	"Place of the website"	Enums(legal, help_violence, help_anger, education)
//	@Success		200	{object}	domain.Response[[]domain.PlacementItem]	"Placement retrieved"
//	@Failure		404	{object}	domain.ErrorResponse	"Placement not found"
//	@Failure		500	{object}	domain.ErrorResponse	"Internal server error"
//	@Router			/v1/placements/{placement} [get]
func (h *Handlers) GetPublishedPlacement(w http.ResponseWriter, r *http.Request) {
	list, err := h.service.GetPublishedPlacement(r.Context(), chi.URLParam(r, "placement"))
	if err != nil {
		renderServiceError(w, r, err, "failed to get published placement")
		return
	}
	items := make([]domain.PlacementItem, 0, len(list))
	for _, item := range list {
		if page := item.Page; page != nil {
			// Pages are Czech until they get translations.
			items = append(items, domain.PlacementItem{Kind: string(KindPage), Title: page.Title, Language: "cs", Slug: &page.Slug})
			continue
		}
		doc := item.Document
		url, size, err := h.publicFile(doc)
		if err != nil {
			renderInternalError(w, r, err, "invalid published document")
			return
		}
		items = append(items, domain.PlacementItem{Kind: string(KindDocument), Title: doc.Title, Language: string(doc.Language), FileURL: &url, FileSizeBytes: &size})
	}
	renderData(w, r, http.StatusOK, items)
}

// ------------------------------------------------------------ admin pages

// ListPages returns every page for staff.
//
//	@Summary		List pages (admin)
//	@Description	Returns drafts and published pages by title, without paging and without texts.
//	@Tags			admin-pages
//	@Produce		json
//	@Success		200	{object}	domain.Response[[]domain.AdminPageMinimal]	"Pages retrieved"
//	@Failure		401	{object}	domain.ErrorResponse	"Unauthorized"
//	@Failure		500	{object}	domain.ErrorResponse	"Internal server error"
//	@Router			/v1/admin/pages [get]
//	@Security		CookieAuth
func (h *Handlers) ListPages(w http.ResponseWriter, r *http.Request) {
	list, err := h.service.ListPages(r.Context())
	if err != nil {
		renderInternalError(w, r, err, "failed to list pages")
		return
	}
	items := make([]domain.AdminPageMinimal, 0, len(list))
	for _, page := range list {
		items = append(items, toAdminPageMinimal(page))
	}
	renderData(w, r, http.StatusOK, items)
}

// GetPage returns a page for staff.
//
//	@Summary		Get page (admin)
//	@Description	Returns a draft or published page with its text and all attachments. Missing and deleted pages are not found.
//	@Tags			admin-pages
//	@Produce		json
//	@Param			id	path	integer	true	"Page ID"
//	@Success		200	{object}	domain.Response[domain.AdminPage]	"Page retrieved"
//	@Failure		400	{object}	domain.ErrorResponse	"Invalid page ID"
//	@Failure		404	{object}	domain.ErrorResponse	"Page not found"
//	@Failure		401	{object}	domain.ErrorResponse	"Unauthorized"
//	@Failure		500	{object}	domain.ErrorResponse	"Internal server error"
//	@Router			/v1/admin/pages/{id} [get]
//	@Security		CookieAuth
func (h *Handlers) GetPage(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r, "Invalid page ID.")
	if !ok {
		return
	}
	page, err := h.service.GetPage(r.Context(), id)
	renderPage(w, r, http.StatusOK, page, err, "failed to get page")
}

// CreatePage stores a new draft.
//
//	@Summary		Create page draft (admin)
//	@Description	Creates a draft; title is required (max. 120 characters), lead has at most 300 characters and content_html at most 100000 characters of HTML; content_html is sanitized with the article profile and broken markup is repaired. The slug is made from the title. Attachments and placements are set separately.
//	@Tags			admin-pages
//	@Produce		json
//	@Param			X-Requested-With	header	string	true	"Any non-empty value (CSRF protection)"
//	@Param			request	body	domain.PageRequest	true	"Texts of the page"
//	@Success		201	{object}	domain.Response[domain.AdminPage]	"Draft created"
//	@Failure		400	{object}	domain.ValidationErrorResponse	"Invalid request body or fields"
//	@Failure		409	{object}	domain.ErrorResponse	"Could not allocate a unique slug"
//	@Failure		401	{object}	domain.ErrorResponse	"Unauthorized"
//	@Failure		403	{object}	domain.ErrorResponse	"Missing X-Requested-With header"
//	@Failure		500	{object}	domain.ErrorResponse	"Internal server error"
//	@Router			/v1/admin/pages [post]
//	@Security		CookieAuth
func (h *Handlers) CreatePage(w http.ResponseWriter, r *http.Request) {
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	in, ok := decode(w, r, ParsePageRequest)
	if !ok {
		return
	}
	page, err := h.service.CreatePage(r.Context(), actorID, in)
	renderPage(w, r, http.StatusCreated, page, err, "failed to create page")
}

// UpdatePage replaces the texts of a page.
//
//	@Summary		Update page (admin)
//	@Description	Replaces the texts of a draft or published page; title is required (max. 120 characters), lead has at most 300 characters and content_html at most 100000 characters of HTML; content_html is sanitized with the article profile and broken markup is repaired. A published page must keep a lead and a text and no field may contain a working text marker. The slug follows the title until the first publication; the slug of a system page never changes.
//	@Tags			admin-pages
//	@Produce		json
//	@Param			X-Requested-With	header	string	true	"Any non-empty value (CSRF protection)"
//	@Param			id	path	integer	true	"Page ID"
//	@Param			request	body	domain.PageRequest	true	"Texts of the page"
//	@Success		200	{object}	domain.Response[domain.AdminPage]	"Page updated"
//	@Failure		400	{object}	domain.ValidationErrorResponse	"Invalid ID, request body or fields"
//	@Failure		404	{object}	domain.ErrorResponse	"Page not found"
//	@Failure		409	{object}	domain.ErrorResponse	"Could not allocate a unique slug"
//	@Failure		401	{object}	domain.ErrorResponse	"Unauthorized"
//	@Failure		403	{object}	domain.ErrorResponse	"Missing X-Requested-With header"
//	@Failure		500	{object}	domain.ErrorResponse	"Internal server error"
//	@Router			/v1/admin/pages/{id} [put]
//	@Security		CookieAuth
func (h *Handlers) UpdatePage(w http.ResponseWriter, r *http.Request) {
	actorID, id, ok := h.mutation(w, r, "Invalid page ID.")
	if !ok {
		return
	}
	in, ok := decode(w, r, ParsePageRequest)
	if !ok {
		return
	}
	page, err := h.service.UpdatePage(r.Context(), actorID, id, in)
	renderPage(w, r, http.StatusOK, page, err, "failed to update page")
}

// SetPageDocuments replaces the attachments of a page.
//
//	@Summary		Set page documents (admin)
//	@Description	Makes the listed documents the attachments of the page, in this order. The list is complete: documents left out are detached, an empty list detaches all. Drafts may be attached; the website leaves them out. At most 20.
//	@Tags			admin-pages
//	@Produce		json
//	@Param			X-Requested-With	header	string	true	"Any non-empty value (CSRF protection)"
//	@Param			id	path	integer	true	"Page ID"
//	@Param			request	body	domain.PageDocumentsRequest	true	"All attachments in order"
//	@Success		200	{object}	domain.Response[domain.AdminPage]	"Attachments saved"
//	@Failure		400	{object}	domain.ValidationErrorResponse	"Invalid ID, request body, unknown or duplicate document"
//	@Failure		404	{object}	domain.ErrorResponse	"Page not found"
//	@Failure		401	{object}	domain.ErrorResponse	"Unauthorized"
//	@Failure		403	{object}	domain.ErrorResponse	"Missing X-Requested-With header"
//	@Failure		500	{object}	domain.ErrorResponse	"Internal server error"
//	@Router			/v1/admin/pages/{id}/documents [put]
//	@Security		CookieAuth
func (h *Handlers) SetPageDocuments(w http.ResponseWriter, r *http.Request) {
	actorID, id, ok := h.mutation(w, r, "Invalid page ID.")
	if !ok {
		return
	}
	ids, ok := decode(w, r, func(req domain.PageDocumentsRequest) ([]int, error) { return ParseDocumentIDs(req.DocumentIDs) })
	if !ok {
		return
	}
	page, err := h.service.SetPageDocuments(r.Context(), actorID, id, ids)
	renderPage(w, r, http.StatusOK, page, err, "failed to set page documents")
}

// SetPagePlacements sets the places that link to a page.
//
//	@Summary		Set places of a page (admin)
//	@Description	Makes the listed places of the website the only ones that link to the page. In a new place it goes to the end; the order of the other links is kept (see PUT /v1/admin/placements/{placement}). An empty list removes it from every place.
//	@Tags			admin-pages
//	@Produce		json
//	@Param			X-Requested-With	header	string	true	"Any non-empty value (CSRF protection)"
//	@Param			id	path	integer	true	"Page ID"
//	@Param			request	body	domain.PlacementsRequest	true	"Every place that links to the page"
//	@Success		200	{object}	domain.Response[domain.AdminPage]	"Places saved"
//	@Failure		400	{object}	domain.ValidationErrorResponse	"Invalid ID, request body, unknown or duplicate place, or a full place"
//	@Failure		404	{object}	domain.ErrorResponse	"Page not found"
//	@Failure		401	{object}	domain.ErrorResponse	"Unauthorized"
//	@Failure		403	{object}	domain.ErrorResponse	"Missing X-Requested-With header"
//	@Failure		500	{object}	domain.ErrorResponse	"Internal server error"
//	@Router			/v1/admin/pages/{id}/placements [put]
//	@Security		CookieAuth
func (h *Handlers) SetPagePlacements(w http.ResponseWriter, r *http.Request) {
	actorID, id, ok := h.mutation(w, r, "Invalid page ID.")
	if !ok {
		return
	}
	names, ok := decode(w, r, parsePlacementsRequest)
	if !ok {
		return
	}
	page, err := h.service.SetPagePlacements(r.Context(), actorID, id, names)
	renderPage(w, r, http.StatusOK, page, err, "failed to set page placements")
}

func parsePlacementsRequest(req domain.PlacementsRequest) ([]string, error) {
	return ParsePlacements(req.Placements)
}

// PublishPage publishes a draft.
//
//	@Summary		Publish page (admin)
//	@Description	Publishes a draft now. It needs a lead (also the meta description) and a text, and no field may contain [PRACOVNÍ TEXT] or [WORKING DRAFT].
//	@Tags			admin-pages
//	@Produce		json
//	@Param			X-Requested-With	header	string	true	"Any non-empty value (CSRF protection)"
//	@Param			id	path	integer	true	"Page ID"
//	@Success		200	{object}	domain.Response[domain.AdminPage]	"Page published"
//	@Failure		400	{object}	domain.ValidationErrorResponse	"Invalid ID, missing lead or text, or working text marker"
//	@Failure		404	{object}	domain.ErrorResponse	"Page not found"
//	@Failure		409	{object}	domain.ErrorResponse	"Page is already published"
//	@Failure		401	{object}	domain.ErrorResponse	"Unauthorized"
//	@Failure		403	{object}	domain.ErrorResponse	"Missing X-Requested-With header"
//	@Failure		500	{object}	domain.ErrorResponse	"Internal server error"
//	@Router			/v1/admin/pages/{id}/publish [post]
//	@Security		CookieAuth
func (h *Handlers) PublishPage(w http.ResponseWriter, r *http.Request) {
	actorID, id, ok := h.mutation(w, r, "Invalid page ID.")
	if !ok {
		return
	}
	page, err := h.service.PublishPage(r.Context(), actorID, id)
	renderPage(w, r, http.StatusOK, page, err, "failed to publish page")
}

// UnpublishPage turns a published page back into a draft.
//
//	@Summary		Unpublish page (admin)
//	@Description	The page is then not found on the website and disappears from its placements there; it stays assigned to them.
//	@Tags			admin-pages
//	@Produce		json
//	@Param			X-Requested-With	header	string	true	"Any non-empty value (CSRF protection)"
//	@Param			id	path	integer	true	"Page ID"
//	@Success		200	{object}	domain.Response[domain.AdminPage]	"Page unpublished"
//	@Failure		400	{object}	domain.ErrorResponse	"Invalid page ID"
//	@Failure		404	{object}	domain.ErrorResponse	"Page not found"
//	@Failure		409	{object}	domain.ErrorResponse	"Page is not published"
//	@Failure		401	{object}	domain.ErrorResponse	"Unauthorized"
//	@Failure		403	{object}	domain.ErrorResponse	"Missing X-Requested-With header"
//	@Failure		500	{object}	domain.ErrorResponse	"Internal server error"
//	@Router			/v1/admin/pages/{id}/unpublish [post]
//	@Security		CookieAuth
func (h *Handlers) UnpublishPage(w http.ResponseWriter, r *http.Request) {
	actorID, id, ok := h.mutation(w, r, "Invalid page ID.")
	if !ok {
		return
	}
	page, err := h.service.UnpublishPage(r.Context(), actorID, id)
	renderPage(w, r, http.StatusOK, page, err, "failed to unpublish page")
}

// DeletePage soft-deletes a page.
//
//	@Summary		Delete page (admin)
//	@Description	Soft-deletes a page and detaches its documents; they stay in the library. A page in a placement must be removed from it first, a system page cannot be deleted. The slug stays reserved.
//	@Tags			admin-pages
//	@Param			X-Requested-With	header	string	true	"Any non-empty value (CSRF protection)"
//	@Param			id	path	integer	true	"Page ID"
//	@Success		204	"Page deleted"
//	@Failure		400	{object}	domain.ErrorResponse	"Invalid page ID"
//	@Failure		404	{object}	domain.ErrorResponse	"Page not found"
//	@Failure		409	{object}	domain.ErrorResponse	"Page is in use or is a system page"
//	@Failure		401	{object}	domain.ErrorResponse	"Unauthorized"
//	@Failure		403	{object}	domain.ErrorResponse	"Missing X-Requested-With header"
//	@Failure		500	{object}	domain.ErrorResponse	"Internal server error"
//	@Router			/v1/admin/pages/{id} [delete]
//	@Security		CookieAuth
func (h *Handlers) DeletePage(w http.ResponseWriter, r *http.Request) {
	h.remove(w, r, "Invalid page ID.", h.service.DeletePage, "failed to delete page")
}

// ------------------------------------------------------- admin placements

// GetPlacement returns everything in a placement for staff.
//
//	@Summary		Get placement (admin)
//	@Description	Returns the pages and documents of a place of the website in order, drafts included.
//	@Tags			admin-pages
//	@Produce		json
//	@Param			placement	path	string	true	"Place of the website"	Enums(legal, help_violence, help_anger, education)
//	@Success		200	{object}	domain.Response[domain.AdminPlacement]	"Placement retrieved"
//	@Failure		404	{object}	domain.ErrorResponse	"Placement not found"
//	@Failure		401	{object}	domain.ErrorResponse	"Unauthorized"
//	@Failure		500	{object}	domain.ErrorResponse	"Internal server error"
//	@Router			/v1/admin/placements/{placement} [get]
//	@Security		CookieAuth
func (h *Handlers) GetPlacement(w http.ResponseWriter, r *http.Request) {
	placement := chi.URLParam(r, "placement")
	items, err := h.service.GetPlacement(r.Context(), placement)
	renderPlacement(w, r, placement, items, err, "failed to get placement")
}

// SetPlacement replaces the content of a placement.
//
//	@Summary		Set placement (admin)
//	@Description	Makes the listed pages and documents the content of the place, in this order. The list is complete: items left out are removed from the place, an empty list empties it. Drafts may be placed; the website leaves them out. At most 50.
//	@Tags			admin-pages
//	@Produce		json
//	@Param			X-Requested-With	header	string	true	"Any non-empty value (CSRF protection)"
//	@Param			placement	path	string	true	"Place of the website"	Enums(legal, help_violence, help_anger, education)
//	@Param			request	body	domain.PlacementRequest	true	"All items in order"
//	@Success		200	{object}	domain.Response[domain.AdminPlacement]	"Placement saved"
//	@Failure		400	{object}	domain.ValidationErrorResponse	"Invalid request body, unknown or duplicate item"
//	@Failure		404	{object}	domain.ErrorResponse	"Placement not found"
//	@Failure		401	{object}	domain.ErrorResponse	"Unauthorized"
//	@Failure		403	{object}	domain.ErrorResponse	"Missing X-Requested-With header"
//	@Failure		500	{object}	domain.ErrorResponse	"Internal server error"
//	@Router			/v1/admin/placements/{placement} [put]
//	@Security		CookieAuth
func (h *Handlers) SetPlacement(w http.ResponseWriter, r *http.Request) {
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	refs, ok := decode(w, r, func(req domain.PlacementRequest) ([]ItemRef, error) { return ParsePlacementItems(req.Items) })
	if !ok {
		return
	}
	placement := chi.URLParam(r, "placement")
	items, err := h.service.SetPlacement(r.Context(), actorID, placement, refs)
	renderPlacement(w, r, placement, items, err, "failed to set placement")
}

// ---------------------------------------------------------------- helpers

// publicFile returns the URL and size of a published document.
func (h *Handlers) publicFile(doc *Document) (string, int64, error) {
	if doc.FileKey == nil || doc.FileSizeBytes == nil {
		return "", 0, errPublishedWithoutAFile
	}
	url, err := h.fileURLs.FileURL(*doc.FileKey)
	return url, *doc.FileSizeBytes, err
}

func toPageMinimal(page *Page) domain.PageMinimal {
	return domain.PageMinimal{Slug: page.Slug, Title: page.Title, UpdatedAt: formatTime(page.UpdatedAt)}
}

func toAdminPageMinimal(page *Page) domain.AdminPageMinimal {
	return domain.AdminPageMinimal{
		ID:          strconv.Itoa(page.ID),
		SystemKey:   page.SystemKey,
		Slug:        page.Slug,
		Title:       page.Title,
		Lead:        page.Lead,
		Status:      string(page.Status()),
		EffectiveOn: formatOptionalDate(page.EffectiveOn),
		Placements:  notNil(page.Placements),
		PublishedAt: formatOptionalTime(page.PublishedAt),
		CreatedAt:   formatTime(page.CreatedAt),
		UpdatedAt:   formatTime(page.UpdatedAt),
	}
}

func renderPage(w http.ResponseWriter, r *http.Request, status int, page *Page, err error, logMessage string) {
	if err != nil {
		renderServiceError(w, r, err, logMessage)
		return
	}
	out := domain.AdminPage{
		AdminPageMinimal: toAdminPageMinimal(page),
		ContentHTML:      page.ContentHTML,
		Documents:        make([]domain.AdminPageDocument, 0, len(page.Documents)),
	}
	for _, doc := range page.Documents {
		out.Documents = append(out.Documents, domain.AdminPageDocument{
			ID: strconv.Itoa(doc.ID), Title: doc.Title, Language: string(doc.Language), Status: string(doc.Status()),
		})
	}
	renderData(w, r, status, out)
}

func renderPlacement(w http.ResponseWriter, r *http.Request, placement string, items []*PlacementItem, err error, logMessage string) {
	if err != nil {
		renderServiceError(w, r, err, logMessage)
		return
	}
	out := domain.AdminPlacement{Placement: placement, Items: make([]domain.AdminPlacementItem, 0, len(items))}
	for _, item := range items {
		ref := item.Ref()
		row := domain.AdminPlacementItem{Kind: string(ref.Kind), ID: strconv.Itoa(ref.ID)}
		if item.Page != nil {
			row.Title, row.Status = item.Page.Title, string(item.Page.Status())
		} else {
			row.Title, row.Status = item.Document.Title, string(item.Document.Status())
		}
		out.Items = append(out.Items, row)
	}
	renderData(w, r, http.StatusOK, out)
}

// mutation returns the actor and the {id} of a mutating request.
func (h *Handlers) mutation(w http.ResponseWriter, r *http.Request, invalidID string) (actorID, id int, ok bool) {
	if actorID, ok = requireStaff(w, r); !ok {
		return 0, 0, false
	}
	id, ok = parseID(w, r, invalidID)
	return actorID, id, ok
}

func (h *Handlers) remove(w http.ResponseWriter, r *http.Request, invalidID string, fn func(ctx context.Context, actorID, id int) error, logMessage string) {
	actorID, id, ok := h.mutation(w, r, invalidID)
	if !ok {
		return
	}
	if err := fn(r.Context(), actorID, id); err != nil {
		renderServiceError(w, r, err, logMessage)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// requireStaff returns the ID of the authenticated staff member, the author
// and audit actor of every mutation.
func requireStaff(w http.ResponseWriter, r *http.Request) (int, bool) {
	s, ok := auth.StaffFromContext(r.Context())
	if !ok || s == nil {
		renderMessage(w, r, http.StatusUnauthorized, "Unauthorized.")
		return 0, false
	}
	return s.ID, true
}

// decode reads exactly one JSON value of at most maxRequestBodyBytes and
// validates it with parse. Unknown fields are ignored, as for articles.
func decode[Req, In any](w http.ResponseWriter, r *http.Request, parse func(Req) (In, error)) (In, bool) {
	var req Req
	var none In
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBodyBytes))
	if err := dec.Decode(&req); err != nil {
		renderMessage(w, r, http.StatusBadRequest, "Invalid request body.")
		return none, false
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		renderMessage(w, r, http.StatusBadRequest, "Invalid request body.")
		return none, false
	}
	in, err := parse(req)
	if err != nil {
		renderServiceError(w, r, err, "failed to validate request")
		return none, false
	}
	return in, true
}

// parseID parses the {id} path parameter. IDs are positive INT columns.
func parseID(w http.ResponseWriter, r *http.Request, invalidID string) (int, bool) {
	id, ok := parseIDString(chi.URLParam(r, "id"))
	if !ok {
		renderMessage(w, r, http.StatusBadRequest, invalidID)
	}
	return id, ok
}

// renderServiceError maps service errors to responses. Unknown errors are
// logged and reported as a generic 500.
func renderServiceError(w http.ResponseWriter, r *http.Request, err error, logMessage string) {
	var validationErr *ValidationError
	switch {
	case errors.As(err, &validationErr):
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, domain.ValidationErrorResponse{Message: "Validation failed.", Errors: validationErr.Errors})
	case errors.Is(err, ErrPageNotFound):
		renderMessage(w, r, http.StatusNotFound, "Page not found.")
	case errors.Is(err, ErrDocumentNotFound):
		renderMessage(w, r, http.StatusNotFound, "Document not found.")
	case errors.Is(err, ErrPlacementNotFound):
		renderMessage(w, r, http.StatusNotFound, "Placement not found.")
	case errors.Is(err, ErrPageAlreadyPublished):
		renderMessage(w, r, http.StatusConflict, "Page is already published.")
	case errors.Is(err, ErrPageNotPublished):
		renderMessage(w, r, http.StatusConflict, "Page is not published.")
	case errors.Is(err, ErrPageInUse):
		renderMessage(w, r, http.StatusConflict, "Page is in use.")
	case errors.Is(err, ErrSystemPage):
		renderMessage(w, r, http.StatusConflict, "This page cannot be deleted.")
	case errors.Is(err, ErrSlugConflict):
		renderMessage(w, r, http.StatusConflict, "Could not allocate a unique slug. Try again.")
	case errors.Is(err, ErrDocumentPublished):
		renderMessage(w, r, http.StatusConflict, "Document is already published.")
	case errors.Is(err, ErrDocumentNotPublished):
		renderMessage(w, r, http.StatusConflict, "Document is not published.")
	case errors.Is(err, ErrDocumentInUse):
		renderMessage(w, r, http.StatusConflict, "Document is in use.")
	case errors.Is(err, ErrStorageUnavailable):
		renderMessage(w, r, http.StatusServiceUnavailable, "File storage is temporarily unavailable.")
	default:
		renderInternalError(w, r, err, logMessage)
	}
}

func renderData[T any](w http.ResponseWriter, r *http.Request, status int, data T) {
	render.Status(r, status)
	render.JSON(w, r, domain.Response[T]{Data: data})
}

func renderMessage(w http.ResponseWriter, r *http.Request, status int, message string) {
	render.Status(r, status)
	render.JSON(w, r, domain.ErrorResponse{Message: message})
}

// renderInternalError logs err server-side and answers with a generic body,
// so database and storage details never reach the client.
func renderInternalError(w http.ResponseWriter, r *http.Request, err error, logMessage string) {
	slog.With("service", "pages").With("error", err).Error(logMessage)
	renderMessage(w, r, http.StatusInternalServerError, "Internal server error.")
}

// formatTime renders timestamps as RFC 3339 in UTC.
func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

func formatOptionalTime(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := formatTime(*t)
	return &s
}

func formatOptionalDate(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := formatDate(t)
	return &s
}

// notNil makes an empty list an empty JSON array.
func notNil(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}
