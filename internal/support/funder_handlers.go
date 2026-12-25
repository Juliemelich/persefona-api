package support

import (
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/go-chi/render"

	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/images"
)

const (
	invalidFunderID = "Invalid funder ID."
	logoFormField   = "file"
	// maxLogoMultipartOverhead allows for the boundaries and part headers
	// around a file of images.MaxLogoUploadBytes.
	maxLogoMultipartOverhead = 64 << 10
)

var errLogoTooLarge = errors.New("logo upload is too large")

// ListFunders returns every non-deleted funder.
//
//	@Summary		List funders (admin)
//	@Description	Returns every non-deleted funder by name, without paging, with the number of its non-deleted projects.
//	@Tags			admin-support
//	@Produce		json
//	@Success		200	{object}	domain.Response[[]domain.AdminFunder]	"Funders retrieved"
//	@Failure		401	{object}	domain.ErrorResponse					"Unauthorized"
//	@Failure		500	{object}	domain.ErrorResponse					"Internal server error"
//	@Router			/v1/admin/funders [get]
//	@Security		CookieAuth
func (h *Handlers) ListFunders(w http.ResponseWriter, r *http.Request) {
	list, err := h.service.ListFunders(r.Context())
	if err != nil {
		renderInternalError(w, r, err, "failed to list funders")
		return
	}
	out := make([]domain.AdminFunder, 0, len(list))
	for _, f := range list {
		item, err := h.toAdminFunder(f)
		if err != nil {
			renderInternalError(w, r, err, "failed to build funder logo URL")
			return
		}
		out = append(out, item)
	}
	render.Status(r, http.StatusOK)
	render.JSON(w, r, domain.Response[[]domain.AdminFunder]{Data: out})
}

// GetFunder returns a non-deleted funder.
//
//	@Summary		Get funder (admin)
//	@Description	Returns a non-deleted funder. Missing and deleted funders are not found.
//	@Tags			admin-support
//	@Produce		json
//	@Param			id	path		integer								true	"Funder ID"
//	@Success		200	{object}	domain.Response[domain.AdminFunder]	"Funder retrieved"
//	@Failure		400	{object}	domain.ErrorResponse				"Invalid funder ID"
//	@Failure		401	{object}	domain.ErrorResponse				"Unauthorized"
//	@Failure		404	{object}	domain.ErrorResponse				"Funder not found"
//	@Failure		500	{object}	domain.ErrorResponse				"Internal server error"
//	@Router			/v1/admin/funders/{id} [get]
//	@Security		CookieAuth
func (h *Handlers) GetFunder(w http.ResponseWriter, r *http.Request) {
	id, ok := parsePathID(w, r, invalidFunderID)
	if !ok {
		return
	}
	f, err := h.service.GetFunder(r.Context(), id)
	if err != nil {
		renderServiceError(w, r, err, "failed to get funder")
		return
	}
	h.renderFunder(w, r, http.StatusOK, f)
}

// CreateFunder stores a new funder.
//
//	@Summary		Create funder (admin)
//	@Description	Creates a funder without a logo. name is required, at most 200 characters and unique among non-deleted funders, ignoring case. logo_alt (at most 300 characters) is only for a logo that says more than the name. The logo is uploaded with PUT /v1/admin/funders/{id}/logo.
//	@Tags			admin-support
//	@Produce		json
//	@Param			X-Requested-With	header		string								true	"Any non-empty value (CSRF protection)"
//	@Param			request				body		domain.FunderRequest				true	"Funder"
//	@Success		201					{object}	domain.Response[domain.AdminFunder]	"Funder created"
//	@Failure		400					{object}	domain.ValidationErrorResponse		"Invalid request body or fields, or name already taken"
//	@Failure		401					{object}	domain.ErrorResponse				"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse				"Missing X-Requested-With header"
//	@Failure		500					{object}	domain.ErrorResponse				"Internal server error"
//	@Router			/v1/admin/funders [post]
//	@Security		CookieAuth
func (h *Handlers) CreateFunder(w http.ResponseWriter, r *http.Request) {
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	body := domain.FunderRequest{}
	nulls, ok := decodeObject(w, r, &body, "name")
	if !ok {
		return
	}
	in, err := ParseFunderRequest(body, nulls, true)
	if err != nil {
		renderServiceError(w, r, err, "")
		return
	}
	f, err := h.service.CreateFunder(r.Context(), actorID, in)
	if err != nil {
		renderServiceError(w, r, err, "failed to create funder")
		return
	}
	h.renderFunder(w, r, http.StatusCreated, f)
}

