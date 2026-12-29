package services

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
	"github.com/Juliemelich/persefona-api/internal/translation"
)

const maxRequestBodyBytes = 1 << 20

type Handlers struct {
	service *Service
}

func NewHandlers(service *Service) *Handlers {
	return &Handlers{service: service}
}

// ListPublic returns the published services of both groups.
//
//	@Summary		List published services
//	@Description	Returns the published services of „Jak pomáháme“ with their details: first the group violence, then anger, each in the order set by staff. There is no paging; an empty result is an empty array. With lang=en only services with a published translation are returned, Czech is never served in its place.
//	@Tags			services
//	@Produce		json
//	@Param			lang	query		string									false	"Language (default cs)"	Enums(cs, en)
//	@Success		200		{object}	domain.Response[[]domain.HelpService]	"Services retrieved"
//	@Failure		400		{object}	domain.ErrorResponse					"Unsupported language"
//	@Failure		500		{object}	domain.ErrorResponse					"Internal server error"
//	@Router			/v1/services [get]
func (h *Handlers) ListPublic(w http.ResponseWriter, r *http.Request) {
	const logMessage = "failed to list published services"
	lang, err := translation.FromQuery(r.URL.Query())
	if err != nil {
		renderServiceError(w, r, err, logMessage)
		return
	}
	list, err := h.service.ListPublic(r.Context(), lang)
	if err != nil {
		renderServiceError(w, r, err, logMessage)
		return
	}
	items := make([]domain.HelpService, 0, len(list))
	for _, s := range list {
		items = append(items, domain.HelpService{
			ID: strconv.Itoa(s.ID), Group: string(s.Group), Title: s.Title, Eyebrow: s.Eyebrow,
			Description: s.Description, Tags: nonNil(s.Tags), DetailHTML: s.DetailHTML,
		})
	}
	render.Status(r, http.StatusOK)
	render.JSON(w, r, domain.Response[[]domain.HelpService]{Data: items})
}

// List returns every non-deleted service for staff.
//
//	@Summary		List services (admin)
//	@Description	Returns the drafts and published services of both groups in the order of the website: first the group violence, then anger. There is no paging.
//	@Tags			admin-services
//	@Produce		json
//	@Success		200	{object}	domain.Response[[]domain.AdminHelpService]	"Services retrieved"
//	@Failure		401	{object}	domain.ErrorResponse						"Unauthorized"
//	@Failure		500	{object}	domain.ErrorResponse						"Internal server error"
//	@Router			/v1/admin/services [get]
//	@Security		CookieAuth
func (h *Handlers) List(w http.ResponseWriter, r *http.Request) {
	list, err := h.service.List(r.Context())
	if err != nil {
		renderServiceError(w, r, err, "failed to list services")
		return
	}
	renderAdminList(w, r, list)
}

// Get returns a non-deleted service for staff.
//
//	@Summary		Get service (admin)
//	@Description	Returns a draft or published service with its translations. Missing and deleted services are not found.
//	@Tags			admin-services
//	@Produce		json
//	@Param			id	path		integer									true	"Service ID"
//	@Success		200	{object}	domain.Response[domain.AdminHelpService]	"Service retrieved"
//	@Failure		400	{object}	domain.ErrorResponse					"Invalid service ID"
//	@Failure		401	{object}	domain.ErrorResponse					"Unauthorized"
//	@Failure		404	{object}	domain.ErrorResponse					"Service not found"
//	@Failure		500	{object}	domain.ErrorResponse					"Internal server error"
//	@Router			/v1/admin/services/{id} [get]
//	@Security		CookieAuth
func (h *Handlers) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	s, err := h.service.GetByID(r.Context(), id)
	if err != nil {
		renderServiceError(w, r, err, "failed to get service")
		return
	}
	renderAdmin(w, r, http.StatusOK, s)
}

