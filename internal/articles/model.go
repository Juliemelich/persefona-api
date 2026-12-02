package articles

import (
	"errors"
	"strings"
	"time"

	"github.com/Juliemelich/persefona-api/internal/domain"
)

var (
	ErrArticleNotFound  = errors.New("article not found")
	ErrAlreadyPublished = errors.New("article is already published")
	ErrNotPublished     = errors.New("article is not published")
	ErrSlugConflict     = errors.New("could not allocate a unique slug")
)

type Language string

const (
	LanguageCS Language = "cs"
	LanguageEN Language = "en"
)

type Status string

const (
	StatusDraft     Status = "draft"
	StatusPublished Status = "published"
)

// Article is the language-independent article with the translation loaded
// for the requested language (Czech in this phase).
type Article struct {
	ID          int
	AuthorID    int
	PublishedAt *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
	DeletedAt   *time.Time
	// CoverImageKey is the internal storage base key of the cover image, or
	// nil when there is none. It is never accepted from or returned to
	// clients; see images.VariantKey for the derived variant keys.
	CoverImageKey *string

	Translation Translation
}

func (a *Article) Status() Status {
	if a.PublishedAt != nil {
		return StatusPublished
	}
	return StatusDraft
}

type Translation struct {
	ID                  int
	Language            Language
	Title               string
	Perex               string
	Slug                string
	ContentHTML         string
	ReadingMinutes      int
	IsMachineTranslated bool
	CoverImageAlt       *string
	CreatedAt           time.Time
	UpdatedAt           time.Time
}

// Input is the editable content of the Czech translation. ReadingMinutes is
// nil when the client omitted it, in which case it is derived from the text.
// CoverImageAlt is nil when omitted or null; it is trimmed and a blank value
// is stored as NULL.
type Input struct {
	Title          string
	Perex          string
	ContentHTML    string
	ReadingMinutes *int
	CoverImageAlt  *string
}

type ListFilters struct {
	Status *Status
	Limit  int
	Offset int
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
	return "invalid article: " + strings.Join(fields, ", ")
}
