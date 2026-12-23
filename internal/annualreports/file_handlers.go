package annualreports

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"

	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/files"
)

const (
	fileFormField = "file"
	// maxMultipartOverhead allows for the boundaries and part headers around
	// a file of files.MaxPDFBytes.
	maxMultipartOverhead = 64 << 10
)

// Upload messages. The admin translates each of them to Czech.
const (
	msgFileMissing     = `A PDF file is required in the "file" field.`
	msgFileTooLarge    = "The PDF must not exceed 30 MB."
	msgFileInvalid     = "The file is not a valid PDF."
	msgFileEncrypted   = "Encrypted or password-protected PDFs are not accepted."
	msgFileInterrupted = "The upload was interrupted. Try again."
)

var errNoFile = errors.New("no file part")

// UploadFile stores or replaces the PDF of a report.
//
//	@Summary		Upload annual report PDF (admin)
//	@Description	Accepts one PDF of at most 30 MiB in the multipart field "file". The file is streamed to a temporary file, never held in memory as a whole: it must start with %PDF-1.x or %PDF-2.x (checked from the bytes, not the name or declared type), have %%EOF and a valid startxref at its end and must not be encrypted. A valid file is stored under a new URL and replaces any previous file, also of a published report (the change is public at once). File errors are 400 on file. At most two uploads are processed at a time; further uploads wait.
//	@Tags			admin-annual-reports
//	@Accept			multipart/form-data
//	@Produce		json
//	@Param			X-Requested-With	header		string										true	"Any non-empty value (CSRF protection)"
//	@Param			id					path		integer										true	"Annual report ID"
//	@Param			file				formData	file										true	"PDF, max 30 MiB, not encrypted"
//	@Success		200					{object}	domain.Response[domain.AdminAnnualReport]	"File uploaded"
//	@Failure		400					{object}	domain.ValidationErrorResponse				"Invalid ID, missing, invalid, encrypted or too large PDF, or interrupted upload"
//	@Failure		401					{object}	domain.ErrorResponse						"Unauthorized"
//	@Failure		403					{object}	domain.ErrorResponse						"Missing X-Requested-With header"
//	@Failure		404					{object}	domain.ErrorResponse						"Annual report not found"
//	@Failure		500					{object}	domain.ErrorResponse						"Internal server error"
//	@Failure		503					{object}	domain.ErrorResponse						"File storage unavailable"
//	@Router			/v1/admin/annual-reports/{id}/file [put]
//	@Security		CookieAuth
func (h *Handlers) UploadFile(w http.ResponseWriter, r *http.Request) {
	actorID, ok := requireStaff(w, r)
	if !ok {
		return
	}
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	// Cheap checks before the body is read.
	if err := h.service.CheckUpload(r.Context(), id); err != nil {
		renderServiceError(w, r, err, "failed to check annual report upload")
		return
	}

	release, err := files.AcquirePDFUploadSlot(r.Context())
	if err != nil {
		renderMessage(w, r, http.StatusServiceUnavailable, "Too many uploads in progress. Try again later.")
		return
	}
	defer release()

	pdf, err := h.readPDFUpload(w, r)
	if err != nil {
		h.renderUploadError(w, r, err)
		return
	}
	defer func() {
		if err := pdf.Close(); err != nil {
			slog.With("service", "annualreports").With("error", err).Error("failed to remove temporary upload file")
		}
	}()

	report, err := h.service.SetFile(r.Context(), actorID, id, pdf)
	if err != nil {
		renderServiceError(w, r, err, "failed to store annual report file")
		return
	}
	h.renderAdmin(w, r, http.StatusOK, report)
}

// readPDFUpload streams the first "file" part of the multipart body into a
// checked temporary PDF. Other parts are skipped. The body is capped, so a
// client cannot send more than the limit plus the multipart overhead.
func (h *Handlers) readPDFUpload(w http.ResponseWriter, r *http.Request) (*files.TempPDF, error) {
	r.Body = http.MaxBytesReader(w, r.Body, files.MaxPDFBytes+maxMultipartOverhead)
	mr, err := r.MultipartReader()
	if err != nil {
		return nil, errNoFile
	}
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			return nil, errNoFile
		}
		if err != nil {
			return nil, uploadReadError(err, true)
		}
		if part.FormName() != fileFormField {
			continue
		}
		pdf, err := files.ReceivePDF(part, h.tempDir)
		if err != nil {
			return nil, uploadReadError(err, false)
		}
		return pdf, nil
	}
}

// uploadReadError reports a body over the hard cap as too large. Other
// errors of reading the multipart framing mean an interrupted upload; errors
// of files.ReceivePDF are already classified (a temporary file error stays
// unclassified and becomes a 500).
func uploadReadError(err error, framing bool) error {
	var maxBytesErr *http.MaxBytesError
	if errors.As(err, &maxBytesErr) {
		return files.ErrPDFTooLarge
	}
	if framing {
		return fmt.Errorf("%w: %w", files.ErrUploadRead, err)
	}
	return err
}

func (h *Handlers) renderUploadError(w http.ResponseWriter, r *http.Request, err error) {
	var message string
	switch {
	case errors.Is(err, errNoFile):
		message = msgFileMissing
	case errors.Is(err, files.ErrPDFTooLarge):
		message = msgFileTooLarge
	case errors.Is(err, files.ErrInvalidPDF):
		message = msgFileInvalid
	case errors.Is(err, files.ErrEncryptedPDF):
		message = msgFileEncrypted
	case errors.Is(err, files.ErrUploadRead):
		message = msgFileInterrupted
	default:
		renderInternalError(w, r, err, "failed to receive annual report file")
		return
	}
	renderValidationErrors(w, r, []domain.ValidationError{{Field: fileFormField, Message: message}})
}
