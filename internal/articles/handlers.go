package articles

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/render"

	"github.com/Juliemelich/persefona-api/internal/auth"
	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/images"
)

const (
	maxRequestBodyBytes = 1 << 20

	defaultPublicLimit = 100
	defaultAdminLimit  = 25
	maxLimit           = 100
)

type Handlers struct {
	service   *Service
	imageURLs *images.URLBuilder
}

// NewHandlers returns the article handlers. imageURLs builds absolute cover
// URLs: lists use the card variant, single-article responses the detail
// variant.
func NewHandlers(service *Service, imageURLs *images.URLBuilder) *Handlers {
	return &Handlers{service: service, imageURLs: imageURLs}
}

// ListPublished returns published articles, newest first.
//
//	@Summary		List published articles
//	@Description	Returns published, non-deleted articles with their Czech translation, ordered by published_at and id descending. An empty result is an empty array. cover_image_url is the absolute URL of the small card image, or null without a cover image.
//	@Tags			articles
//	@Produce		json
//	@Param			limit	query		int										false	"Items per page (default 100, max 100)"	minimum(1)	maximum(100)
//	@Param			offset	query		int										false	"Items to skip (default 0)"				minimum(0)
//	@Success		200		{object}	domain.Response[[]domain.ArticleMinimal]	"Articles retrieved"
//	@Failure		400		{object}	domain.ValidationErrorResponse			"Invalid paging parameters"
//	@Failure		500		{object}	domain.ErrorResponse					"Internal server error"
//	@Router			/v1/articles [get]
func (h *Handlers) ListPublished(w http.ResponseWriter, r *http.Request) {
	limit, offset, validationErrors := parsePaging(r.URL.Query(), defaultPublicLimit)
	if len(validationErrors) > 0 {
		renderValidationErrors(w, r, validationErrors)
		return
	}

	list, err := h.service.ListPublished(r.Context(), limit, offset)
	if err != nil {
		renderInternalError(w, r, err, "failed to list published articles")
		return
	}

	items := make([]domain.ArticleMinimal, 0, len(list))
	for _, a := range list {
		item, err := h.toArticleMinimal(a, images.VariantCard)
		if err != nil {
			renderInternalError(w, r, err, "failed to build article cover URL")
			return
		}
		items = append(items, item)
	}

	render.Status(r, http.StatusOK)
	render.JSON(w, r, domain.Response[[]domain.ArticleMinimal]{Data: items})
}

// GetPublished returns a published article by its slug.
//
//	@Summary		Get published article
//	@Description	Returns a published, non-deleted article by the slug of its Czech translation. Drafts and deleted articles are not found. cover_image_url is the absolute URL of the large detail image, or null without a cover image.
//	@Tags			articles
//	@Produce		json
//	@Param			slug	path		string							true	"Article slug"
//	@Success		200		{object}	domain.Response[domain.Article]	"Article retrieved"
//	@Failure		404		{object}	domain.ErrorResponse			"Article not found"
//	@Failure		500		{object}	domain.ErrorResponse			"Internal server error"
//	@Router			/v1/articles/{slug} [get]
func (h *Handlers) GetPublished(w http.ResponseWriter, r *http.Request) {
	a, err := h.service.GetPublishedBySlug(r.Context(), chi.URLParam(r, "slug"))
	if err != nil {
		h.renderServiceError(w, r, err, "failed to get published article")
		return
	}

	minimal, err := h.toArticleMinimal(a, images.VariantDetail)
	if err != nil {
		renderInternalError(w, r, err, "failed to build article cover URL")
		return
	}

	render.Status(r, http.StatusOK)
	render.JSON(w, r, domain.Response[domain.Article]{Data: domain.Article{
		ArticleMinimal: minimal,
		ContentHTML:    a.Translation.ContentHTML,
		UpdatedAt:      formatTime(a.Translation.UpdatedAt),
	}})
}