// Create stores a new draft service.
//
//	@Summary		Create service draft (admin)
//	@Description	Creates a draft at the end of its group. The group and the title are required; a title is unique within its group, letter case aside. title, eyebrow, description and tags are plain text; detail_html is sanitized with the „text with lists“ profile. An eyebrow written in capitals is refused, the website capitalises it.
//	@Tags			admin-services
//	@Produce		json
//	@Param			X-Requested-With	header		string									true	"Any non-empty value (CSRF protection)"
//	@Param			request				body		domain.HelpServiceRequest				true	"Service"
//	@Success		201					{object}	domain.Response[domain.AdminHelpService]	"Draft created"
//	@Failure		400					{object}	domain.ValidationErrorResponse			"Invalid request body or field values"
//	@Failure		401					{object}	domain.ErrorResponse					"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse					"Missing X-Requested-With header"
//	@Failure		500					{object}	domain.ErrorResponse					"Internal server error"
//	@Router			/v1/admin/services [post]
//	@Security		CookieAuth
func (h *Handlers) Create(w http.ResponseWriter, r *http.Request) {
	const logMessage = "failed to create service"
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	in, err := decodeInput(w, r)
	if err != nil {
		renderServiceError(w, r, err, logMessage)
		return
	}
	s, err := h.service.Create(r.Context(), actorID, in)
	if err != nil {
		renderServiceError(w, r, err, logMessage)
		return
	}
	renderAdmin(w, r, http.StatusCreated, s)
}

// Update replaces the Czech texts and the group of a service.
//
//	@Summary		Update service (admin)
//	@Description	Replaces the Czech texts and the group of a draft or published service. A published one must keep a title and a description and must not contain the marker [PRACOVNÍ TEXT] or [WORKING DRAFT] in any field ("Remove the working text marker before publishing."). A service moved to the other group goes to its end; otherwise the position is kept. Saving unchanged content changes nothing.
//	@Tags			admin-services
//	@Produce		json
//	@Param			X-Requested-With	header		string									true	"Any non-empty value (CSRF protection)"
//	@Param			id					path		integer									true	"Service ID"
//	@Param			request				body		domain.HelpServiceRequest				true	"Service"
//	@Success		200					{object}	domain.Response[domain.AdminHelpService]	"Service updated"
//	@Failure		400					{object}	domain.ValidationErrorResponse			"Invalid service ID, request body or field values"
//	@Failure		401					{object}	domain.ErrorResponse					"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse					"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse					"Service not found"
//	@Failure		500					{object}	domain.ErrorResponse					"Internal server error"
//	@Router			/v1/admin/services/{id} [put]
//	@Security		CookieAuth
func (h *Handlers) Update(w http.ResponseWriter, r *http.Request) {
	h.change(w, r, func(ctx context.Context, actorID, id int) (*HelpService, error) {
		in, err := decodeInput(w, r)
		if err != nil {
			return nil, err
		}
		return h.service.Update(ctx, actorID, id, in)
	}, "failed to update service")
}

// Publish makes a draft service public.
//
//	@Summary		Publish service (admin)
//	@Description	Requires a title and a description and no marker [PRACOVNÍ TEXT] or [WORKING DRAFT] in any field.
//	@Tags			admin-services
//	@Produce		json
//	@Param			X-Requested-With	header		string									true	"Any non-empty value (CSRF protection)"
//	@Param			id					path		integer									true	"Service ID"
//	@Success		200					{object}	domain.Response[domain.AdminHelpService]	"Service published"
//	@Failure		400					{object}	domain.ValidationErrorResponse			"Invalid service ID, missing text or working text marker"
//	@Failure		401					{object}	domain.ErrorResponse					"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse					"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse					"Service not found"
//	@Failure		409					{object}	domain.ErrorResponse					"Service is already published"
//	@Failure		500					{object}	domain.ErrorResponse					"Internal server error"
//	@Router			/v1/admin/services/{id}/publish [post]
//	@Security		CookieAuth
func (h *Handlers) Publish(w http.ResponseWriter, r *http.Request) {
	h.change(w, r, h.service.Publish, "failed to publish service")
}

