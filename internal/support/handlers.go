package support

import (
	"bytes"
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
	"github.com/Juliemelich/persefona-api/internal/images"
)

// maxRequestBodyBytes follows the other admin JSON APIs.
const maxRequestBodyBytes = 1 << 20

// service is what the handlers need; *Service implements it and tests use a
// fake.
type service interface {
	Now() time.Time

	ListPublishedYears(ctx context.Context) ([]*SupportYear, error)

	ListFunders(ctx context.Context) ([]*Funder, error)
	GetFunder(ctx context.Context, id int) (*Funder, error)
	CreateFunder(ctx context.Context, actorID int, in FunderInput) (*Funder, error)
	UpdateFunder(ctx context.Context, actorID, id int, in FunderInput) (*Funder, error)
	DeleteFunder(ctx context.Context, actorID, id int) error
	CheckLogoUpload(ctx context.Context, id int) error
	SetLogo(ctx context.Context, actorID, id int, src []byte) (*Funder, error)
	RemoveLogo(ctx context.Context, actorID, id int) (*Funder, error)

	ListProjects(ctx context.Context) ([]*Project, error)
	GetProject(ctx context.Context, id int) (*Project, error)
	CreateProject(ctx context.Context, actorID int, in ProjectInput) (*Project, error)
	UpdateProject(ctx context.Context, actorID, id int, in ProjectInput) (*Project, error)
	DeleteProject(ctx context.Context, actorID, id int) error

	ListYears(ctx context.Context) ([]*SupportYear, error)
	GetYear(ctx context.Context, id int) (*SupportYear, error)
	CreateYear(ctx context.Context, actorID int, in YearInput) (*SupportYear, error)
	UpdateYear(ctx context.Context, actorID, id int, in YearInput) (*SupportYear, error)
	SetYearProjects(ctx context.Context, actorID, id int, ids []int) (*SupportYear, error)
	PublishYear(ctx context.Context, actorID, id int) (*SupportYear, error)
	UnpublishYear(ctx context.Context, actorID, id int) (*SupportYear, error)
	DeleteYear(ctx context.Context, actorID, id int) error
}

var _ service = (*Service)(nil)

type Handlers struct {
	service   service
	imageURLs *images.URLBuilder
}

func NewHandlers(svc service, imageURLs *images.URLBuilder) *Handlers {
	return &Handlers{service: svc, imageURLs: imageURLs}
}

// ListPublishedYears returns the public support years.
//
//	@Summary		List published support years
//	@Description	Returns the published, non-deleted support years that have at least one project, newest first, without paging, each with its non-deleted projects in their order. An empty result is an empty array. funder_logo_url is a transparent PNG (GET /images/{key}); funder_name, funder_logo_url, funder_logo_alt and ends_on may be null.
//	@Tags			support
//	@Produce		json
//	@Success		200	{object}	domain.Response[[]domain.SupportYear]	"Support years retrieved"
//	@Failure		500	{object}	domain.ErrorResponse					"Internal server error"
//	@Router			/v1/support-years [get]
func (h *Handlers) ListPublishedYears(w http.ResponseWriter, r *http.Request) {
	years, err := h.service.ListPublishedYears(r.Context())
	if err != nil {
		renderInternalError(w, r, err, "failed to list published support years")
		return
	}
	out := make([]domain.SupportYear, 0, len(years))
	for _, y := range years {
		projects := make([]domain.SupportProject, 0, len(y.Projects))
		for _, p := range y.Projects {
			item := domain.SupportProject{
				ID:            strconv.Itoa(p.ID),
				Title:         p.Title,
				Perex:         p.Perex,
				StartsOn:      formatDate(p.StartsOn),
				EndsOn:        formatOptionalDate(p.EndsOn),
				FunderName:    p.FunderName,
				FunderLogoAlt: p.FunderLogoAlt,
			}
			if p.FunderName == nil {
				item.FunderLogoAlt = nil
			}
			url, err := h.logoURL(p.FunderLogoKey)
			if err != nil {
				renderInternalError(w, r, err, "failed to build funder logo URL")
				return
			}
			item.FunderLogoURL = url
			projects = append(projects, item)
		}
		out = append(out, domain.SupportYear{Year: y.Year, Intro: y.Intro, Projects: projects})
	}
	render.Status(r, http.StatusOK)
	render.JSON(w, r, domain.Response[[]domain.SupportYear]{Data: out})
}

// logoURL returns the public URL of a logo, nil without one. The storage key
// itself is never returned.
func (h *Handlers) logoURL(baseKey *string) (*string, error) {
	if baseKey == nil {
		return nil, nil
	}
	url, err := h.imageURLs.VariantURL(*baseKey, images.VariantLogo)
	if err != nil {
		return nil, err
	}
	return &url, nil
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

// decodeObject reads exactly one JSON object of at most maxRequestBodyBytes
// into dst. Unknown fields are ignored, as for the other admin APIs. It
// returns the fields among notNull that were sent as null, which the
// validation reports.
func decodeObject(w http.ResponseWriter, r *http.Request, dst any, notNull ...string) ([]string, bool) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequestBodyBytes))
	if err != nil {
		renderMessage(w, r, http.StatusBadRequest, "Invalid request body.")
		return nil, false
	}
	var fields map[string]json.RawMessage
	dec := json.NewDecoder(bytes.NewReader(raw))
	if err := dec.Decode(&fields); err != nil || fields == nil ||
		!errors.Is(dec.Decode(&struct{}{}), io.EOF) || json.Unmarshal(raw, dst) != nil {
		renderMessage(w, r, http.StatusBadRequest, "Invalid request body.")
		return nil, false
	}
	nulls := []string{}
	for _, field := range notNull {
		if v, ok := fields[field]; ok && bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			nulls = append(nulls, field)
		}
	}
	return nulls, true
}

// parsePathID parses the {id} path parameter; IDs are positive INT columns.
func parsePathID(w http.ResponseWriter, r *http.Request, message string) (int, bool) {
	id, ok := parseID(chi.URLParam(r, "id"))
	if !ok {
		renderMessage(w, r, http.StatusBadRequest, message)
		return 0, false
	}
	return id, true
}

// renderServiceError maps service errors to responses. Unknown errors are
// logged and reported as a generic 500.
func renderServiceError(w http.ResponseWriter, r *http.Request, err error, logMessage string) {
	var validationErr *ValidationError
	switch {
	case errors.As(err, &validationErr):
		renderValidationErrors(w, r, validationErr.Errors)
	case errors.Is(err, ErrFunderNotFound):
		renderMessage(w, r, http.StatusNotFound, "Funder not found.")
	case errors.Is(err, ErrProjectNotFound):
		renderMessage(w, r, http.StatusNotFound, "Project not found.")
	case errors.Is(err, ErrSupportYearNotFound):
		renderMessage(w, r, http.StatusNotFound, "Support year not found.")
	case errors.Is(err, ErrFunderInUse):
		renderMessage(w, r, http.StatusConflict, "Funder is used by projects.")
	case errors.Is(err, ErrAlreadyPublished):
		renderMessage(w, r, http.StatusConflict, "Support year is already published.")
	case errors.Is(err, ErrNotPublished):
		renderMessage(w, r, http.StatusConflict, "Support year is not published.")
	case errors.Is(err, ErrStorageUnavailable):
		renderMessage(w, r, http.StatusServiceUnavailable, "Image storage is temporarily unavailable.")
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
	slog.With("service", "support").With("error", err).Error(logMessage)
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

func formatOptionalDate(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := formatDate(*t)
	return &s
}
