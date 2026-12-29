package aboutpage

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

// maxRequestBodyBytes follows the admin articles and courses API.
const maxRequestBodyBytes = 1 << 20

// service is what the handlers need; *Service implements it and tests use a
// fake.
type service interface {
	GetPublic(ctx context.Context, lang translation.Language) (*AboutPage, error)
	GetAdmin(ctx context.Context) (*AboutPage, error)
	Update(ctx context.Context, actorID int, p Patch) (*AboutPage, error)
	SetPhoto(ctx context.Context, actorID int, src []byte, alt *string) (*AboutPage, error)
	RemovePhoto(ctx context.Context, actorID int) (*AboutPage, error)
	UpdateTranslation(ctx context.Context, actorID int, lang translation.Language, in TranslationInput) (*AboutPage, error)
	PublishTranslation(ctx context.Context, actorID int, lang translation.Language) (*AboutPage, error)
	UnpublishTranslation(ctx context.Context, actorID int, lang translation.Language) (*AboutPage, error)
	DeleteTranslation(ctx context.Context, actorID int, lang translation.Language) (*AboutPage, error)
}

var _ service = (*Service)(nil)

type Handlers struct {
	service   service
	imageURLs *images.URLBuilder
}

func NewHandlers(svc service, imageURLs *images.URLBuilder) *Handlers {
	return &Handlers{service: svc, imageURLs: imageURLs}
}

// GetPublic returns the public "Kdo jsme" content.
//
//	@Summary		Get about page
//	@Description	Returns the "Kdo jsme" page: sanitized text_html, the figures with their year and the photo. The page always exists and is always public. Without figures stats is [] and stats_year null; without a photo photo_url, photo_url_large and photo_alt are null. With lang=en it returns the published English translation: figures in English number format ("2,859"), without the figures that have no translated label, and without the photo when its alt text is not translated. A missing or unpublished translation is 404 "Translation not available."; Czech is never returned in its place.
//	@Tags			about-page
//	@Produce		json
//	@Param			lang	query	string	false	"Language, Czech by default"	Enums(cs, en)
//	@Success		200	{object}	domain.Response[domain.AboutPage]	"About page retrieved"
//	@Failure		400	{object}	domain.ErrorResponse				"Unsupported language"
//	@Failure		404	{object}	domain.ErrorResponse				"Translation not available"
//	@Failure		500	{object}	domain.ErrorResponse				"Internal server error"
//	@Router			/v1/about-page [get]
func (h *Handlers) GetPublic(w http.ResponseWriter, r *http.Request) {
	lang, err := translation.FromQuery(r.URL.Query())
	if err != nil {
		renderServiceError(w, r, err, "")
		return
	}
	p, err := h.service.GetPublic(r.Context(), lang)
	if err != nil {
		renderServiceError(w, r, err, "failed to get about page")
		return
	}
	out, err := h.toPublic(p)
	if err != nil {
		renderInternalError(w, r, err, "failed to build about page photo URL")
		return
	}
	render.Status(r, http.StatusOK)
	render.JSON(w, r, domain.Response[domain.AboutPage]{Data: out})
}

// GetAdmin returns the page for staff.
//
//	@Summary		Get about page (admin)
//	@Description	Returns the "Kdo jsme" page with the stored stats_year (also without figures) and the stored photo_alt (also without a photo). translations.en carries the English translation with its status (missing, draft, published); is_outdated is true when the Czech text, a figure label or the alt text has changed since the translation was last saved.
//	@Tags			admin-about-page
//	@Produce		json
//	@Success		200	{object}	domain.Response[domain.AdminAboutPage]	"About page retrieved"
//	@Failure		401	{object}	domain.ErrorResponse					"Unauthorized"
//	@Failure		500	{object}	domain.ErrorResponse					"Internal server error"
//	@Router			/v1/admin/about-page [get]
//	@Security		CookieAuth
func (h *Handlers) GetAdmin(w http.ResponseWriter, r *http.Request) {
	p, err := h.service.GetAdmin(r.Context())
	if err != nil {
		renderInternalError(w, r, err, "failed to get about page")
		return
	}
	h.renderAdmin(w, r, p)
}