// Unpublish turns a published service back into a draft.
//
//	@Summary		Unpublish service (admin)
//	@Description	Takes the service off the website in every language. Its translations keep their own state and return with it.
//	@Tags			admin-services
//	@Produce		json
//	@Param			X-Requested-With	header		string									true	"Any non-empty value (CSRF protection)"
//	@Param			id					path		integer									true	"Service ID"
//	@Success		200					{object}	domain.Response[domain.AdminHelpService]	"Service unpublished"
//	@Failure		400					{object}	domain.ErrorResponse					"Invalid service ID"
//	@Failure		401					{object}	domain.ErrorResponse					"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse					"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse					"Service not found"
//	@Failure		409					{object}	domain.ErrorResponse					"Service is not published"
//	@Failure		500					{object}	domain.ErrorResponse					"Internal server error"
//	@Router			/v1/admin/services/{id}/unpublish [post]
//	@Security		CookieAuth
func (h *Handlers) Unpublish(w http.ResponseWriter, r *http.Request) {
	h.change(w, r, h.service.Unpublish, "failed to unpublish service")
}

// Delete soft-deletes a service.
//
//	@Summary		Delete service (admin)
//	@Description	Soft-deletes a draft or published service; it disappears from every list in every language and its title can be used again.
//	@Tags			admin-services
//	@Param			X-Requested-With	header	string	true	"Any non-empty value (CSRF protection)"
//	@Param			id					path	integer	true	"Service ID"
//	@Success		204					"Service deleted"
//	@Failure		400					{object}	domain.ErrorResponse	"Invalid service ID"
//	@Failure		401					{object}	domain.ErrorResponse	"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse	"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse	"Service not found"
//	@Failure		500					{object}	domain.ErrorResponse	"Internal server error"
//	@Router			/v1/admin/services/{id} [delete]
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
		renderServiceError(w, r, err, "failed to delete service")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Reorder sets the order of one group.
//
//	@Summary		Reorder services of a group (admin)
//	@Description	Sets the order of one group. ids must list each of its non-deleted services (drafts and published) exactly once, as decimal strings in the new order. A malformed list or an ID that never existed is 400 on ids; a list that misses a service of the group or names a deleted or moved one is 409. Returns the group in the new order. updated_at is not changed.
//	@Tags			admin-services
//	@Produce		json
//	@Param			X-Requested-With	header		string										true	"Any non-empty value (CSRF protection)"
//	@Param			request				body		domain.HelpServiceOrderRequest				true	"Group and service IDs in the new order"
//	@Success		200					{object}	domain.Response[[]domain.AdminHelpService]	"Order saved"
//	@Failure		400					{object}	domain.ValidationErrorResponse				"Invalid request body, group or service list"
//	@Failure		401					{object}	domain.ErrorResponse						"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse						"Missing X-Requested-With header"
//	@Failure		409					{object}	domain.ErrorResponse						"Service list changed"
//	@Failure		500					{object}	domain.ErrorResponse						"Internal server error"
//	@Router			/v1/admin/services/order [put]
//	@Security		CookieAuth
func (h *Handlers) Reorder(w http.ResponseWriter, r *http.Request) {
	const logMessage = "failed to reorder services"
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	var body *domain.HelpServiceOrderRequest
	if err := decodeBody(w, r, &body); err != nil || body == nil {
		renderServiceError(w, r, errInvalidBody, logMessage)
		return
	}
	list, err := h.service.Reorder(r.Context(), actorID, Group(body.Group), body.IDs)
	if err != nil {
		renderServiceError(w, r, err, logMessage)
		return
	}
	renderAdminList(w, r, list)
}

