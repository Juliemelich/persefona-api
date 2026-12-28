package pages

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/richtext"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

// Validation messages. The admin translates each of them to Czech.
const (
	msgTitleRequired    = "Title is required."
	msgTooLongFormat    = "Must not exceed %d characters."
	msgHTMLTooLong      = "Must not exceed %d characters of HTML."
	msgDateInvalid      = "Enter a date as YYYY-MM-DD."
	msgDateRange        = "Date must be between 1990 and 2100."
	msgLeadRequired     = "Lead is required for publishing."
	msgContentRequired  = "Content is required for publishing."
	msgFileRequired     = "Upload the PDF before publishing."
	msgListRequired     = "The list is required."
	msgTooManyFormat    = "Must not contain more than %d items."
	msgDuplicate        = "Duplicate item."
	msgPageNotFound     = "Page not found."
	msgDocumentNotFound = "Document not found."
	msgKindInvalid      = "Kind must be page or document."
	msgPlacementUnknown = "Unknown placement."
)

type errorList struct {
	errs []domain.ValidationError
}

func (l *errorList) add(field, message string) {
	l.errs = append(l.errs, domain.ValidationError{Field: field, Message: message})
}

func (l *errorList) err() error {
	if len(l.errs) == 0 {
		return nil
	}
	return &ValidationError{Errors: l.errs}
}

func (l *errorList) title(raw string) string {
	title := strings.TrimSpace(raw)
	switch {
	case title == "":
		l.add("title", msgTitleRequired)
	case utf8.RuneCountInString(title) > maxTitleLength:
		l.add("title", fmt.Sprintf(msgTooLongFormat, maxTitleLength))
	}
	return title
}

// marker reports a working text nobody has approved yet, in either language.
func (l *errorList) marker(field, text string) {
	if translation.HasWorkingTextMarker(text) || translation.HasWorkingDraftMarker(text) {
		l.add(field, translation.MsgWorkingText)
	}
}

// ParsePageRequest validates and sanitizes the texts of a page. A draft may
// miss everything but the title; see publishable for the rest.
func ParsePageRequest(req domain.PageRequest) (PageInput, error) {
	l := &errorList{}
	in := PageInput{Title: l.title(req.Title), Lead: strings.TrimSpace(req.Lead)}
	if utf8.RuneCountInString(in.Lead) > maxLeadLength {
		l.add("lead", fmt.Sprintf(msgTooLongFormat, maxLeadLength))
	}

	content, err := richtext.SanitizeArticleHTML(strings.TrimSpace(req.ContentHTML))
	switch {
	case err != nil:
		l.add("content_html", richtext.MsgUnstableHTML)
	case utf8.RuneCountInString(content) > maxContentHTMLLength:
		l.add("content_html", fmt.Sprintf(msgHTMLTooLong, maxContentHTMLLength))
	case richtext.HasText(content):
		// An empty editor sends "<p></p>", which is stored empty.
		in.ContentHTML = content
	}

	if req.EffectiveOn != nil && strings.TrimSpace(*req.EffectiveOn) != "" {
		date, err := time.Parse(dateLayout, strings.TrimSpace(*req.EffectiveOn))
		switch {
		case err != nil:
			l.add("effective_on", msgDateInvalid)
		case date.Before(minDate) || date.After(maxDate):
			l.add("effective_on", msgDateRange)
		default:
			in.EffectiveOn = &date
		}
	}
	return in, l.err()
}

// publishable reports why the texts of a page cannot be public: a missing
// part, or the working text marker in any of them. The lead is also the meta
// description.
func (in PageInput) publishable() error {
	l := &errorList{}
	if in.Lead == "" {
		l.add("lead", msgLeadRequired)
	}
	if in.ContentHTML == "" {
		l.add("content_html", msgContentRequired)
	}
	l.marker("title", in.Title)
	l.marker("lead", in.Lead)
	l.marker("content_html", richtext.PlainText(in.ContentHTML))
	return l.err()
}

// ParseDocumentRequest validates the title and language of a document. A
// missing language is Czech.
func ParseDocumentRequest(req domain.DocumentRequest) (DocumentInput, error) {
	l := &errorList{}
	in := DocumentInput{Title: l.title(req.Title), Language: translation.Language(req.Language)}
	switch in.Language {
	case "":
		in.Language = translation.Czech
	case translation.Czech, translation.English:
	default:
		l.add("language", translation.MsgUnsupportedLanguage)
	}
	return in, l.err()
}