// List returns non-deleted articles for staff.
//
//	@Summary		List articles (admin)
//	@Description	Returns non-deleted drafts and published articles with their Czech translation: drafts first, then published articles newest first. cover_image_url is the absolute URL of the small card image, or null without a cover image.
//	@Tags			admin-articles
//	@Produce		json
//	@Param			status	query		string									false	"Filter by status"						Enums(draft, published)
//	@Param			limit	query		int										false	"Items per page (default 25, max 100)"	minimum(1)	maximum(100)
//	@Param			offset	query		int										false	"Items to skip (default 0)"				minimum(0)
//	@Success		200		{object}	domain.Response[[]domain.AdminArticle]	"Articles retrieved"
//	@Failure		400		{object}	domain.ValidationErrorResponse			"Invalid query parameters"
//	@Failure		401		{object}	domain.ErrorResponse					"Unauthorized"
//	@Failure		500		{object}	domain.ErrorResponse					"Internal server error"
//	@Router			/v1/admin/articles [get]
//	@Security		CookieAuth
func (h *Handlers) List(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	limit, offset, validationErrors := parsePaging(query, defaultAdminLimit)

	filters := ListFilters{Limit: limit, Offset: offset}
	if query.Has("status") {
		switch status := Status(query.Get("status")); status {
		case StatusDraft, StatusPublished:
			filters.Status = &status
		default:
			validationErrors = append(validationErrors, domain.ValidationError{Field: "status", Message: "Status must be draft or published."})
		}
	}
	if len(validationErrors) > 0 {
		renderValidationErrors(w, r, validationErrors)
		return
	}

	list, err := h.service.List(r.Context(), filters)
	if err != nil {
		renderInternalError(w, r, err, "failed to list articles")
		return
	}

	items := make([]domain.AdminArticle, 0, len(list))
	for _, a := range list {
		item, err := h.toAdminArticle(a, images.VariantCard)
		if err != nil {
			renderInternalError(w, r, err, "failed to build article cover URL")
			return
		}
		items = append(items, item)
	}

	render.Status(r, http.StatusOK)
	render.JSON(w, r, domain.Response[[]domain.AdminArticle]{Data: items})
}

// Create stores a new draft article.
//
//	@Summary		Create article draft (admin)
//	@Description	Creates a draft with its Czech translation. The slug is generated from the title and is unique across all translations. content_html is sanitized; reading_minutes is derived from it when omitted.
//	@Tags			admin-articles
//	@Accept			json
//	@Produce		json
//	@Param			X-Requested-With	header		string								true	"Any non-empty value (CSRF protection)"
//	@Param			request				body		domain.ArticleRequest				true	"Article content"
//	@Success		201					{object}	domain.Response[domain.AdminArticle]	"Draft created"
//	@Failure		400					{object}	domain.ValidationErrorResponse		"Invalid request body"
//	@Failure		401					{object}	domain.ErrorResponse				"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse				"Missing X-Requested-With header"
//	@Failure		409					{object}	domain.ErrorResponse				"Slug could not be allocated"
//	@Failure		500					{object}	domain.ErrorResponse				"Internal server error"
//	@Router			/v1/admin/articles [post]
//	@Security		CookieAuth
func (h *Handlers) Create(w http.ResponseWriter, r *http.Request) {
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	in, ok := decodeInput(w, r)
	if !ok {
		return
	}

	a, err := h.service.Create(r.Context(), actorID, in)
	if err != nil {
		h.renderServiceError(w, r, err, "failed to create article")
		return
	}

	h.renderAdminArticle(w, r, http.StatusCreated, a)
}

// Get returns a non-deleted article for staff.
//
//	@Summary		Get article (admin)
//	@Description	Returns a non-deleted draft or published article with its Czech translation.
//	@Tags			admin-articles
//	@Produce		json
//	@Param			id	path		integer								true	"Article ID"
//	@Success		200	{object}	domain.Response[domain.AdminArticle]	"Article retrieved"
//	@Failure		400	{object}	domain.ErrorResponse				"Invalid article ID"
//	@Failure		401	{object}	domain.ErrorResponse				"Unauthorized"
//	@Failure		404	{object}	domain.ErrorResponse				"Article not found"
//	@Failure		500	{object}	domain.ErrorResponse				"Internal server error"
//	@Router			/v1/admin/articles/{id} [get]
//	@Security		CookieAuth
func (h *Handlers) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}

	a, err := h.service.GetByID(r.Context(), id)
	if err != nil {
		h.renderServiceError(w, r, err, "failed to get article")
		return
	}

	h.renderAdminArticle(w, r, http.StatusOK, a)
}