// UpdateTranslation stores the whole translation of a service.
//
//	@Summary		Save service translation (admin)
//	@Description	Stores the whole translation; without one, a draft is created. Every field is required ("Field is required." when missing or null), but a draft may leave them empty. The limits are those of the Czech texts. Saving marks the translation as up to date with the current Czech texts. A published translation must keep a title and a description and must not contain the marker [PRACOVNÍ TEXT] or [WORKING DRAFT] in any field. Saving unchanged content changes nothing.
//	@Tags			admin-services
//	@Produce		json
//	@Param			X-Requested-With	header		string									true	"Any non-empty value (CSRF protection)"
//	@Param			id					path		integer									true	"Service ID"
//	@Param			lang				path		string									true	"Language of the translation"	Enums(en)
//	@Param			request				body		domain.HelpServiceTranslationRequest	true	"Whole translation"
//	@Success		200					{object}	domain.Response[domain.AdminHelpService]	"Translation saved"
//	@Failure		400					{object}	domain.ValidationErrorResponse			"Unsupported language, invalid service ID, request body or field values"
//	@Failure		401					{object}	domain.ErrorResponse					"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse					"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse					"Service not found"
//	@Failure		500					{object}	domain.ErrorResponse					"Internal server error"
//	@Router			/v1/admin/services/{id}/translations/{lang} [put]
//	@Security		CookieAuth
func (h *Handlers) UpdateTranslation(w http.ResponseWriter, r *http.Request) {
	h.changeTranslation(w, r, func(ctx context.Context, actorID, id int, lang translation.Language) (*HelpService, error) {
		var body *domain.HelpServiceTranslationRequest
		if err := decodeBody(w, r, &body); err != nil || body == nil {
			return nil, errInvalidBody
		}
		return h.service.UpdateTranslation(ctx, actorID, id, lang, TranslationInput(*body))
	}, "failed to update service translation")
}

// PublishTranslation makes the translation public.
//
//	@Summary		Publish service translation (admin)
//	@Description	Requires a title and a description and no marker [PRACOVNÍ TEXT] or [WORKING DRAFT] in any field. The website shows the translation only while the Czech service is published too. An outdated translation can be published.
//	@Tags			admin-services
//	@Produce		json
//	@Param			X-Requested-With	header		string									true	"Any non-empty value (CSRF protection)"
//	@Param			id					path		integer									true	"Service ID"
//	@Param			lang				path		string									true	"Language of the translation"	Enums(en)
//	@Success		200					{object}	domain.Response[domain.AdminHelpService]	"Translation published"
//	@Failure		400					{object}	domain.ValidationErrorResponse			"Unsupported language, invalid service ID, missing text or working text marker"
//	@Failure		401					{object}	domain.ErrorResponse					"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse					"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse					"Service or translation not found"
//	@Failure		409					{object}	domain.ErrorResponse					"Translation is already published"
//	@Failure		500					{object}	domain.ErrorResponse					"Internal server error"
//	@Router			/v1/admin/services/{id}/translations/{lang}/publish [post]
//	@Security		CookieAuth
func (h *Handlers) PublishTranslation(w http.ResponseWriter, r *http.Request) {
	h.changeTranslation(w, r, h.service.PublishTranslation, "failed to publish service translation")
}

// UnpublishTranslation turns the translation back into a draft.
//
//	@Summary		Unpublish service translation (admin)
//	@Description	Turns a published translation back into a draft. The Czech service is not affected.
//	@Tags			admin-services
//	@Produce		json
//	@Param			X-Requested-With	header		string									true	"Any non-empty value (CSRF protection)"
//	@Param			id					path		integer									true	"Service ID"
//	@Param			lang				path		string									true	"Language of the translation"	Enums(en)
//	@Success		200					{object}	domain.Response[domain.AdminHelpService]	"Translation unpublished"
//	@Failure		400					{object}	domain.ErrorResponse					"Unsupported language or invalid service ID"
//	@Failure		401					{object}	domain.ErrorResponse					"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse					"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse					"Service or translation not found"
//	@Failure		409					{object}	domain.ErrorResponse					"Translation is not published"
//	@Failure		500					{object}	domain.ErrorResponse					"Internal server error"
//	@Router			/v1/admin/services/{id}/translations/{lang}/unpublish [post]
//	@Security		CookieAuth
func (h *Handlers) UnpublishTranslation(w http.ResponseWriter, r *http.Request) {
	h.changeTranslation(w, r, h.service.UnpublishTranslation, "failed to unpublish service translation")
}

