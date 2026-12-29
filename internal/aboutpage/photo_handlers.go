package aboutpage

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/images"
)

const (
	photoFormField = "file"
	altFormField   = "alt"
	// maxMultipartOverhead allows for the boundaries and part headers around
	// a file of images.MaxUploadBytes and the alt field.
	maxMultipartOverhead = 64 << 10
	// maxAltFieldBytes reads at most this much of the alt part; four bytes
	// per character cover maxPhotoAltLength, so a longer value is still
	// reported by the length check rather than cut.
	maxAltFieldBytes = 4*maxPhotoAltLength + 1
)

var errUploadTooLarge = errors.New("upload is too large")

// UploadPhoto replaces the photo of the page.
//
//	@Summary		Upload about page photo (admin)
//	@Description	Accepts one JPEG, PNG or WebP image (detected from the file bytes, not the name or declared type) of at most 10 MiB and 8000×8000 pixels in the multipart field "file", and optionally its alt text (at most 300 characters) in the field "alt". The photo needs a non-blank alt text: the one sent or the one stored before; otherwise 400 on photo_alt. It must not contain the marker [PRACOVNÍ TEXT] or [WORKING DRAFT]. Stores freshly encoded JPEG variants without source metadata and without cropping (md up to 960 px and lg up to 1920 px wide, aspect ratio kept, never enlarged) under new URLs and replaces any previous photo. The alt text of every translation is cleared, because it described the previous photo.
//	@Tags			admin-about-page
//	@Accept			multipart/form-data
//	@Produce		json
//	@Param			X-Requested-With	header		string									true	"Any non-empty value (CSRF protection)"
//	@Param			file				formData	file									true	"Photo (JPEG, PNG or WebP, max 10 MiB, max 8000×8000 px)"
//	@Param			alt					formData	string									false	"Alt text of the photo (max 300 characters)"
//	@Success		200					{object}	domain.Response[domain.AdminAboutPage]	"Photo uploaded"
//	@Failure		400					{object}	domain.ValidationErrorResponse			"Invalid or too large image, or missing alt text"
//	@Failure		401					{object}	domain.ErrorResponse					"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse					"Missing X-Requested-With header"
//	@Failure		500					{object}	domain.ErrorResponse					"Internal server error"
//	@Failure		503					{object}	domain.ErrorResponse					"Image storage unavailable"
//	@Router			/v1/admin/about-page/image [put]
//	@Security		CookieAuth
func (h *Handlers) UploadPhoto(w http.ResponseWriter, r *http.Request) {
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}

	src, alt, err := readPhotoUpload(w, r)
	if err != nil {
		renderValidationErrors(w, r, []domain.ValidationError{{Field: photoFormField, Message: uploadErrorMessage(err)}})
		return
	}

	p, err := h.service.SetPhoto(r.Context(), actorID, src, alt)
	if err != nil {
		renderServiceError(w, r, err, "failed to upload about page photo")
		return
	}
	h.renderAdmin(w, r, p)
}

// RemovePhoto removes the photo of the page.
//
//	@Summary		Remove about page photo (admin)
//	@Description	Removes the photo; photo_url and photo_url_large become null and the stored photo_alt is kept. Removing a missing photo is a no-op. The stored objects are deleted after the change is committed.
//	@Tags			admin-about-page
//	@Produce		json
//	@Param			X-Requested-With	header		string									true	"Any non-empty value (CSRF protection)"
//	@Success		200					{object}	domain.Response[domain.AdminAboutPage]	"Photo removed"
//	@Failure		401					{object}	domain.ErrorResponse					"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse					"Missing X-Requested-With header"
//	@Failure		500					{object}	domain.ErrorResponse					"Internal server error"
//	@Failure		503					{object}	domain.ErrorResponse					"Image storage unavailable"
//	@Router			/v1/admin/about-page/image [delete]
//	@Security		CookieAuth
func (h *Handlers) RemovePhoto(w http.ResponseWriter, r *http.Request) {
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	p, err := h.service.RemovePhoto(r.Context(), actorID)
	if err != nil {
		renderServiceError(w, r, err, "failed to remove about page photo")
		return
	}
	h.renderAdmin(w, r, p)
}

// readPhotoUpload streams the multipart body and returns the bytes of the
// first "file" part and the first "alt" part (nil when absent), in any
// order. The body is capped and the file part is read up to one byte past
// images.MaxUploadBytes, so an oversized file is detected without ever
// buffering more than that.
func readPhotoUpload(w http.ResponseWriter, r *http.Request) ([]byte, *string, error) {
	r.Body = http.MaxBytesReader(w, r.Body, images.MaxUploadBytes+maxMultipartOverhead)
	mr, err := r.MultipartReader()
	if err != nil {
		return nil, nil, err
	}
	var data []byte
	var alt *string
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, nil, uploadReadError(err)
		}
		switch part.FormName() {
		case photoFormField:
			if data != nil {
				continue
			}
			b, err := io.ReadAll(io.LimitReader(part, images.MaxUploadBytes+1))
			if err != nil {
				return nil, nil, uploadReadError(err)
			}
			if len(b) > images.MaxUploadBytes {
				return nil, nil, errUploadTooLarge
			}
			data = b
		case altFormField:
			if alt != nil {
				continue
			}
			b, err := io.ReadAll(io.LimitReader(part, maxAltFieldBytes))
			if err != nil {
				return nil, nil, uploadReadError(err)
			}
			s := strings.ToValidUTF8(string(b), "")
			alt = &s
		}
	}
	if len(data) == 0 {
		return nil, nil, io.EOF
	}
	return data, alt, nil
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

// renderPhotoError maps photo-specific service errors; it reports false for
// errors it does not handle. Messages match the article cover upload.
func renderPhotoError(w http.ResponseWriter, r *http.Request, err error) bool {
	var message string
	switch {
	case errors.Is(err, images.ErrUnsupportedImage):
		message = "File must be a JPEG, PNG or WebP image."
	case errors.Is(err, images.ErrImageDimensions):
		message = "Image must be at most 8000×8000 pixels."
	case errors.Is(err, images.ErrImageTooLarge):
		message = "File must not exceed 10 MiB."
	case errors.Is(err, ErrStorageUnavailable):
		renderMessage(w, r, http.StatusServiceUnavailable, "Image storage is temporarily unavailable.")
		return true
	default:
		return false
	}
	renderValidationErrors(w, r, []domain.ValidationError{{Field: photoFormField, Message: message}})
	return true
}
