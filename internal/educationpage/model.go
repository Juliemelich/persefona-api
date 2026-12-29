// Package educationpage serves the editable parts of "Vzdělávání": the photo
// of a course and "Jak kurzy probíhají" in one row. It follows aboutpage, but
// the page has a draft, so working texts can wait there for approval. Every
// change writes its audit event in the same transaction.
package educationpage

import (
	"errors"
	"strings"
	"time"

	"github.com/Juliemelich/persefona-api/internal/domain"
)

// ID is the primary key of the single education_page row and the audit
// subject and entity ID of the page.
const ID = 1

var (
	ErrStorageUnavailable = errors.New("image storage is unavailable")
	ErrAlreadyPublished   = errors.New("education page is already published")
	ErrNotPublished       = errors.New("education page is not published")

	errInvalidBody = errors.New("invalid request body")
)

// Step is one item of the education_page.steps JSONB array.
type Step struct {
	Title string `json:"title"`
	Text  string `json:"text"`
}

// EducationPage is the stored page. PhotoKey is the internal storage base
// key and is never returned to clients; PhotoAlt is empty without a photo.
type EducationPage struct {
	Steps       []Step
	PhotoKey    *string
	PhotoAlt    string
	PublishedAt *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Patch holds the fields sent in one PATCH. A field missing from the body
// stays unchanged (nil pointer); a null one is listed in Nulls and is a field
// error.
type Patch struct {
	Steps    *[]Step
	PhotoAlt *string
	Nulls    []string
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
	return "invalid education page: " + strings.Join(fields, ", ")
}

// fieldErrors collects the errors of one request.
type fieldErrors []domain.ValidationError

func (e *fieldErrors) add(field, message string) {
	*e = append(*e, domain.ValidationError{Field: field, Message: message})
}

func (e fieldErrors) err() error {
	if len(e) == 0 {
		return nil
	}
	return &ValidationError{Errors: e}
}
