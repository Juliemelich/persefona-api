// Package services manages the services shown on "Jak pomáháme" in two
// groups, one for each tab, and their translations. A service has no slug and
// no page of its own, so the address of the website never says what somebody
// was reading. Every change writes its audit event in the same transaction.
//
// Service is the business layer, as in the other packages; the stored record
// is a HelpService.
package services

import (
	"errors"
	"strings"
	"time"

	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

var (
	ErrNotFound         = errors.New("service not found")
	ErrAlreadyPublished = errors.New("service is already published")
	ErrNotPublished     = errors.New("service is not published")
	// ErrOrderChanged means the submitted order no longer matches the
	// services of the group: one was added, moved or deleted meanwhile.
	ErrOrderChanged = errors.New("service list changed")

	errInvalidBody = errors.New("invalid request body")
)

// Group is the tab of "Jak pomáháme" a service belongs to.
type Group string

const (
	// GroupViolence is the tab for people experiencing violence in a close
	// relationship.
	GroupViolence Group = "violence"
	// GroupAnger is the tab for people who struggle with anger in close
	// relationships.
	GroupAnger Group = "anger"
)

func (g Group) valid() bool { return g == GroupViolence || g == GroupAnger }

// Content is the text of a service in one language.
type Content struct {
	Title       string
	Eyebrow     string
	Description string
	Tags        []string
	DetailHTML  string
}

// Input is what staff send for the Czech service. The position is not part
// of it: a new service and one moved to the other group go to the end, and
// the order changes only through Reorder.
type Input struct {
	Group Group
	Content
}

// HelpService is a stored, non-deleted service. Translations is filled only
// for staff.
type HelpService struct {
	ID       int
	AuthorID int
	Group    Group
	Content
	Position    int
	PublishedAt *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time

	Translations map[translation.Language]*Translation
}

// Translation is a service in another language. The group and the order are
// those of the Czech record.
type Translation struct {
	Language translation.Language
	Content
	SourceHash  string
	PublishedAt *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// TranslationInput is the whole translation sent by PUT. A missing or null
// field is nil and a field error, so an incomplete body cannot erase texts.
type TranslationInput struct {
	Title       *string
	Eyebrow     *string
	Description *string
	Tags        *[]string
	DetailHTML  *string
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
	return "invalid service: " + strings.Join(fields, ", ")
}

func fieldError(field, message string) *ValidationError {
	return &ValidationError{Errors: []domain.ValidationError{{Field: field, Message: message}}}
}