// DeleteTranslation removes the translation for good.
//
//	@Summary		Delete service translation (admin)
//	@Description	Permanently removes a draft or published translation. The Czech service is not affected.
//	@Tags			admin-services
//	@Produce		json
//	@Param			X-Requested-With	header		string									true	"Any non-empty value (CSRF protection)"
//	@Param			id					path		integer									true	"Service ID"
//	@Param			lang				path		string									true	"Language of the translation"	Enums(en)
//	@Success		200					{object}	domain.Response[domain.AdminHelpService]	"Translation deleted"
//	@Failure		400					{object}	domain.ErrorResponse					"Unsupported language or invalid service ID"
//	@Failure		401					{object}	domain.ErrorResponse					"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse					"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse					"Service or translation not found"
//	@Failure		500					{object}	domain.ErrorResponse					"Internal server error"
//	@Router			/v1/admin/services/{id}/translations/{lang} [delete]
//	@Security		CookieAuth
func (h *Handlers) DeleteTranslation(w http.ResponseWriter, r *http.Request) {
	h.changeTranslation(w, r, h.service.DeleteTranslation, "failed to delete service translation")
}

// change runs fn for the authenticated staff member and the service in the
// path and answers with the whole service.
func (h *Handlers) change(w http.ResponseWriter, r *http.Request, fn func(ctx context.Context, actorID, id int) (*HelpService, error), logMessage string) {
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	s, err := fn(r.Context(), actorID, id)
	if err != nil {
		renderServiceError(w, r, err, logMessage)
		return
	}
	renderAdmin(w, r, http.StatusOK, s)
}

// changeTranslation is change for the language in the path.
func (h *Handlers) changeTranslation(w http.ResponseWriter, r *http.Request, fn func(ctx context.Context, actorID, id int, lang translation.Language) (*HelpService, error), logMessage string) {
	h.change(w, r, func(ctx context.Context, actorID, id int) (*HelpService, error) {
		lang, err := translation.ParseTarget(chi.URLParam(r, "lang"))
		if err != nil {
			return nil, err
		}
		return fn(ctx, actorID, id, lang)
	}, logMessage)
}

// decodeBody reads exactly one JSON value of at most maxRequestBodyBytes.
// Unknown fields are ignored, as in the other packages.
func decodeBody(w http.ResponseWriter, r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBodyBytes))
	if err := dec.Decode(dst); err != nil || !errors.Is(dec.Decode(&struct{}{}), io.EOF) {
		return errInvalidBody
	}
	return nil
}

func decodeInput(w http.ResponseWriter, r *http.Request) (Input, error) {
	var body *domain.HelpServiceRequest
	if err := decodeBody(w, r, &body); err != nil || body == nil {
		return Input{}, errInvalidBody
	}
	return Input{Group: Group(body.Group), Content: Content{
		Title: body.Title, Eyebrow: body.Eyebrow, Description: body.Description, Tags: body.Tags, DetailHTML: body.DetailHTML,
	}}, nil
}

func renderAdmin(w http.ResponseWriter, r *http.Request, status int, s *HelpService) {
	render.Status(r, status)
	render.JSON(w, r, domain.Response[domain.AdminHelpService]{Data: toAdmin(s)})
}

func renderAdminList(w http.ResponseWriter, r *http.Request, list []*HelpService) {
	items := make([]domain.AdminHelpService, 0, len(list))
	for _, s := range list {
		items = append(items, toAdmin(s))
	}
	render.Status(r, http.StatusOK)
	render.JSON(w, r, domain.Response[[]domain.AdminHelpService]{Data: items})
}

