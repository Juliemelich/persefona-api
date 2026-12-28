package files

import (
	"errors"
	"fmt"
	"io"
	"net/http"
)

const (
	// UploadFormField is the multipart field of an uploaded PDF and the field
	// of its validation errors.
	UploadFormField = "file"
	// maxMultipartOverhead allows for the boundaries and part headers around
	// a file of MaxPDFBytes.
	maxMultipartOverhead = 64 << 10
)

// Upload messages. The admin translates each of them to Czech.
const (
	MsgFileMissing     = `A PDF file is required in the "file" field.`
	MsgFileTooLarge    = "The PDF must not exceed 30 MB."
	MsgFileInvalid     = "The file is not a valid PDF."
	MsgFileEncrypted   = "Encrypted or password-protected PDFs are not accepted."
	MsgFileInterrupted = "The upload was interrupted. Try again."
)

// ErrNoFile means the request has no part named UploadFormField.
var ErrNoFile = errors.New("no file part")

// ReceiveUpload streams the first UploadFormField part of the multipart body
// into a checked temporary PDF in dir. Other parts are skipped. The body is
// capped, so a client cannot send more than the limit plus the multipart
// overhead. Take a slot with AcquirePDFUploadSlot first and Close the result.
func ReceiveUpload(w http.ResponseWriter, r *http.Request, dir string) (*TempPDF, error) {
	r.Body = http.MaxBytesReader(w, r.Body, MaxPDFBytes+maxMultipartOverhead)
	mr, err := r.MultipartReader()
	if err != nil {
		return nil, ErrNoFile
	}
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			return nil, ErrNoFile
		}
		if err != nil {
			return nil, uploadError(err, true)
		}
		if part.FormName() != UploadFormField {
			continue
		}
		pdf, err := ReceivePDF(part, dir)
		if err != nil {
			return nil, uploadError(err, false)
		}
		return pdf, nil
	}
}

// uploadError reports a body over the hard cap as too large. Other errors of
// reading the multipart framing mean an interrupted upload; errors of
// ReceivePDF are already classified (a temporary file error stays
// unclassified and becomes a 500).
func uploadError(err error, framing bool) error {
	var maxBytesErr *http.MaxBytesError
	if errors.As(err, &maxBytesErr) {
		return ErrPDFTooLarge
	}
	if framing {
		return fmt.Errorf("%w: %w", ErrUploadRead, err)
	}
	return err
}

// UploadErrorMessage returns the field error of an error of ReceiveUpload, or
// "" when the error is not the client's.
func UploadErrorMessage(err error) string {
	switch {
	case errors.Is(err, ErrNoFile):
		return MsgFileMissing
	case errors.Is(err, ErrPDFTooLarge):
		return MsgFileTooLarge
	case errors.Is(err, ErrInvalidPDF):
		return MsgFileInvalid
	case errors.Is(err, ErrEncryptedPDF):
		return MsgFileEncrypted
	case errors.Is(err, ErrUploadRead):
		return MsgFileInterrupted
	}
	return ""
}
