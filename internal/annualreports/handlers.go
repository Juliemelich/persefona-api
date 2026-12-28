package annualreports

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
	"github.com/Juliemelich/persefona-api/internal/translation"
)

// maxRequestBodyBytes follows the admin articles and courses API.
const maxRequestBodyBytes = 1 << 20

// service is what the handlers need; *Service implements it and tests use a
// fake.
type service interface {
	ListPublished(ctx context.Context) ([]*AnnualReport, error)
	List(ctx context.Context) ([]*AnnualReport, error)
	GetByID(ctx context.Context, id int) (*AnnualReport, error)
	Create(ctx context.Context, actorID int, year *int) (*AnnualReport, error)
	UpdateYear(ctx context.Context, actorID, id int, year *int) (*AnnualReport, error)
	CheckUpload(ctx context.Context, id int) error
	SetFile(ctx context.Context, actorID, id int, pdf PDF) (*AnnualReport, error)
	Publish(ctx context.Context, actorID, id int) (*AnnualReport, error)
	Unpublish(ctx context.Context, actorID, id int) (*AnnualReport, error)
	Delete(ctx context.Context, actorID, id int) error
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

// ListPublished returns the published annual reports.
//
//	@Summary		List published annual reports
//	@Description	Returns published, non-deleted annual reports, newest year first, without paging. An empty result is an empty array. title is "Výroční zpráva {year}", with lang=en "Annual report {year}"; the reports themselves are the same in every language (Czech PDFs). file_url opens the PDF inline (GET /files/{key}).
//	@Tags			annual-reports
//	@Produce		json
//	@Param			lang	query		string	false	"Language of the title, Czech by default"	Enums(cs, en)
//	@Success		200	{object}	domain.Response[[]domain.AnnualReport]	"Annual reports retrieved"
//	@Failure		400	{object}	domain.ErrorResponse	"Unsupported language"
//	@Failure		500	{object}	domain.ErrorResponse					"Internal server error"
//	@Router			/v1/annual-reports [get]
func (h *Handlers) ListPublished(w http.ResponseWriter, r *http.Request) {
	lang, err := translation.FromQuery(r.URL.Query())
	if err != nil {
		renderMessage(w, r, http.StatusBadRequest, translation.MsgUnsupportedLanguage)
		return
	}
	list, err := h.service.ListPublished(r.Context())
	if err != nil {
		renderInternalError(w, r, err, "failed to list published annual reports")
		return
	}
	items := make([]domain.AnnualReport, 0, len(list))
	for _, report := range list {
		if report.FileKey == nil || report.FileSizeBytes == nil || report.PublishedAt == nil {
			renderInternalError(w, r, errors.New("published report without file"), "invalid published annual report")
			return
		}
		url, err := h.fileURLs.FileURL(*report.FileKey)
		if err != nil {
			renderInternalError(w, r, err, "failed to build annual report file URL")
			return
		}
		items = append(items, domain.AnnualReport{
			ID:            strconv.Itoa(report.ID),
			Year:          report.Year,
			Title:         report.TitleIn(lang),
			FileURL:       url,
			FileSizeBytes: *report.FileSizeBytes,
			PublishedAt:   formatTime(*report.PublishedAt),
		})
	}
	render.Status(r, http.StatusOK)
	render.JSON(w, r, domain.Response[[]domain.AnnualReport]{Data: items})
}

// List returns every non-deleted annual report for staff.
//
//	@Summary		List annual reports (admin)
//	@Description	Returns non-deleted drafts and published reports, newest year first, without paging.
//	@Tags			admin-annual-reports
//	@Produce		json
//	@Success		200	{object}	domain.Response[[]domain.AdminAnnualReport]	"Annual reports retrieved"
//	@Failure		401	{object}	domain.ErrorResponse						"Unauthorized"
//	@Failure		500	{object}	domain.ErrorResponse						"Internal server error"
//	@Router			/v1/admin/annual-reports [get]
//	@Security		CookieAuth
func (h *Handlers) List(w http.ResponseWriter, r *http.Request) {
	list, err := h.service.List(r.Context())
	if err != nil {
		renderInternalError(w, r, err, "failed to list annual reports")
		return
	}
	items := make([]domain.AdminAnnualReport, 0, len(list))
	for _, report := range list {
		item, err := h.toAdmin(report)
		if err != nil {
			renderInternalError(w, r, err, "failed to build annual report file URL")
			return
		}
		items = append(items, item)
	}
	render.Status(r, http.StatusOK)
	render.JSON(w, r, domain.Response[[]domain.AdminAnnualReport]{Data: items})
}

// Get returns a non-deleted annual report for staff.
//
//	@Summary		Get annual report (admin)
//	@Description	Returns a non-deleted draft or published report. Missing and deleted reports are not found.
//	@Tags			admin-annual-reports
//	@Produce		json
//	@Param			id	path		integer										true	"Annual report ID"
//	@Success		200	{object}	domain.Response[domain.AdminAnnualReport]	"Annual report retrieved"
//	@Failure		400	{object}	domain.ErrorResponse						"Invalid annual report ID"
//	@Failure		401	{object}	domain.ErrorResponse						"Unauthorized"
//	@Failure		404	{object}	domain.ErrorResponse						"Annual report not found"
//	@Failure		500	{object}	domain.ErrorResponse						"Internal server error"
//	@Router			/v1/admin/annual-reports/{id} [get]
//	@Security		CookieAuth
func (h *Handlers) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	report, err := h.service.GetByID(r.Context(), id)
	if err != nil {
		renderServiceError(w, r, err, "failed to get annual report")
		return
	}
	h.renderAdmin(w, r, http.StatusOK, report)
}

