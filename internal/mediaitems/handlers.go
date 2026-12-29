package mediaitems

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

// ListPublished returns the items the website shows.
//
//	@Summary		List published media items
//	@Description	Returns links to articles, interviews and reports about Persefona in other media, newest first by the date of the medium; an empty result is an empty array. The title is the one of the medium, word for word. Every url is a public https address; it leads to another website.
//	@Tags			media
//	@Produce		json
//	@Success		200	{object}	domain.Response[[]domain.MediaItem]	"Items retrieved"
//	@Failure		500	{object}	domain.ErrorResponse				"Internal server error"
//	@Router			/v1/media [get]
func (h *Handlers) ListPublished(w http.ResponseWriter, r *http.Request) {
	list, err := h.service.ListPublished(r.Context())
	if err != nil {
		renderServiceError(w, r, err, "failed to list published media items")
		return
	}
	items := make([]domain.MediaItem, 0, len(list))
	for _, i := range list {
		items = append(items, domain.MediaItem{ID: strconv.Itoa(i.ID), Outlet: i.Outlet, Title: i.Title, Date: i.Date, Kind: i.Kind, URL: i.URL})
	}
	render.Status(r, http.StatusOK)
	render.JSON(w, r, domain.Response[[]domain.MediaItem]{Data: items})
}

// List returns every item for staff.
//
//	@Summary		List media items (admin)
//	@Description	Returns the drafts and published items, newest first by the date of the medium.
//	@Tags			admin-media
//	@Produce		json
//	@Success		200	{object}	domain.Response[[]domain.AdminMediaItem]	"Items retrieved"
//	@Failure		401	{object}	domain.ErrorResponse						"Unauthorized"
//	@Failure		500	{object}	domain.ErrorResponse						"Internal server error"
//	@Router			/v1/admin/media [get]
//	@Security		CookieAuth
func (h *Handlers) List(w http.ResponseWriter, r *http.Request) {
	list, err := h.service.List(r.Context())
	if err != nil {
		renderServiceError(w, r, err, "failed to list media items")
		return
	}
	items := make([]domain.AdminMediaItem, 0, len(list))
	for _, i := range list {
		items = append(items, toAdmin(i))
	}
	render.Status(r, http.StatusOK)
	render.JSON(w, r, domain.Response[[]domain.AdminMediaItem]{Data: items})
}

// Get returns one item for staff.
//
//	@Summary		Get media item (admin)
//	@Tags			admin-media
//	@Produce		json
//	@Param			id	path		integer										true	"Item ID"
//	@Success		200	{object}	domain.Response[domain.AdminMediaItem]	"Item retrieved"
//	@Failure		400	{object}	domain.ErrorResponse						"Invalid item ID"
//	@Failure		401	{object}	domain.ErrorResponse						"Unauthorized"
//	@Failure		404	{object}	domain.ErrorResponse						"Item not found"
//	@Failure		500	{object}	domain.ErrorResponse						"Internal server error"
//	@Router			/v1/admin/media/{id} [get]
//	@Security		CookieAuth
func (h *Handlers) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	item, err := h.service.GetByID(r.Context(), id)
	if err != nil {
		renderServiceError(w, r, err, "failed to get media item")
		return
	}
	renderAdmin(w, r, http.StatusOK, item)
}

// Create stores a new draft.
//
//	@Summary		Create media item draft (admin)
//	@Description	Creates a draft. Every field is required. outlet (at most 60 characters, written as the medium writes itself, e.g. MF DNES), title (200, word for word as the medium published it) and kind (30) are plain text; date is the day the medium published it, from 2005 to today; url is an https address (at most 2000 characters) with a domain name, without a user name, port or IP address. The API does not open the address. An address already in the list is refused.
//	@Tags			admin-media
//	@Produce		json
//	@Param			X-Requested-With	header		string										true	"Any non-empty value (CSRF protection)"
//	@Param			request				body		domain.MediaItemRequest				true	"Item"
//	@Success		201					{object}	domain.Response[domain.AdminMediaItem]	"Draft created"
//	@Failure		400					{object}	domain.ValidationErrorResponse				"Invalid request body or field values"
//	@Failure		401					{object}	domain.ErrorResponse						"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse						"Missing X-Requested-With header"
//	@Failure		500					{object}	domain.ErrorResponse						"Internal server error"
//	@Router			/v1/admin/media [post]
//	@Security		CookieAuth
func (h *Handlers) Create(w http.ResponseWriter, r *http.Request) {
	const logMessage = "failed to create media item"
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	in, err := decodeInput(w, r)
	if err != nil {
		renderServiceError(w, r, err, logMessage)
		return
	}
	item, err := h.service.Create(r.Context(), actorID, in)
	if err != nil {
		renderServiceError(w, r, err, logMessage)
		return
	}
	renderAdmin(w, r, http.StatusCreated, item)
}