// publishable reports the working text marker in the title. What the PDF
// says cannot be checked.
func (in DocumentInput) publishable() error {
	l := &errorList{}
	l.marker("title", in.Title)
	return l.err()
}

// ParseDocumentIDs validates the attachments of a page, all errors at once.
func ParseDocumentIDs(raw []string) ([]int, error) {
	if raw == nil {
		return nil, fieldError("document_ids", msgListRequired)
	}
	if len(raw) > maxPageDocuments {
		return nil, fieldError("document_ids", fmt.Sprintf(msgTooManyFormat, maxPageDocuments))
	}
	l := &errorList{}
	ids := make([]int, 0, len(raw))
	for i, s := range raw {
		id, ok := parseIDString(s)
		switch {
		case !ok:
			l.add(fmt.Sprintf("document_ids[%d]", i), msgDocumentNotFound)
		case slices.Contains(ids, id):
			l.add(fmt.Sprintf("document_ids[%d]", i), msgDuplicate)
		default:
			ids = append(ids, id)
		}
	}
	return ids, l.err()
}

// ParsePlacementItems validates the content of a placement, all errors at
// once.
func ParsePlacementItems(raw []domain.PlacementItemRequest) ([]ItemRef, error) {
	if raw == nil {
		return nil, fieldError("items", msgListRequired)
	}
	if len(raw) > maxPlacementItems {
		return nil, fieldError("items", fmt.Sprintf(msgTooManyFormat, maxPlacementItems))
	}
	l := &errorList{}
	refs := make([]ItemRef, 0, len(raw))
	for i, item := range raw {
		field := fmt.Sprintf("items[%d]", i)
		ref := ItemRef{Kind: ItemKind(item.Kind)}
		if ref.Kind != KindPage && ref.Kind != KindDocument {
			l.add(field, msgKindInvalid)
			continue
		}
		id, ok := parseIDString(item.ID)
		ref.ID = id
		switch {
		case !ok:
			l.add(field, notFoundMessage(ref.Kind))
		case slices.Contains(refs, ref):
			l.add(field, msgDuplicate)
		default:
			refs = append(refs, ref)
		}
	}
	return refs, l.err()
}

// ParsePlacements validates the places of one page or document, all errors at
// once.
func ParsePlacements(raw []string) ([]string, error) {
	if raw == nil {
		return nil, fieldError("placements", msgListRequired)
	}
	l := &errorList{}
	names := make([]string, 0, len(raw))
	for i, name := range raw {
		switch {
		case !slices.Contains(placements, name):
			l.add(fmt.Sprintf("placements[%d]", i), msgPlacementUnknown)
		case slices.Contains(names, name):
			l.add(fmt.Sprintf("placements[%d]", i), msgDuplicate)
		default:
			names = append(names, name)
		}
	}
	return names, l.err()
}

func notFoundMessage(kind ItemKind) string {
	if kind == KindPage {
		return msgPageNotFound
	}
	return msgDocumentNotFound
}

func fieldError(field, message string) *ValidationError {
	return &ValidationError{Errors: []domain.ValidationError{{Field: field, Message: message}}}
}

// parseIDString parses a positive INT ID.
func parseIDString(s string) (int, bool) {
	id, err := strconv.ParseInt(strings.TrimSpace(s), 10, 32)
	if err != nil || id < 1 {
		return 0, false
	}
	return int(id), true
}

// listChange describes a change of an ordered list without duplicates.
type listChange[T comparable] struct {
	added, removed []T
	// reordered reports whether the items in both lists changed their
	// relative order.
	reordered bool
}

func (c listChange[T]) any() bool {
	return len(c.added) > 0 || len(c.removed) > 0 || c.reordered
}

func diff[T comparable](before, after []T) listChange[T] {
	c := listChange[T]{added: []T{}, removed: []T{}}
	keptBefore, keptAfter := []T{}, []T{}
	for _, item := range before {
		if slices.Contains(after, item) {
			keptBefore = append(keptBefore, item)
		} else {
			c.removed = append(c.removed, item)
		}
	}
	for _, item := range after {
		if slices.Contains(before, item) {
			keptAfter = append(keptAfter, item)
		} else {
			c.added = append(c.added, item)
		}
	}
	c.reordered = !slices.Equal(keptBefore, keptAfter)
	return c
}