// GetFile streams the PDF of a draft or published report to staff.
//
//	@Summary		Open annual report PDF (admin)
//	@Description	Streams the current PDF of a non-deleted draft or published report with the session cookie, so staff can open a draft that GET /files/{key} does not serve. Same headers as GET /files/{key} (inline with vyrocni-zprava-<year>.pdf, nosniff, Content-Security-Policy, Cross-Origin-Resource-Policy), but Cache-Control: no-store. A report without a file is not found.
//	@Tags			admin-annual-reports
//	@Produce		application/pdf,json
//	@Param			id	path		integer					true	"Annual report ID"
//	@Success		200	{string}	string					"PDF bytes"
//	@Failure		400	{object}	domain.ErrorResponse	"Invalid annual report ID"
//	@Failure		401	{object}	domain.ErrorResponse	"Unauthorized"
//	@Failure		404	{object}	domain.ErrorResponse	"Annual report or file not found"
//	@Failure		500	{object}	domain.ErrorResponse	"Internal server error"
//	@Failure		503	{object}	domain.ErrorResponse	"File storage unavailable"
//	@Router			/v1/admin/annual-reports/{id}/file [get]
//	@Security		CookieAuth
func (h *Handlers) GetFile(w http.ResponseWriter, r *http.Request) {
	if _, ok := requireStaff(w, r); !ok {
		return
	}
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	report, err := h.service.GetByID(r.Context(), id)
	if err != nil {
		renderServiceError(w, r, err, "failed to get annual report")
		return
	}
	if report.FileKey == nil {
		renderMessage(w, r, http.StatusNotFound, "Annual report has no file.")
		return
	}
	if h.store == nil {
		renderServiceError(w, r, ErrStorageUnavailable, "")
		return
	}
	info := &files.FileInfo{DownloadName: DownloadName(report.Year)}
	if report.FileSHA256 != nil {
		info.SHA256 = *report.FileSHA256
	}
	files.ServeFile(w, r, h.store, *report.FileKey, info, files.PrivateCacheControl)
}

// Create stores a new draft without a file.
//
//	@Summary		Create annual report draft (admin)
//	@Description	Creates a draft for a year from 1990 to the current year that no other non-deleted report has. The PDF is uploaded separately with PUT /v1/admin/annual-reports/{id}/file.
//	@Tags			admin-annual-reports
//	@Produce		json
//	@Param			X-Requested-With	header		string										true	"Any non-empty value (CSRF protection)"
//	@Param			request				body		domain.AnnualReportRequest					true	"Year of the report"
//	@Success		201					{object}	domain.Response[domain.AdminAnnualReport]	"Draft created"
//	@Failure		400					{object}	domain.ValidationErrorResponse				"Invalid request body, invalid year or year already taken"
//	@Failure		401					{object}	domain.ErrorResponse						"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse						"Missing X-Requested-With header"
//	@Failure		500					{object}	domain.ErrorResponse						"Internal server error"
//	@Router			/v1/admin/annual-reports [post]
//	@Security		CookieAuth
func (h *Handlers) Create(w http.ResponseWriter, r *http.Request) {
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	body := &domain.AnnualReportRequest{}
	if !decodeJSONBody(w, r, body) {
		return
	}
	report, err := h.service.Create(r.Context(), actorID, body.Year)
	if err != nil {
		renderServiceError(w, r, err, "failed to create annual report")
		return
	}
	h.renderAdmin(w, r, http.StatusCreated, report)
}