// UpdateFunder changes a funder.
//
//	@Summary		Update funder (admin)
//	@Description	Changes only the fields present in the body. name must not be null; null or an empty logo_alt clears it. The new name must be free among non-deleted funders, ignoring case.
//	@Tags			admin-support
//	@Produce		json
//	@Param			X-Requested-With	header		string								true	"Any non-empty value (CSRF protection)"
//	@Param			id					path		integer								true	"Funder ID"
//	@Param			request				body		domain.FunderRequest				true	"Changed fields"
//	@Success		200					{object}	domain.Response[domain.AdminFunder]	"Funder updated"
//	@Failure		400					{object}	domain.ValidationErrorResponse		"Invalid ID, request body or fields, or name already taken"
//	@Failure		401					{object}	domain.ErrorResponse				"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse				"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse				"Funder not found"
//	@Failure		500					{object}	domain.ErrorResponse				"Internal server error"
//	@Router			/v1/admin/funders/{id} [patch]
//	@Security		CookieAuth
func (h *Handlers) UpdateFunder(w http.ResponseWriter, r *http.Request) {
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	id, ok := parsePathID(w, r, invalidFunderID)
	if !ok {
		return
	}
	body := domain.FunderRequest{}
	nulls, ok := decodeObject(w, r, &body, "name")
	if !ok {
		return
	}
	in, err := ParseFunderRequest(body, nulls, false)
	if err != nil {
		renderServiceError(w, r, err, "")
		return
	}
	f, err := h.service.UpdateFunder(r.Context(), actorID, id, in)
	if err != nil {
		renderServiceError(w, r, err, "failed to update funder")
		return
	}
	h.renderFunder(w, r, http.StatusOK, f)
}

// DeleteFunder soft-deletes a funder without projects.
//
//	@Summary		Delete funder (admin)
//	@Description	Soft-deletes a funder that has no non-deleted projects; otherwise 409. Its name becomes free and its logo is deleted after the change is committed.
//	@Tags			admin-support
//	@Param			X-Requested-With	header	string	true	"Any non-empty value (CSRF protection)"
//	@Param			id					path	integer	true	"Funder ID"
//	@Success		204					"Funder deleted"
//	@Failure		400					{object}	domain.ErrorResponse	"Invalid funder ID"
//	@Failure		401					{object}	domain.ErrorResponse	"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse	"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse	"Funder not found"
//	@Failure		409					{object}	domain.ErrorResponse	"Funder is used by projects"
//	@Failure		500					{object}	domain.ErrorResponse	"Internal server error"
//	@Router			/v1/admin/funders/{id} [delete]
//	@Security		CookieAuth
func (h *Handlers) DeleteFunder(w http.ResponseWriter, r *http.Request) {
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	id, ok := parsePathID(w, r, invalidFunderID)
	if !ok {
		return
	}
	if err := h.service.DeleteFunder(r.Context(), actorID, id); err != nil {
		renderServiceError(w, r, err, "failed to delete funder")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// UploadLogo replaces the logo of a funder.
//
//	@Summary		Upload funder logo (admin)
//	@Description	Accepts one PNG, WebP or JPEG image (detected from the file bytes, not the name or declared type) of at most 5 MiB and 8000×8000 pixels in the multipart field "file". SVG is not accepted. Stores a freshly encoded PNG with its transparency, without metadata and without cropping, scaled to fit within 760×384 px (never enlarged), under a new URL and replaces any previous logo.
//	@Tags			admin-support
//	@Accept			multipart/form-data
//	@Produce		json
//	@Param			X-Requested-With	header		string								true	"Any non-empty value (CSRF protection)"
//	@Param			id					path		integer								true	"Funder ID"
//	@Param			file				formData	file								true	"Logo (PNG, WebP or JPEG, max 5 MiB, max 8000×8000 px)"
//	@Success		200					{object}	domain.Response[domain.AdminFunder]	"Logo uploaded"
//	@Failure		400					{object}	domain.ValidationErrorResponse		"Invalid funder ID, or invalid, unsupported or too large image"
//	@Failure		401					{object}	domain.ErrorResponse				"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse				"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse				"Funder not found"
//	@Failure		500					{object}	domain.ErrorResponse				"Internal server error"
//	@Failure		503					{object}	domain.ErrorResponse				"Image storage unavailable"
//	@Router			/v1/admin/funders/{id}/logo [put]
//	@Security		CookieAuth
func (h *Handlers) UploadLogo(w http.ResponseWriter, r *http.Request) {
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	id, ok := parsePathID(w, r, invalidFunderID)
	if !ok {
		return
	}
	// Fail fast before reading up to 5 MiB of body.
	if err := h.service.CheckLogoUpload(r.Context(), id); err != nil {
		renderServiceError(w, r, err, "failed to check funder logo upload")
		return
	}
	src, err := readLogoUpload(w, r)
	if err != nil {
		renderValidationErrors(w, r, []domain.ValidationError{{Field: logoFormField, Message: logoUploadErrorMessage(err)}})
		return
	}
	f, err := h.service.SetLogo(r.Context(), actorID, id, src)
	if err != nil {
		if !renderLogoError(w, r, err) {
			renderServiceError(w, r, err, "failed to upload funder logo")
		}
		return
	}
	h.renderFunder(w, r, http.StatusOK, f)
}

// RemoveLogo removes the logo of a funder.
//
//	@Summary		Remove funder logo (admin)
//	@Description	Removes the logo; logo_url becomes null and logo_alt is kept. Removing a missing logo is a no-op. The stored object is deleted after the change is committed.
//	@Tags			admin-support
//	@Produce		json
//	@Param			X-Requested-With	header		string								true	"Any non-empty value (CSRF protection)"
//	@Param			id					path		integer								true	"Funder ID"
//	@Success		200					{object}	domain.Response[domain.AdminFunder]	"Logo removed"
//	@Failure		400					{object}	domain.ErrorResponse				"Invalid funder ID"
//	@Failure		401					{object}	domain.ErrorResponse				"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse				"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse				"Funder not found"
//	@Failure		500					{object}	domain.ErrorResponse				"Internal server error"
//	@Failure		503					{object}	domain.ErrorResponse				"Image storage unavailable"
//	@Router			/v1/admin/funders/{id}/logo [delete]
//	@Security		CookieAuth
func (h *Handlers) RemoveLogo(w http.ResponseWriter, r *http.Request) {
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	id, ok := parsePathID(w, r, invalidFunderID)
	if !ok {
		return
	}
	f, err := h.service.RemoveLogo(r.Context(), actorID, id)
	if err != nil {
		renderServiceError(w, r, err, "failed to remove funder logo")
		return
	}
	h.renderFunder(w, r, http.StatusOK, f)
}

// readLogoUpload streams the multipart body and returns the bytes of the
// first "file" part, read up to one byte past images.MaxLogoUploadBytes, so
// an oversized file is detected without buffering more than that.
func readLogoUpload(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	r.Body = http.MaxBytesReader(w, r.Body, images.MaxLogoUploadBytes+maxLogoMultipartOverhead)
	mr, err := r.MultipartReader()
	if err != nil {
		return nil, err
	}
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			return nil, io.EOF
		}
		if err != nil {
			return nil, logoReadError(err)
		}
		if part.FormName() != logoFormField {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(part, images.MaxLogoUploadBytes+1))
		if err != nil {
			return nil, logoReadError(err)
		}
		if len(b) > images.MaxLogoUploadBytes {
			return nil, errLogoTooLarge
		}
		if len(b) == 0 {
			return nil, io.EOF
		}
		return b, nil
	}
}