// Update changes the sent fields of the page.
//
//	@Summary		Update about page (admin)
//	@Description	Changes only the fields present in the body; a missing field is not changed. null clears only stats_year (allowed when the stored or sent stats are empty, otherwise 400); null in text_html, stats or photo_alt is a 400 error on that field ("Must not be null."). Fields: text_html (sanitized with the "Kdo jsme" profile p, br, strong, em, a[href] with http, https or mailto; required, at most 20 000 characters of HTML and 6 000 of text), stats_year (1990 to next year; required when there are figures), stats (sent whole, at most 8 items; value at most 12 characters of digits, spaces and , . % + – with at least one digit, a space between digits is stored as U+00A0; label at most 120 characters and unique) and photo_alt (at most 300 characters, required while there is a photo). No text may contain the marker [PRACOVNÍ TEXT] or [WORKING DRAFT]: the page has no draft, so it would be public at once ("Remove the working text marker before publishing."). All errors are reported at once. A body that changes nothing returns the page unchanged.
//	@Tags			admin-about-page
//	@Produce		json
//	@Param			X-Requested-With	header		string									true	"Any non-empty value (CSRF protection)"
//	@Param			request				body		domain.AboutPageRequest					true	"Changed fields"
//	@Success		200					{object}	domain.Response[domain.AdminAboutPage]	"About page updated"
//	@Failure		400					{object}	domain.ValidationErrorResponse			"Invalid request body or field values"
//	@Failure		401					{object}	domain.ErrorResponse					"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse					"Missing X-Requested-With header"
//	@Failure		500					{object}	domain.ErrorResponse					"Internal server error"
//	@Router			/v1/admin/about-page [patch]
//	@Security		CookieAuth
func (h *Handlers) Update(w http.ResponseWriter, r *http.Request) {
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	patch, ok := decodePatch(w, r)
	if !ok {
		return
	}

	p, err := h.service.Update(r.Context(), actorID, patch)
	if err != nil {
		renderServiceError(w, r, err, "failed to update about page")
		return
	}
	h.renderAdmin(w, r, p)
}

// decodePatch reads exactly one JSON object of at most maxRequestBodyBytes.
// Unknown fields are ignored, as for articles. A missing field is not
// changed; a present stats_year, even null, is a change; a null text_html,
// stats or photo_alt is recorded in Nulls and rejected by the validation.
func decodePatch(w http.ResponseWriter, r *http.Request) (Patch, bool) {
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxRequestBodyBytes))
	if err != nil {
		renderMessage(w, r, http.StatusBadRequest, "Invalid request body.")
		return Patch{}, false
	}
	var fields map[string]json.RawMessage
	body := &domain.AboutPageRequest{}
	dec := json.NewDecoder(bytes.NewReader(raw))
	if err := dec.Decode(&fields); err != nil || fields == nil ||
		!errors.Is(dec.Decode(&struct{}{}), io.EOF) || json.Unmarshal(raw, body) != nil {
		renderMessage(w, r, http.StatusBadRequest, "Invalid request body.")
		return Patch{}, false
	}

	p := Patch{TextHTML: body.TextHTML, PhotoAlt: body.PhotoAlt, StatsYear: body.StatsYear}
	_, p.StatsYearSet = fields["stats_year"]
	for _, field := range []string{"text_html", "stats", "photo_alt"} {
		if raw, ok := fields[field]; ok && bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			p.Nulls = append(p.Nulls, field)
		}
	}
	if body.Stats != nil {
		stats := make([]Stat, 0, len(*body.Stats))
		for _, s := range *body.Stats {
			stats = append(stats, Stat{Value: s.Value, Label: s.Label})
		}
		p.Stats = &stats
	}
	return p, true
}

