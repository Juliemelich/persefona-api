package educationpage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/render"

	"github.com/Juliemelich/persefona-api/internal/auth"
	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/images"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

const maxRequestBodyBytes = 1 << 20

type Handlers struct {
	service   *Service
	imageURLs *images.URLBuilder
}

func NewHandlers(service *Service, imageURLs *images.URLBuilder) *Handlers {
	return &Handlers{service: service, imageURLs: imageURLs}
}

// GetPublic returns the published content of the page.
//
//	@Summary		Get education page
//	@Description	Returns the editable parts of „Vzdělávání“: the photo of a course and the items of „Jak kurzy probíhají“ in the order set by staff. Always 200: while the page is not published, steps is [] and the photo fields are null, the same as without content.
//	@Tags			education-page
//	@Produce		json
//	@Success		200	{object}	domain.Response[domain.EducationPage]	"Education page retrieved"
//	@Failure		500	{object}	domain.ErrorResponse					"Internal server error"
//	@Router			/v1/education-page [get]
func (h *Handlers) GetPublic(w http.ResponseWriter, r *http.Request) {
	const logMessage = "failed to get education page"
	p, err := h.service.GetPublic(r.Context())
	if err != nil {
		renderServiceError(w, r, err, logMessage)
		return
	}
	md, lg, err := h.photoURLs(p)
	if err != nil {
		renderServiceError(w, r, err, logMessage)
		return
	}
	out := domain.EducationPage{Steps: toDomainSteps(p.Steps), PhotoURL: md, PhotoURLLarge: lg}
	if md != nil {
		out.PhotoAlt = &p.PhotoAlt
	}
	render.Status(r, http.StatusOK)
	render.JSON(w, r, domain.Response[domain.EducationPage]{Data: out})
}

// GetAdmin returns the page for staff.
//
//	@Summary		Get education page (admin)
//	@Description	Returns the editable parts of „Vzdělávání“, draft or published.
//	@Tags			admin-education-page
//	@Produce		json
//	@Success		200	{object}	domain.Response[domain.AdminEducationPage]	"Education page retrieved"
//	@Failure		401	{object}	domain.ErrorResponse						"Unauthorized"
//	@Failure		500	{object}	domain.ErrorResponse						"Internal server error"
//	@Router			/v1/admin/education-page [get]
//	@Security		CookieAuth
func (h *Handlers) GetAdmin(w http.ResponseWriter, r *http.Request) {
	p, err := h.service.Get(r.Context())
	h.renderAdmin(w, r, p, err, "failed to get education page")
}

// Update changes the sent fields of the page.
//
//	@Summary		Update education page (admin)
//	@Description	Changes only the fields present in the body; null is a 400 error on that field ("Must not be null."). steps is sent whole, at most 8 items with a title (at most 60 characters, unique letter case aside) and a text (at most 400 characters), both plain text and required. photo_alt (at most 300 characters) can be changed only while there is a photo and must not be empty then. A published page is changed on the website at once, so it must keep at least one item or a photo and must not contain the marker [PRACOVNÍ TEXT] or [WORKING DRAFT] ("Remove the working text marker before publishing."). A body that changes nothing returns the page unchanged.
//	@Tags			admin-education-page
//	@Produce		json
//	@Param			X-Requested-With	header		string										true	"Any non-empty value (CSRF protection)"
//	@Param			request				body		domain.EducationPageRequest					true	"Changed fields"
//	@Success		200					{object}	domain.Response[domain.AdminEducationPage]	"Education page updated"
//	@Failure		400					{object}	domain.ValidationErrorResponse				"Invalid request body or field values"
//	@Failure		401					{object}	domain.ErrorResponse						"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse						"Missing X-Requested-With header"
//	@Failure		500					{object}	domain.ErrorResponse						"Internal server error"
//	@Router			/v1/admin/education-page [patch]
//	@Security		CookieAuth
func (h *Handlers) Update(w http.ResponseWriter, r *http.Request) {
	h.change(w, r, func(ctx context.Context, actorID int) (*EducationPage, error) {
		patch, err := decodePatch(w, r)
		if err != nil {
			return nil, err
		}
		return h.service.Update(ctx, actorID, patch)
	}, "failed to update education page")
}

