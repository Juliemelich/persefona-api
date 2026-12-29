// Package mediaitems manages the links to articles, interviews and reports
// about Persefona in other media, shown on "Aktuality". Only links are kept:
// never a text or a picture of the medium. The API checks the form of an
// address and never opens it.
package mediaitems

import (
	"errors"
	"strings"
	"time"

	"github.com/Juliemelich/persefona-api/internal/domain"
)

var (
	ErrNotFound         = errors.New("media item not found")
	ErrAlreadyPublished = errors.New("media item is already published")
	ErrNotPublished     = errors.New("media item is not published")

	errInvalidBody = errors.New("invalid request body")
)

// Content is what staff enter and the website shows. Date is the day the
// medium published the item, as YYYY-MM-DD.
type Content struct {
	Outlet string
	Title  string
	Date   string
	Kind   string
	URL    string
}

// Item is a stored link.
type Item struct {
	ID int
	Content
	PublishedAt *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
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
	return "invalid media item: " + strings.Join(fields, ", ")
}
