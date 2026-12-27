// Package annualreports manages the PDF annual reports: one report per year,
// a draft until published, with its file checked and stored through
// internal/files.
package annualreports

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

var (
	ErrNotFound         = errors.New("annual report not found")
	ErrAlreadyPublished = errors.New("annual report is already published")
	ErrNotPublished     = errors.New("annual report is not published")
	// ErrStorageUnavailable means object storage is not configured or failed.
	ErrStorageUnavailable = errors.New("file storage is unavailable")
)

// MinYear is the earliest report year. The latest is the current year: a
// report on a future year cannot exist yet.
const MinYear = 1990

type Status string

const (
	StatusDraft     Status = "draft"
	StatusPublished Status = "published"
)

// AnnualReport is a stored report. FileKey, FileSizeBytes and FileSHA256 are
// nil until a file is uploaded; PublishedAt is nil for drafts.
type AnnualReport struct {
	ID            int
	AuthorID      int
	Year          int
	FileKey       *string
	FileSizeBytes *int64
	FileSHA256    *string
	PublishedAt   *time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// Title is the display title built from the year; it is not stored.
func (r *AnnualReport) Title() string {
	return r.TitleIn(translation.Czech)
}

// TitleIn is the title in lang. Only the title is translated: the PDF and
// its download name stay Czech.
func (r *AnnualReport) TitleIn(lang translation.Language) string {
	if lang == translation.English {
		return fmt.Sprintf("Annual report %d", r.Year)
	}
	return fmt.Sprintf("Výroční zpráva %d", r.Year)
}

// DownloadName is the neutral file name offered to browsers.
func DownloadName(year int) string {
	return fmt.Sprintf("vyrocni-zprava-%d.pdf", year)
}

func (r *AnnualReport) Status() Status {
	if r.PublishedAt != nil {
		return StatusPublished
	}
	return StatusDraft
}

// PDF is a checked PDF ready to be stored; *files.TempPDF implements it.
type PDF interface {
	Reader() io.Reader
	Size() int64
	SHA256() string
}

// ValidationError carries field errors rendered as a 400 validation response.
type ValidationError struct {
	Errors []domain.ValidationError
}

func (e *ValidationError) Error() string {
	fields := make([]string, 0, len(e.Errors))
	for _, fe := range e.Errors {
		fields = append(fields, fe.Field)
	}
	return "invalid annual report: " + strings.Join(fields, ", ")
}

func fieldError(field, message string) *ValidationError {
	return &ValidationError{Errors: []domain.ValidationError{{Field: field, Message: message}}}
}

// Validation messages. The admin translates each of them to Czech.
const (
	msgYearRequired  = "Year is required."
	msgYearRange     = "Year must be between 1990 and the current year."
	msgYearDuplicate = "An annual report for this year already exists."
	msgFileRequired  = "Upload the PDF before publishing."
)

// validateYear checks a requested year against MinYear and the year of now
// (in the server's time zone).
func validateYear(year *int, now time.Time) (int, error) {
	if year == nil {
		return 0, fieldError("year", msgYearRequired)
	}
	if *year < MinYear || *year > now.Year() {
		return 0, fieldError("year", msgYearRange)
	}
	return *year, nil
}