// Update replaces the content of an item.
//
//	@Summary		Update media item (admin)
//	@Description	Replaces every field of a draft or published item, with the rules of creating. A published item must stay without the marker [PRACOVNÍ TEXT] or [WORKING DRAFT]. Saving unchanged content changes nothing.
//	@Tags			admin-media
//	@Produce		json
//	@Param			X-Requested-With	header		string										true	"Any non-empty value (CSRF protection)"
//	@Param			id					path		integer										true	"Item ID"
//	@Param			request				body		domain.MediaItemRequest				true	"Item"
//	@Success		200					{object}	domain.Response[domain.AdminMediaItem]	"Item updated"
//	@Failure		400					{object}	domain.ValidationErrorResponse				"Invalid item ID, request body or field values"
//	@Failure		401					{object}	domain.ErrorResponse						"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse						"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse						"Item not found"
//	@Failure		500					{object}	domain.ErrorResponse						"Internal server error"
//	@Router			/v1/admin/media/{id} [put]
//	@Security		CookieAuth
func (h *Handlers) Update(w http.ResponseWriter, r *http.Request) {
	h.change(w, r, func(ctx context.Context, actorID, id int) (*Item, error) {
		in, err := decodeInput(w, r)
		if err != nil {
			return nil, err
		}
		return h.service.Update(ctx, actorID, id, in)
	}, "failed to update media item")
}

// Publish makes a draft public.
//
//	@Summary		Publish media item (admin)
//	@Description	Refuses an item with the marker [PRACOVNÍ TEXT] or [WORKING DRAFT] in the outlet, title or kind.
//	@Tags			admin-media
//	@Produce		json
//	@Param			X-Requested-With	header		string										true	"Any non-empty value (CSRF protection)"
//	@Param			id					path		integer										true	"Item ID"
//	@Success		200					{object}	domain.Response[domain.AdminMediaItem]	"Item published"
//	@Failure		400					{object}	domain.ValidationErrorResponse				"Invalid item ID or working text marker"
//	@Failure		401					{object}	domain.ErrorResponse						"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse						"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse						"Item not found"
//	@Failure		409					{object}	domain.ErrorResponse						"Item is already published"
//	@Failure		500					{object}	domain.ErrorResponse						"Internal server error"
//	@Router			/v1/admin/media/{id}/publish [post]
//	@Security		CookieAuth
func (h *Handlers) Publish(w http.ResponseWriter, r *http.Request) {
	h.change(w, r, h.service.Publish, "failed to publish media item")
}

// Unpublish turns a published item back into a draft.
//
//	@Summary		Unpublish media item (admin)
//	@Description	Turns a published item back into a draft.
//	@Tags			admin-media
//	@Produce		json
//	@Param			X-Requested-With	header		string										true	"Any non-empty value (CSRF protection)"
//	@Param			id					path		integer										true	"Item ID"
//	@Success		200					{object}	domain.Response[domain.AdminMediaItem]	"Item unpublished"
//	@Failure		400					{object}	domain.ErrorResponse						"Invalid item ID"
//	@Failure		401					{object}	domain.ErrorResponse						"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse						"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse						"Item not found"
//	@Failure		409					{object}	domain.ErrorResponse						"Item is not published"
//	@Failure		500					{object}	domain.ErrorResponse						"Internal server error"
//	@Router			/v1/admin/media/{id}/unpublish [post]
//	@Security		CookieAuth
func (h *Handlers) Unpublish(w http.ResponseWriter, r *http.Request) {
	h.change(w, r, h.service.Unpublish, "failed to unpublish media item")
}