// Publish makes the page public.
//
//	@Summary		Publish education page (admin)
//	@Description	Requires at least one item or a photo and no marker [PRACOVNÍ TEXT] or [WORKING DRAFT] in any text.
//	@Tags			admin-education-page
//	@Produce		json
//	@Param			X-Requested-With	header		string										true	"Any non-empty value (CSRF protection)"
//	@Success		200					{object}	domain.Response[domain.AdminEducationPage]	"Education page published"
//	@Failure		400					{object}	domain.ValidationErrorResponse				"Nothing to publish or working text marker"
//	@Failure		401					{object}	domain.ErrorResponse						"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse						"Missing X-Requested-With header"
//	@Failure		409					{object}	domain.ErrorResponse						"Education page is already published"
//	@Failure		500					{object}	domain.ErrorResponse						"Internal server error"
//	@Router			/v1/admin/education-page/publish [post]
//	@Security		CookieAuth
func (h *Handlers) Publish(w http.ResponseWriter, r *http.Request) {
	h.change(w, r, h.service.Publish, "failed to publish education page")
}

// Unpublish turns the page back into a draft.
//
//	@Summary		Unpublish education page (admin)
//	@Description	Takes the photo and the items off the website; the rest of „Vzdělávání“ stays.
//	@Tags			admin-education-page
//	@Produce		json
//	@Param			X-Requested-With	header		string										true	"Any non-empty value (CSRF protection)"
//	@Success		200					{object}	domain.Response[domain.AdminEducationPage]	"Education page unpublished"
//	@Failure		401					{object}	domain.ErrorResponse						"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse						"Missing X-Requested-With header"
//	@Failure		409					{object}	domain.ErrorResponse						"Education page is not published"
//	@Failure		500					{object}	domain.ErrorResponse						"Internal server error"
//	@Router			/v1/admin/education-page/unpublish [post]
//	@Security		CookieAuth
func (h *Handlers) Unpublish(w http.ResponseWriter, r *http.Request) {
	h.change(w, r, h.service.Unpublish, "failed to unpublish education page")
}

// change runs fn for the authenticated staff member and answers with the
// whole page.
func (h *Handlers) change(w http.ResponseWriter, r *http.Request, fn func(ctx context.Context, actorID int) (*EducationPage, error), logMessage string) {
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	p, err := fn(r.Context(), actorID)
	h.renderAdmin(w, r, p, err, logMessage)
}

// decodePatch reads exactly one JSON object of at most maxRequestBodyBytes.
// Unknown fields are ignored, as in the other packages. A null field is
// recorded in Nulls and rejected by the validation.
func decodePatch(w http.ResponseWriter, r *http.Request) (Patch, error) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequestBodyBytes))
	if err != nil {
		return Patch{}, errInvalidBody
	}
	var fields map[string]json.RawMessage
	body := &domain.EducationPageRequest{}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if err := dec.Decode(&fields); err != nil || fields == nil ||
		!errors.Is(dec.Decode(&struct{}{}), io.EOF) || json.Unmarshal(raw, body) != nil {
		return Patch{}, errInvalidBody
	}

	p := Patch{PhotoAlt: body.PhotoAlt}
	for _, field := range []string{"steps", "photo_alt"} {
		if raw, ok := fields[field]; ok && bytes.Equal(raw, []byte("null")) {
			p.Nulls = append(p.Nulls, field)
		}
	}
	if body.Steps != nil {
		steps := make([]Step, 0, len(*body.Steps))
		for _, s := range *body.Steps {
			steps = append(steps, Step(s))
		}
		p.Steps = &steps
	}
	return p, nil
}