// Update changes the year of a report.
//
//	@Summary		Update annual report (admin)
//	@Description	Changes the year (1990 to the current year, unique among non-deleted reports) of a draft or published report. Sending the current year changes nothing.
//	@Tags			admin-annual-reports
//	@Produce		json
//	@Param			X-Requested-With	header		string										true	"Any non-empty value (CSRF protection)"
//	@Param			id					path		integer										true	"Annual report ID"
//	@Param			request				body		domain.AnnualReportRequest					true	"New year"
//	@Success		200					{object}	domain.Response[domain.AdminAnnualReport]	"Annual report updated"
//	@Failure		400					{object}	domain.ValidationErrorResponse				"Invalid ID, request body or year, or year already taken"
//	@Failure		401					{object}	domain.ErrorResponse						"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse						"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse						"Annual report not found"
//	@Failure		500					{object}	domain.ErrorResponse						"Internal server error"
//	@Router			/v1/admin/annual-reports/{id} [patch]
//	@Security		CookieAuth
func (h *Handlers) Update(w http.ResponseWriter, r *http.Request) {
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	body := &domain.AnnualReportRequest{}
	if !decodeJSONBody(w, r, body) {
		return
	}
	report, err := h.service.UpdateYear(r.Context(), actorID, id, body.Year)
	if err != nil {
		renderServiceError(w, r, err, "failed to update annual report")
		return
	}
	h.renderAdmin(w, r, http.StatusOK, report)
}

// Publish publishes a draft report that has a file.
//
//	@Summary		Publish annual report (admin)
//	@Description	Publishes a draft now. The report must have a PDF; otherwise 400 on file. The report then appears in the public list.
//	@Tags			admin-annual-reports
//	@Produce		json
//	@Param			X-Requested-With	header		string										true	"Any non-empty value (CSRF protection)"
//	@Param			id					path		integer										true	"Annual report ID"
//	@Success		200					{object}	domain.Response[domain.AdminAnnualReport]	"Annual report published"
//	@Failure		400					{object}	domain.ValidationErrorResponse				"Invalid ID or no PDF uploaded"
//	@Failure		401					{object}	domain.ErrorResponse						"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse						"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse						"Annual report not found"
//	@Failure		409					{object}	domain.ErrorResponse						"Annual report is already published"
//	@Failure		500					{object}	domain.ErrorResponse						"Internal server error"
//	@Router			/v1/admin/annual-reports/{id}/publish [post]
//	@Security		CookieAuth
func (h *Handlers) Publish(w http.ResponseWriter, r *http.Request) {
	h.transition(w, r, h.service.Publish, "failed to publish annual report")
}

// Unpublish turns a published report back into a draft.
//
//	@Summary		Unpublish annual report (admin)
//	@Description	Sets published_at to null; the report disappears from the public list and file_url answers 404. The file stays stored; staff can still open it at /v1/admin/annual-reports/{id}/file.
//	@Tags			admin-annual-reports
//	@Produce		json
//	@Param			X-Requested-With	header		string										true	"Any non-empty value (CSRF protection)"
//	@Param			id					path		integer										true	"Annual report ID"
//	@Success		200					{object}	domain.Response[domain.AdminAnnualReport]	"Annual report unpublished"
//	@Failure		400					{object}	domain.ErrorResponse						"Invalid annual report ID"
//	@Failure		401					{object}	domain.ErrorResponse						"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse						"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse						"Annual report not found"
//	@Failure		409					{object}	domain.ErrorResponse						"Annual report is not published"
//	@Failure		500					{object}	domain.ErrorResponse						"Internal server error"
//	@Router			/v1/admin/annual-reports/{id}/unpublish [post]
//	@Security		CookieAuth
func (h *Handlers) Unpublish(w http.ResponseWriter, r *http.Request) {
	h.transition(w, r, h.service.Unpublish, "failed to unpublish annual report")
}