// Delete soft-deletes an item.
//
//	@Summary		Delete media item (admin)
//	@Description	Soft-deletes a draft or published item and frees its address.
//	@Tags			admin-media
//	@Param			X-Requested-With	header	string	true	"Any non-empty value (CSRF protection)"
//	@Param			id					path	integer	true	"Item ID"
//	@Success		204					"Item deleted"
//	@Failure		400					{object}	domain.ErrorResponse	"Invalid item ID"
//	@Failure		401					{object}	domain.ErrorResponse	"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse	"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse	"Item not found"
//	@Failure		500					{object}	domain.ErrorResponse	"Internal server error"
//	@Router			/v1/admin/media/{id} [delete]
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
		renderServiceError(w, r, err, "failed to delete media item")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// change runs fn for the authenticated staff member and the item in the
// path and answers with the item.
func (h *Handlers) change(w http.ResponseWriter, r *http.Request, fn func(ctx context.Context, actorID, id int) (*Item, error), logMessage string) {
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	item, err := fn(r.Context(), actorID, id)
	if err != nil {
		renderServiceError(w, r, err, logMessage)
		return
	}
	renderAdmin(w, r, http.StatusOK, item)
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

func decodeInput(w http.ResponseWriter, r *http.Request) (Content, error) {
	var body *domain.MediaItemRequest
	if err := decodeBody(w, r, &body); err != nil || body == nil {
		return Content{}, errInvalidBody
	}
	return Content{Outlet: body.Outlet, Title: body.Title, Date: body.Date, Kind: body.Kind, URL: body.URL}, nil
}

func renderAdmin(w http.ResponseWriter, r *http.Request, status int, item *Item) {
	render.Status(r, status)
	render.JSON(w, r, domain.Response[domain.AdminMediaItem]{Data: toAdmin(item)})
}

func toAdmin(i *Item) domain.AdminMediaItem {
	out := domain.AdminMediaItem{
		ID:        strconv.Itoa(i.ID),
		Status:    string(translation.StatusOf(i.PublishedAt)),
		Outlet:    i.Outlet,
		Title:     i.Title,
		Date:      i.Date,
		Kind:      i.Kind,
		URL:       i.URL,
		CreatedAt: formatTime(i.CreatedAt),
		UpdatedAt: formatTime(i.UpdatedAt),
	}
	if i.PublishedAt != nil {
		published := formatTime(*i.PublishedAt)
		out.PublishedAt = &published
	}
	return out
}

func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339)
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
		renderMessage(w, r, http.StatusBadRequest, "Invalid item ID.")
		return 0, false
	}
	return int(id), true
}

// renderServiceError maps errors to responses. Unknown errors are logged and
// reported as a generic 500.
func renderServiceError(w http.ResponseWriter, r *http.Request, err error, logMessage string) {
	var validationErr *ValidationError
	switch {
	case errors.As(err, &validationErr):
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, domain.ValidationErrorResponse{Message: "Validation failed.", Errors: validationErr.Errors})
	case errors.Is(err, errInvalidBody):
		renderMessage(w, r, http.StatusBadRequest, "Invalid request body.")
	case errors.Is(err, ErrNotFound):
		renderMessage(w, r, http.StatusNotFound, "Item not found.")
	case errors.Is(err, ErrAlreadyPublished):
		renderMessage(w, r, http.StatusConflict, "Item is already published.")
	case errors.Is(err, ErrNotPublished):
		renderMessage(w, r, http.StatusConflict, "Item is not published.")
	default:
		slog.With("service", "mediaitems").With("error", err).Error(logMessage)
		renderMessage(w, r, http.StatusInternalServerError, "Internal server error.")
	}
}

func renderMessage(w http.ResponseWriter, r *http.Request, status int, message string) {
	render.Status(r, status)
	render.JSON(w, r, domain.ErrorResponse{Message: message})
}