func (h *Handlers) renderAdmin(w http.ResponseWriter, r *http.Request, p *EducationPage, err error, logMessage string) {
	if err != nil {
		renderServiceError(w, r, err, logMessage)
		return
	}
	md, lg, err := h.photoURLs(p)
	if err != nil {
		renderServiceError(w, r, err, logMessage)
		return
	}
	out := domain.AdminEducationPage{
		Status:        string(translation.StatusOf(p.PublishedAt)),
		Steps:         toDomainSteps(p.Steps),
		PhotoURL:      md,
		PhotoURLLarge: lg,
		PhotoAlt:      p.PhotoAlt,
		CreatedAt:     formatTime(p.CreatedAt),
		UpdatedAt:     formatTime(p.UpdatedAt),
	}
	if p.PublishedAt != nil {
		published := formatTime(*p.PublishedAt)
		out.PublishedAt = &published
	}
	render.Status(r, http.StatusOK)
	render.JSON(w, r, domain.Response[domain.AdminEducationPage]{Data: out})
}

// photoURLs returns the md and lg URLs, both nil without a photo.
func (h *Handlers) photoURLs(p *EducationPage) (md, lg *string, err error) {
	if p.PhotoKey == nil {
		return nil, nil, nil
	}
	mdURL, err := h.imageURLs.VariantURL(*p.PhotoKey, images.VariantMd)
	if err != nil {
		return nil, nil, fmt.Errorf("education page photo: %w", err)
	}
	lgURL, err := h.imageURLs.VariantURL(*p.PhotoKey, images.VariantLg)
	if err != nil {
		return nil, nil, fmt.Errorf("education page photo: %w", err)
	}
	return &mdURL, &lgURL, nil
}

// toDomainSteps never returns nil, so JSON renders [] instead of null.
func toDomainSteps(steps []Step) []domain.EducationStep {
	out := make([]domain.EducationStep, 0, len(steps))
	for _, s := range steps {
		out = append(out, domain.EducationStep(s))
	}
	return out
}

func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

// requireStaff returns the ID of the authenticated staff member, the audit
// actor of every mutation.
func requireStaff(w http.ResponseWriter, r *http.Request) (int, bool) {
	s, ok := auth.StaffFromContext(r.Context())
	if !ok || s == nil {
		renderMessage(w, r, http.StatusUnauthorized, "Unauthorized.")
		return 0, false
	}
	return s.ID, true
}

// renderServiceError maps errors to responses. Unknown errors are logged and
// reported as a generic 500, so database details never reach the client.
func renderServiceError(w http.ResponseWriter, r *http.Request, err error, logMessage string) {
	var validationErr *ValidationError
	switch {
	case errors.As(err, &validationErr):
		renderValidationErrors(w, r, validationErr.Errors)
	case errors.Is(err, errInvalidBody):
		renderMessage(w, r, http.StatusBadRequest, "Invalid request body.")
	case errors.Is(err, ErrAlreadyPublished):
		renderMessage(w, r, http.StatusConflict, "Education page is already published.")
	case errors.Is(err, ErrNotPublished):
		renderMessage(w, r, http.StatusConflict, "Education page is not published.")
	case renderPhotoError(w, r, err):
	default:
		slog.With("service", "educationpage").With("error", err).Error(logMessage)
		renderMessage(w, r, http.StatusInternalServerError, "Internal server error.")
	}
}

func renderValidationErrors(w http.ResponseWriter, r *http.Request, errs []domain.ValidationError) {
	render.Status(r, http.StatusBadRequest)
	render.JSON(w, r, domain.ValidationErrorResponse{Message: "Validation failed.", Errors: errs})
}

func renderMessage(w http.ResponseWriter, r *http.Request, status int, message string) {
	render.Status(r, status)
	render.JSON(w, r, domain.ErrorResponse{Message: message})
}