func (h *Handlers) renderAdmin(w http.ResponseWriter, r *http.Request, p *AboutPage) {
	out, err := h.toAdmin(p)
	if err != nil {
		renderInternalError(w, r, err, "failed to build about page photo URL")
		return
	}
	render.Status(r, http.StatusOK)
	render.JSON(w, r, domain.Response[domain.AdminAboutPage]{Data: out})
}

// photoURLs returns the md and lg URLs, both nil without a photo. The
// storage key itself is never returned.
func (h *Handlers) photoURLs(p *AboutPage) (md, lg *string, err error) {
	if p.PhotoKey == nil {
		return nil, nil, nil
	}
	mdURL, err := h.imageURLs.VariantURL(*p.PhotoKey, images.VariantMd)
	if err != nil {
		return nil, nil, fmt.Errorf("about page photo: %w", err)
	}
	lgURL, err := h.imageURLs.VariantURL(*p.PhotoKey, images.VariantLg)
	if err != nil {
		return nil, nil, fmt.Errorf("about page photo: %w", err)
	}
	return &mdURL, &lgURL, nil
}

func (h *Handlers) toPublic(p *AboutPage) (domain.AboutPage, error) {
	md, lg, err := h.photoURLs(p)
	if err != nil {
		return domain.AboutPage{}, err
	}
	out := domain.AboutPage{
		TextHTML:      p.TextHTML,
		Stats:         toDomainStats(p.Stats),
		PhotoURL:      md,
		PhotoURLLarge: lg,
		UpdatedAt:     formatTime(p.UpdatedAt),
	}
	if len(p.Stats) > 0 {
		out.StatsYear = p.StatsYear
	}
	if md != nil {
		alt := p.PhotoAlt
		out.PhotoAlt = &alt
	}
	return out, nil
}

func (h *Handlers) toAdmin(p *AboutPage) (domain.AdminAboutPage, error) {
	md, lg, err := h.photoURLs(p)
	if err != nil {
		return domain.AdminAboutPage{}, err
	}
	return domain.AdminAboutPage{
		TextHTML:      p.TextHTML,
		StatsYear:     p.StatsYear,
		Stats:         toDomainStats(p.Stats),
		PhotoURL:      md,
		PhotoURLLarge: lg,
		PhotoAlt:      p.PhotoAlt,
		CreatedAt:     formatTime(p.CreatedAt),
		UpdatedAt:     formatTime(p.UpdatedAt),
		Translations:  domain.AdminAboutPageTranslations{En: toAdminTranslation(p, translation.English)},
	}, nil
}

func toDomainStats(stats []Stat) []domain.AboutPageStat {
	out := make([]domain.AboutPageStat, 0, len(stats))
	for _, s := range stats {
		out = append(out, domain.AboutPageStat{Value: s.Value, Label: s.Label})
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

// renderServiceError maps service errors to responses. Unknown errors are
// logged and reported as a generic 500.
func renderServiceError(w http.ResponseWriter, r *http.Request, err error, logMessage string) {
	var validationErr *ValidationError
	switch {
	case errors.As(err, &validationErr):
		renderValidationErrors(w, r, validationErr.Errors)
	case renderPhotoError(w, r, err):
	case renderTranslationError(w, r, err):
	default:
		renderInternalError(w, r, err, logMessage)
	}
}

// renderInternalError logs err server-side and answers with a generic body,
// so database details never reach the client.
func renderInternalError(w http.ResponseWriter, r *http.Request, err error, logMessage string) {
	slog.With("service", "aboutpage").With("error", err).Error(logMessage)
	renderMessage(w, r, http.StatusInternalServerError, "Internal server error.")
}

func renderValidationErrors(w http.ResponseWriter, r *http.Request, errs []domain.ValidationError) {
	render.Status(r, http.StatusBadRequest)
	render.JSON(w, r, domain.ValidationErrorResponse{Message: "Validation failed.", Errors: errs})
}

func renderMessage(w http.ResponseWriter, r *http.Request, status int, message string) {
	render.Status(r, status)
	render.JSON(w, r, domain.ErrorResponse{Message: message})
}