// Delete soft-deletes a report.
//
//	@Summary		Delete annual report (admin)
//	@Description	Soft-deletes a draft or published report; its year becomes free. The stored PDF is deleted after the change is committed and its URL stops working.
//	@Tags			admin-annual-reports
//	@Param			X-Requested-With	header	string	true	"Any non-empty value (CSRF protection)"
//	@Param			id					path	integer	true	"Annual report ID"
//	@Success		204					"Annual report deleted"
//	@Failure		400					{object}	domain.ErrorResponse	"Invalid annual report ID"
//	@Failure		401					{object}	domain.ErrorResponse	"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse	"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse	"Annual report not found"
//	@Failure		500					{object}	domain.ErrorResponse	"Internal server error"
//	@Router			/v1/admin/annual-reports/{id} [delete]
//	@Security		CookieAuth
func (h *Handlers) Delete(w http.ResponseWriter, r *http.Request) {
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	if err := h.service.Delete(r.Context(), actorID, id); err != nil {
		renderServiceError(w, r, err, "failed to delete annual report")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handlers) transition(w http.ResponseWriter, r *http.Request, fn func(ctx context.Context, actorID, id int) (*AnnualReport, error), logMessage string) {
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	report, err := fn(r.Context(), actorID, id)
	if err != nil {
		renderServiceError(w, r, err, logMessage)
		return
	}
	h.renderAdmin(w, r, http.StatusOK, report)
}

func (h *Handlers) renderAdmin(w http.ResponseWriter, r *http.Request, status int, report *AnnualReport) {
	out, err := h.toAdmin(report)
	if err != nil {
		renderInternalError(w, r, err, "failed to build annual report file URL")
		return
	}
	render.Status(r, status)
	render.JSON(w, r, domain.Response[domain.AdminAnnualReport]{Data: out})
}

func (h *Handlers) toAdmin(report *AnnualReport) (domain.AdminAnnualReport, error) {
	out := domain.AdminAnnualReport{
		ID:            strconv.Itoa(report.ID),
		Year:          report.Year,
		Title:         report.Title(),
		Status:        string(report.Status()),
		FileSizeBytes: report.FileSizeBytes,
		PublishedAt:   formatOptionalTime(report.PublishedAt),
		CreatedAt:     formatTime(report.CreatedAt),
		UpdatedAt:     formatTime(report.UpdatedAt),
	}
	if report.FileKey != nil {
		url, err := h.fileURLs.FileURL(*report.FileKey)
		if err != nil {
			return domain.AdminAnnualReport{}, err
		}
		out.FileURL = &url
	}
	return out, nil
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

// decodeJSONBody reads exactly one JSON value of at most
// maxRequestBodyBytes into dst. Unknown fields are ignored, as for articles.
func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBodyBytes))
	if err := dec.Decode(dst); err != nil {
		renderMessage(w, r, http.StatusBadRequest, "Invalid request body.")
		return false
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		renderMessage(w, r, http.StatusBadRequest, "Invalid request body.")
		return false
	}
	return true
}

// parseID parses the {id} path parameter. IDs are positive INT columns.
func parseID(w http.ResponseWriter, r *http.Request) (int, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 32)
	if err != nil || id < 1 {
		renderMessage(w, r, http.StatusBadRequest, "Invalid annual report ID.")
		return 0, false
	}
	return int(id), true
}

// renderServiceError maps service errors to responses. Unknown errors are
// logged and reported as a generic 500.
func renderServiceError(w http.ResponseWriter, r *http.Request, err error, logMessage string) {
	var validationErr *ValidationError
	switch {
	case errors.As(err, &validationErr):
		renderValidationErrors(w, r, validationErr.Errors)
	case errors.Is(err, ErrNotFound):
		renderMessage(w, r, http.StatusNotFound, "Annual report not found.")
	case errors.Is(err, ErrAlreadyPublished):
		renderMessage(w, r, http.StatusConflict, "Annual report is already published.")
	case errors.Is(err, ErrNotPublished):
		renderMessage(w, r, http.StatusConflict, "Annual report is not published.")
	case errors.Is(err, ErrStorageUnavailable):
		renderMessage(w, r, http.StatusServiceUnavailable, "File storage is temporarily unavailable.")
	default:
		renderInternalError(w, r, err, logMessage)
	}
}

func renderMessage(w http.ResponseWriter, r *http.Request, status int, message string) {
	render.Status(r, status)
	render.JSON(w, r, domain.ErrorResponse{Message: message})
}

func renderValidationErrors(w http.ResponseWriter, r *http.Request, errs []domain.ValidationError) {
	render.Status(r, http.StatusBadRequest)
	render.JSON(w, r, domain.ValidationErrorResponse{Message: "Validation failed.", Errors: errs})
}

// renderInternalError logs err server-side and answers with a generic body,
// so database and storage details never reach the client.
func renderInternalError(w http.ResponseWriter, r *http.Request, err error, logMessage string) {
	slog.With("service", "annualreports").With("error", err).Error(logMessage)
	render.Status(r, http.StatusInternalServerError)
	render.JSON(w, r, domain.ErrorResponse{Message: "Internal server error."})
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