func toAdmin(s *HelpService) domain.AdminHelpService {
	return domain.AdminHelpService{
		ID:           strconv.Itoa(s.ID),
		AuthorID:     s.AuthorID,
		Status:       string(translation.StatusOf(s.PublishedAt)),
		Position:     s.Position,
		Group:        string(s.Group),
		Title:        s.Title,
		Eyebrow:      s.Eyebrow,
		Description:  s.Description,
		Tags:         nonNil(s.Tags),
		DetailHTML:   s.DetailHTML,
		PublishedAt:  formatOptionalTime(s.PublishedAt),
		CreatedAt:    formatTime(s.CreatedAt),
		UpdatedAt:    formatTime(s.UpdatedAt),
		Translations: domain.AdminHelpServiceTranslations{En: toAdminTranslation(s, translation.English)},
	}
}

// toAdminTranslation always returns the same shape: a missing translation
// has empty texts and null times.
func toAdminTranslation(s *HelpService, lang translation.Language) domain.AdminHelpServiceTranslation {
	tr := s.Translations[lang]
	if tr == nil {
		return domain.AdminHelpServiceTranslation{Status: string(translation.StatusMissing), Tags: []string{}}
	}
	return domain.AdminHelpServiceTranslation{
		Status:      string(translation.StatusOf(tr.PublishedAt)),
		IsOutdated:  translation.IsOutdated(tr.SourceHash, SourceHash(s.Content)),
		Title:       tr.Title,
		Eyebrow:     tr.Eyebrow,
		Description: tr.Description,
		Tags:        nonNil(tr.Tags),
		DetailHTML:  tr.DetailHTML,
		PublishedAt: formatOptionalTime(tr.PublishedAt),
		CreatedAt:   formatOptionalTime(&tr.CreatedAt),
		UpdatedAt:   formatOptionalTime(&tr.UpdatedAt),
	}
}

// nonNil makes JSON render [] instead of null.
func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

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

// parseID parses the {id} path parameter. IDs are positive INT columns, so
// anything outside 1..MaxInt32 cannot exist.
func parseID(w http.ResponseWriter, r *http.Request) (int, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 32)
	if err != nil || id < 1 {
		renderMessage(w, r, http.StatusBadRequest, "Invalid service ID.")
		return 0, false
	}
	return int(id), true
}

// renderServiceError maps errors to responses. Unknown errors are logged and
// reported as a generic 500, so database details never reach the client.
func renderServiceError(w http.ResponseWriter, r *http.Request, err error, logMessage string) {
	var validationErr *ValidationError
	switch {
	case errors.As(err, &validationErr):
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, domain.ValidationErrorResponse{Message: "Validation failed.", Errors: validationErr.Errors})
	case errors.Is(err, errInvalidBody):
		renderMessage(w, r, http.StatusBadRequest, "Invalid request body.")
	case errors.Is(err, translation.ErrUnsupportedLanguage):
		renderMessage(w, r, http.StatusBadRequest, translation.MsgUnsupportedLanguage)
	case errors.Is(err, ErrNotFound):
		renderMessage(w, r, http.StatusNotFound, "Service not found.")
	case errors.Is(err, ErrAlreadyPublished):
		renderMessage(w, r, http.StatusConflict, "Service is already published.")
	case errors.Is(err, ErrNotPublished):
		renderMessage(w, r, http.StatusConflict, "Service is not published.")
	case errors.Is(err, ErrOrderChanged):
		renderMessage(w, r, http.StatusConflict, "Service list changed; reload and try again.")
	case errors.Is(err, translation.ErrNotFound):
		renderMessage(w, r, http.StatusNotFound, translation.MsgNotFound)
	case errors.Is(err, translation.ErrAlreadyPublished):
		renderMessage(w, r, http.StatusConflict, translation.MsgAlreadyPublished)
	case errors.Is(err, translation.ErrNotPublished):
		renderMessage(w, r, http.StatusConflict, translation.MsgNotPublished)
	default:
		slog.With("service", "services").With("error", err).Error(logMessage)
		renderMessage(w, r, http.StatusInternalServerError, "Internal server error.")
	}
}

func renderMessage(w http.ResponseWriter, r *http.Request, status int, message string) {
	render.Status(r, status)
	render.JSON(w, r, domain.ErrorResponse{Message: message})
}
