package articles

import (
	"errors"
	"io"
	"net/http"

	"github.com/go-chi/render"

	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/images"
)

const (
	coverFormField = "file"
	// maxMultipartOverhead allows for the boundaries and part headers
	// around a file of images.MaxUploadBytes.
	maxMultipartOverhead = 64 << 10
)

var errUploadTooLarge = errors.New("upload is too large")

// UploadCover replaces the cover image of an article.
//
//	@Summary		Upload article cover image (admin)
//	@Description	Accepts one JPEG, PNG or WebP image (detected from the file bytes, not the name or declared type) of at most 10 MiB and 8000×8000 pixels in the multipart field "file". Stores freshly encoded 16:10 JPEG variants without source metadata under new URLs and replaces any previous cover. A published article must already have a non-blank cover_image_alt. Returns the article with the detail cover_image_url.
//	@Tags			admin-articles
//	@Accept			multipart/form-data
//	@Produce		json
//	@Param			X-Requested-With	header		string								true	"Any non-empty value (CSRF protection)"
//	@Param			id					path		integer								true	"Article ID"
//	@Param			file				formData	file								true	"Cover image (JPEG, PNG or WebP, max 10 MiB, max 8000×8000 px)"
//	@Success		200					{object}	domain.Response[domain.AdminArticle]	"Cover image uploaded"
//	@Failure		400					{object}	domain.ValidationErrorResponse		"Invalid article ID, invalid or too large image, or missing alt text on a published article"
//	@Failure		401					{object}	domain.ErrorResponse				"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse				"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse				"Article not found"
//	@Failure		500					{object}	domain.ErrorResponse				"Internal server error"
//	@Failure		503					{object}	domain.ErrorResponse				"Image storage unavailable"
//	@Router			/v1/admin/articles/{id}/cover [put]
//	@Security		CookieAuth
func (h *Handlers) UploadCover(w http.ResponseWriter, r *http.Request) {
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	id, ok := parseID(w, r)
	if !ok {
		return
	}

	src, err := readCoverUpload(w, r)
	if err != nil {
		renderValidationErrors(w, r, []domain.ValidationError{{Field: coverFormField, Message: uploadErrorMessage(err)}})
		return
	}

	a, err := h.service.SetCover(r.Context(), actorID, id, src)
	if err != nil {
		h.renderServiceError(w, r, err, "failed to upload article cover")
		return
	}

	h.renderAdminArticle(w, r, http.StatusOK, a)
}

// RemoveCover removes the cover image of an article.
//
//	@Summary		Remove article cover image (admin)
//	@Description	Removes the cover image; both cover fields become null. Removing a missing cover is a no-op. The stored objects are deleted after the change is committed.
//	@Tags			admin-articles
//	@Produce		json
//	@Param			X-Requested-With	header		string								true	"Any non-empty value (CSRF protection)"
//	@Param			id					path		integer								true	"Article ID"
//	@Success		200					{object}	domain.Response[domain.AdminArticle]	"Cover image removed"
//	@Failure		400					{object}	domain.ErrorResponse				"Invalid article ID"
//	@Failure		401					{object}	domain.ErrorResponse				"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse				"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse				"Article not found"
//	@Failure		500					{object}	domain.ErrorResponse				"Internal server error"
//	@Failure		503					{object}	domain.ErrorResponse				"Image storage unavailable"
//	@Router			/v1/admin/articles/{id}/cover [delete]
//	@Security		CookieAuth
func (h *Handlers) RemoveCover(w http.ResponseWriter, r *http.Request) {
	h.transition(w, r, h.service.RemoveCover, "failed to remove article cover")
}

// readCoverUpload streams the multipart body and returns the bytes of the
// first "file" part. The body is capped, and the part is read up to one byte
// past images.MaxUploadBytes, so an oversized file is detected without ever
// buffering more than that.
func readCoverUpload(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	r.Body = http.MaxBytesReader(w, r.Body, images.MaxUploadBytes+maxMultipartOverhead)
	mr, err := r.MultipartReader()
	if err != nil {
		return nil, err
	}
	for {
		part, err := mr.NextPart()
		if err != nil {
			return nil, uploadReadError(err)
		}
		if part.FormName() != coverFormField {
			continue
		}
		data, err := io.ReadAll(io.LimitReader(part, images.MaxUploadBytes+1))
		if err != nil {
			return nil, uploadReadError(err)
		}
		if len(data) > images.MaxUploadBytes {
			return nil, errUploadTooLarge
		}
		if len(data) == 0 {
			return nil, io.EOF
		}
		return data, nil
	}
}

func uploadReadError(err error) error {
	var maxBytesErr *http.MaxBytesError
	if errors.As(err, &maxBytesErr) {
		return errUploadTooLarge
	}
	return err
}

func uploadErrorMessage(err error) string {
	if errors.Is(err, errUploadTooLarge) {
		return "File must not exceed 10 MiB."
	}
	return "A JPEG, PNG or WebP image is required in the \"file\" field."
}

// renderCoverError maps cover-specific service errors; it reports false for
// errors it does not handle.
func renderCoverError(w http.ResponseWriter, r *http.Request, err error) bool {
	var message string
	switch {
	case errors.Is(err, images.ErrUnsupportedImage):
		message = "File must be a JPEG, PNG or WebP image."
	case errors.Is(err, images.ErrImageDimensions):
		message = "Image must be at most 8000×8000 pixels."
	case errors.Is(err, images.ErrImageTooLarge):
		message = "File must not exceed 10 MiB."
	case errors.Is(err, ErrStorageUnavailable):
		render.Status(r, http.StatusServiceUnavailable)
		render.JSON(w, r, domain.ErrorResponse{Message: "Image storage is temporarily unavailable."})
		return true
	default:
		return false
	}
	renderValidationErrors(w, r, []domain.ValidationError{{Field: coverFormField, Message: message}})
	return true
}