// Update replaces the Czech translation of a draft or published article.
//
//	@Summary		Update article (admin)
//	@Description	Replaces the Czech translation of a draft or published article. The slug follows the title only until the article is first published. content_html is sanitized; reading_minutes is derived from it when omitted.
//	@Tags			admin-articles
//	@Accept			json
//	@Produce		json
//	@Param			X-Requested-With	header		string								true	"Any non-empty value (CSRF protection)"
//	@Param			id					path		integer								true	"Article ID"
//	@Param			request				body		domain.ArticleRequest				true	"Article content"
//	@Success		200					{object}	domain.Response[domain.AdminArticle]	"Article updated"
//	@Failure		400					{object}	domain.ValidationErrorResponse		"Invalid article ID or request body"
//	@Failure		401					{object}	domain.ErrorResponse				"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse				"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse				"Article not found"
//	@Failure		409					{object}	domain.ErrorResponse				"Slug could not be allocated"
//	@Failure		500					{object}	domain.ErrorResponse				"Internal server error"
//	@Router			/v1/admin/articles/{id} [put]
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
	in, ok := decodeInput(w, r)
	if !ok {
		return
	}

	a, err := h.service.Update(r.Context(), actorID, id, in)
	if err != nil {
		h.renderServiceError(w, r, err, "failed to update article")
		return
	}

	h.renderAdminArticle(w, r, http.StatusOK, a)
}

// Publish publishes a draft immediately.
//
//	@Summary		Publish article (admin)
//	@Description	Validates that title, perex and content are present and, when the article has a cover image, that the Czech cover_image_alt is not blank. Sets published_at to now.
//	@Tags			admin-articles
//	@Produce		json
//	@Param			X-Requested-With	header		string								true	"Any non-empty value (CSRF protection)"
//	@Param			id					path		integer								true	"Article ID"
//	@Success		200					{object}	domain.Response[domain.AdminArticle]	"Article published"
//	@Failure		400					{object}	domain.ValidationErrorResponse		"Invalid article ID or missing required content"
//	@Failure		401					{object}	domain.ErrorResponse				"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse				"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse				"Article not found"
//	@Failure		409					{object}	domain.ErrorResponse				"Article is already published"
//	@Failure		500					{object}	domain.ErrorResponse				"Internal server error"
//	@Router			/v1/admin/articles/{id}/publish [post]
//	@Security		CookieAuth
func (h *Handlers) Publish(w http.ResponseWriter, r *http.Request) {
	h.transition(w, r, h.service.Publish, "failed to publish article")
}

// Unpublish turns a published article back into a draft.
//
//	@Summary		Unpublish article (admin)
//	@Description	Sets published_at to null. The slug is preserved.
//	@Tags			admin-articles
//	@Produce		json
//	@Param			X-Requested-With	header		string								true	"Any non-empty value (CSRF protection)"
//	@Param			id					path		integer								true	"Article ID"
//	@Success		200					{object}	domain.Response[domain.AdminArticle]	"Article unpublished"
//	@Failure		400					{object}	domain.ErrorResponse				"Invalid article ID"
//	@Failure		401					{object}	domain.ErrorResponse				"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse				"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse				"Article not found"
//	@Failure		409					{object}	domain.ErrorResponse				"Article is not published"
//	@Failure		500					{object}	domain.ErrorResponse				"Internal server error"
//	@Router			/v1/admin/articles/{id}/unpublish [post]
//	@Security		CookieAuth
func (h *Handlers) Unpublish(w http.ResponseWriter, r *http.Request) {
	h.transition(w, r, h.service.Unpublish, "failed to unpublish article")
}