func logoReadError(err error) error {
	var maxBytesErr *http.MaxBytesError
	if errors.As(err, &maxBytesErr) {
		return errLogoTooLarge
	}
	return err
}

func logoUploadErrorMessage(err error) string {
	if errors.Is(err, errLogoTooLarge) {
		return "File must not exceed 5 MiB."
	}
	return "A PNG, WebP or JPEG image is required in the \"file\" field."
}

// renderLogoError maps image processing errors; it reports false for errors
// it does not handle.
func renderLogoError(w http.ResponseWriter, r *http.Request, err error) bool {
	var message string
	switch {
	case errors.Is(err, images.ErrUnsupportedImage):
		message = "File must be a PNG, WebP or JPEG image. Convert SVG to PNG."
	case errors.Is(err, images.ErrImageDimensions):
		message = "Image must be at most 8000×8000 pixels."
	case errors.Is(err, images.ErrImageTooLarge):
		message = "File must not exceed 5 MiB."
	default:
		return false
	}
	renderValidationErrors(w, r, []domain.ValidationError{{Field: logoFormField, Message: message}})
	return true
}

func (h *Handlers) renderFunder(w http.ResponseWriter, r *http.Request, status int, f *Funder) {
	out, err := h.toAdminFunder(f)
	if err != nil {
		renderInternalError(w, r, err, "failed to build funder logo URL")
		return
	}
	render.Status(r, status)
	render.JSON(w, r, domain.Response[domain.AdminFunder]{Data: out})
}

func (h *Handlers) toAdminFunder(f *Funder) (domain.AdminFunder, error) {
	url, err := h.logoURL(f.LogoKey)
	if err != nil {
		return domain.AdminFunder{}, err
	}
	return domain.AdminFunder{
		ID:           strconv.Itoa(f.ID),
		Name:         f.Name,
		LogoURL:      url,
		LogoAlt:      f.LogoAlt,
		ProjectCount: f.ProjectCount,
		CreatedAt:    formatTime(f.CreatedAt),
		UpdatedAt:    formatTime(f.UpdatedAt),
	}, nil
}
