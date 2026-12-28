// Package pages manages the text pages of the website (/informace/<slug>),
// the shared library of PDF documents and the placements: the places of the
// website that link to pages and documents. Pages and documents have their
// own draft and published state; a draft is left out of attachments and
// placements on the website.
package pages

import (
	"errors"
	"io"
	"strings"
	"time"

	"github.com/Juliemelich/persefona-api/internal/articles"
	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

var (
	ErrPageNotFound          = errors.New("page not found")
	ErrPageAlreadyPublished  = errors.New("page is already published")
	ErrPageNotPublished      = errors.New("page is not published")
	ErrPageInUse             = errors.New("page is in a placement")
	ErrSystemPage            = errors.New("system page cannot be deleted")
	ErrSlugConflict          = errors.New("could not allocate a unique slug")
	ErrDocumentNotFound      = errors.New("document not found")
	ErrDocumentPublished     = errors.New("document is already published")
	ErrDocumentNotPublished  = errors.New("document is not published")
	ErrDocumentInUse         = errors.New("document is used by pages or placements")
	ErrPlacementNotFound     = errors.New("placement not found")
	ErrStorageUnavailable    = errors.New("file storage is unavailable")
	errPublishedWithoutAFile = errors.New("published document without file")
)

// Field limits in Unicode characters, and list limits.
const (
	maxTitleLength       = 120
	maxLeadLength        = 300
	maxContentHTMLLength = 100_000
	maxPageDocuments     = 20
	maxPlacementItems    = 50
)

// Date limits of "valid from".
var (
	minDate = time.Date(1990, time.January, 1, 0, 0, 0, 0, time.UTC)
	maxDate = time.Date(2100, time.December, 31, 0, 0, 0, 0, time.UTC)
)

const dateLayout = "2006-01-02"

type Status string

const (
	StatusDraft     Status = "draft"
	StatusPublished Status = "published"
)

func statusOf(publishedAt *time.Time) Status {
	if publishedAt != nil {
		return StatusPublished
	}
	return StatusDraft
}

// Page is a stored, non-deleted page. SystemKey is set for the pages the
// website refers to by name. Documents is loaded with a single page only.
type Page struct {
	ID               int
	SystemKey        *string
	Slug             string
	Title            string
	Lead             string
	ContentHTML      string
	EffectiveOn      *time.Time
	Placements       []string
	Documents        []*Document
	PublishedAt      *time.Time
	FirstPublishedAt *time.Time
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

func (p *Page) Status() Status { return statusOf(p.PublishedAt) }

// PageInput is the validated editable content of a page.
type PageInput struct {
	Title       string
	Lead        string
	ContentHTML string
	EffectiveOn *time.Time
}

// Document is a stored, non-deleted PDF. The file fields are nil until a file
// is uploaded. UsedInPages and Placements are loaded for staff only.
type Document struct {
	ID            int
	Title         string
	Language      translation.Language
	FileKey       *string
	FileSizeBytes *int64
	FileSHA256    *string
	UsedInPages   []PageRef
	Placements    []string
	PublishedAt   *time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

func (d *Document) Status() Status { return statusOf(d.PublishedAt) }

// DownloadName is the neutral file name offered to browsers, made from the
// title.
func (d *Document) DownloadName() string { return downloadName(d.Title) }

func downloadName(title string) string {
	if slug := articles.Slugify(title); slug != "" {
		return slug + ".pdf"
	}
	return "dokument.pdf"
}

// DocumentInput is the validated editable content of a document.
type DocumentInput struct {
	Title    string
	Language translation.Language
}

// PageRef names a page a document is attached to.
type PageRef struct {
	ID     int
	Title  string
	Status Status
}

// Placements are the places of the website with editable links: the list at
// /informace, the two tabs of "Jak pomáháme" and "Vzdělávání". They match the
// CHECK of placement_items.
var placements = []string{"legal", "help_violence", "help_anger", "education"}

type ItemKind string

const (
	KindPage     ItemKind = "page"
	KindDocument ItemKind = "document"
)

// ItemRef identifies an item of a placement.
type ItemRef struct {
	Kind ItemKind
	ID   int
}

// PlacementItem is a page or a document in a placement; exactly one is set.
type PlacementItem struct {
	Page     *Page
	Document *Document
}

func (i *PlacementItem) Ref() ItemRef {
	if i.Page != nil {
		return ItemRef{KindPage, i.Page.ID}
	}
	return ItemRef{KindDocument, i.Document.ID}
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
	return "invalid page, document or placement: " + strings.Join(fields, ", ")
}