// Delete soft-deletes an article.
//
//	@Summary		Delete article (admin)
//	@Description	Soft-deletes a draft or published article. Its slug stays reserved.
//	@Tags			admin-articles
//	@Param			X-Requested-With	header	string	true	"Any non-empty value (CSRF protection)"
//	@Param			id					path	integer	true	"Article ID"
//	@Success		204					"Article deleted"
//	@Failure		400					{object}	domain.ErrorResponse	"Invalid article ID"
//	@Failure		401					{object}	domain.ErrorResponse	"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse	"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse	"Article not found"
//	@Failure		500					{object}	domain.ErrorResponse	"Internal server error"
//	@Router			/v1/admin/articles/{id} [delete]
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
		h.renderServiceError(w, r, err, "failed to delete article")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// transition runs a publish/unpublish style state change and renders the
// resulting article.
func (h *Handlers) transition(w http.ResponseWriter, r *http.Request, fn func(ctx context.Context, actorID, id int) (*Article, error), logMessage string) {
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	id, ok := parseID(w, r)
	if !ok {
		return
	}

	a, err := fn(r.Context(), actorID, id)
	if err != nil {
		h.renderServiceError(w, r, err, logMessage)
		return
	}

	h.renderAdminArticle(w, r, http.StatusOK, a)
}

// renderAdminArticle renders a single article for staff with the detail
// cover variant. A cover URL that cannot be built is an internal error.
func (h *Handlers) renderAdminArticle(w http.ResponseWriter, r *http.Request, status int, a *Article) {
	out, err := h.toAdminArticle(a, images.VariantDetail)
	if err != nil {
		renderInternalError(w, r, err, "failed to build article cover URL")
		return
	}
	render.Status(r, status)
	render.JSON(w, r, domain.Response[domain.AdminArticle]{Data: out})
}

// renderServiceError maps service errors to responses. Unknown errors are
// logged and reported as a generic 500.
func (h *Handlers) renderServiceError(w http.ResponseWriter, r *http.Request, err error, logMessage string) {
	var validationErr *ValidationError
	switch {
	case errors.As(err, &validationErr):
		renderValidationErrors(w, r, validationErr.Errors)
	case errors.Is(err, ErrArticleNotFound):
		render.Status(r, http.StatusNotFound)
		render.JSON(w, r, domain.ErrorResponse{Message: "Article not found."})
	case errors.Is(err, ErrAlreadyPublished):
		render.Status(r, http.StatusConflict)
		render.JSON(w, r, domain.ErrorResponse{Message: "Article is already published."})
	case errors.Is(err, ErrNotPublished):
		render.Status(r, http.StatusConflict)
		render.JSON(w, r, domain.ErrorResponse{Message: "Article is not published."})
	case errors.Is(err, ErrSlugConflict):
		render.Status(r, http.StatusConflict)
		render.JSON(w, r, domain.ErrorResponse{Message: "Could not allocate a unique slug. Try again."})
	default:
		if !renderCoverError(w, r, err) {
			renderInternalError(w, r, err, logMessage)
		}
	}
}

func renderInternalError(w http.ResponseWriter, r *http.Request, err error, logMessage string) {
	slog.With("service", "articles").With("error", err).Error(logMessage)
	render.Status(r, http.StatusInternalServerError)
	render.JSON(w, r, domain.ErrorResponse{Message: "Internal server error."})
}

func renderValidationErrors(w http.ResponseWriter, r *http.Request, errs []domain.ValidationError) {
	render.Status(r, http.StatusBadRequest)
	render.JSON(w, r, domain.ValidationErrorResponse{Message: "Validation failed.", Errors: errs})
}

func renderInvalidBody(w http.ResponseWriter, r *http.Request) {
	render.Status(r, http.StatusBadRequest)
	render.JSON(w, r, domain.ErrorResponse{Message: "Invalid request body."})
}

// requireStaff returns the ID of the authenticated staff member, the audit
// actor of every mutation.
func requireStaff(w http.ResponseWriter, r *http.Request) (int, bool) {
	s, ok := auth.StaffFromContext(r.Context())
	if !ok || s == nil {
		render.Status(r, http.StatusUnauthorized)
		render.JSON(w, r, domain.ErrorResponse{Message: "Unauthorized."})
		return 0, false
	}
	return s.ID, true
}

// parseID parses the {id} path parameter. IDs are positive INT columns, so
// anything outside 1..MaxInt32 cannot exist.
func parseID(w http.ResponseWriter, r *http.Request) (int, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 32)
	if err != nil || id < 1 {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, domain.ErrorResponse{Message: "Invalid article ID."})
		return 0, false
	}
	return int(id), true
}

// decodeInput reads exactly one JSON object into an Input.
func decodeInput(w http.ResponseWriter, r *http.Request) (Input, bool) {
	body := &domain.ArticleRequest{}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBodyBytes))
	if err := dec.Decode(body); err != nil {
		renderInvalidBody(w, r)
		return Input{}, false
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		renderInvalidBody(w, r)
		return Input{}, false
	}

	return Input{
		Title:          body.Title,
		Perex:          body.Perex,
		ContentHTML:    body.ContentHTML,
		ReadingMinutes: body.ReadingMinutes,
		CoverImageAlt:  body.CoverImageAlt,
	}, true
}

// parsePaging validates limit (1..maxLimit, default defaultLimit) and offset
// (>= 0, default 0). A parameter that is present but empty is invalid.
func parsePaging(query url.Values, defaultLimit int) (limit, offset int, errs []domain.ValidationError) {
	limit = defaultLimit
	if query.Has("limit") {
		n, err := strconv.Atoi(query.Get("limit"))
		if err != nil || n < 1 || n > maxLimit {
			errs = append(errs, domain.ValidationError{Field: "limit", Message: "Limit must be an integer between 1 and 100."})
		} else {
			limit = n
		}
	}
	if query.Has("offset") {
		n, err := strconv.Atoi(query.Get("offset"))
		if err != nil || n < 0 || n > math.MaxInt32 {
			errs = append(errs, domain.ValidationError{Field: "offset", Message: "Offset must be a non-negative integer."})
		} else {
			offset = n
		}
	}
	return limit, offset, errs
}

// formatTime renders timestamps as RFC 3339 in UTC.
func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
}

// cover returns the absolute URL of cover variant v and the alt text. Both
// are nil when the article has no cover image. The storage key itself is
// never returned.
func (h *Handlers) cover(a *Article, v images.Variant) (coverURL, alt *string, err error) {
	if a.CoverImageKey == nil {
		return nil, nil, nil
	}
	u, err := h.imageURLs.VariantURL(*a.CoverImageKey, v)
	if err != nil {
		return nil, nil, fmt.Errorf("article %d cover: %w", a.ID, err)
	}
	return &u, a.Translation.CoverImageAlt, nil
}

func (h *Handlers) toArticleMinimal(a *Article, v images.Variant) (domain.ArticleMinimal, error) {
	coverURL, alt, err := h.cover(a, v)
	if err != nil {
		return domain.ArticleMinimal{}, err
	}
	m := domain.ArticleMinimal{
		ID:             strconv.Itoa(a.ID),
		Slug:           a.Translation.Slug,
		Title:          a.Translation.Title,
		Perex:          a.Translation.Perex,
		ReadingMinutes: a.Translation.ReadingMinutes,
		CoverImageURL:  coverURL,
		CoverImageAlt:  alt,
	}
	if a.PublishedAt != nil {
		m.PublishedAt = formatTime(*a.PublishedAt)
	}
	return m, nil
}

func (h *Handlers) toAdminArticle(a *Article, v images.Variant) (domain.AdminArticle, error) {
	coverURL, alt, err := h.cover(a, v)
	if err != nil {
		return domain.AdminArticle{}, err
	}
	out := domain.AdminArticle{
		ID:                  strconv.Itoa(a.ID),
		AuthorID:            a.AuthorID,
		Status:              string(a.Status()),
		Language:            string(a.Translation.Language),
		Slug:                a.Translation.Slug,
		Title:               a.Translation.Title,
		Perex:               a.Translation.Perex,
		ContentHTML:         a.Translation.ContentHTML,
		ReadingMinutes:      a.Translation.ReadingMinutes,
		IsMachineTranslated: a.Translation.IsMachineTranslated,
		CoverImageURL:       coverURL,
		CoverImageAlt:       alt,
		CreatedAt:           formatTime(a.CreatedAt),
		UpdatedAt:           formatTime(a.UpdatedAt),
	}
	if a.PublishedAt != nil {
		publishedAt := formatTime(*a.PublishedAt)
		out.PublishedAt = &publishedAt
	}
	return out, nil
}
