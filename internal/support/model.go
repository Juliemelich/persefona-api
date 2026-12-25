// Package support manages the "Podporují nás" section: funders with their
// logos, the supported projects and the editorial support years that group
// the projects on the website. Only years are published; projects and
// funders appear on the website through published years.
package support

import (
	"errors"
	"strings"
	"time"

	"github.com/Juliemelich/persefona-api/internal/domain"
)

var (
	ErrFunderNotFound      = errors.New("funder not found")
	ErrProjectNotFound     = errors.New("project not found")
	ErrSupportYearNotFound = errors.New("support year not found")
	// ErrFunderInUse means the funder still has non-deleted projects.
	ErrFunderInUse      = errors.New("funder is used by projects")
	ErrAlreadyPublished = errors.New("support year is already published")
	ErrNotPublished     = errors.New("support year is not published")
	// ErrStorageUnavailable means object storage is not configured or failed.
	ErrStorageUnavailable = errors.New("image storage is unavailable")
)

// Year limits of support years: from 2005 (the earlier of the two founding
// years in question K7, so older grants can be entered) to
// next year, so the coming year can be prepared as a draft in advance.
const MinYear = 2005

// Date limits of project periods, matching the years of the section.
var (
	minDate = time.Date(1990, time.January, 1, 0, 0, 0, 0, time.UTC)
	maxDate = time.Date(2100, time.December, 31, 0, 0, 0, 0, time.UTC)
)

const dateLayout = "2006-01-02"

// Field limits in Unicode characters.
const (
	maxFunderNameLength   = 200
	maxLogoAltLength      = 300
	maxProjectTitleLength = 200
	maxProjectPerexLength = 600
	maxIntroLength        = 1000
	maxProjectsPerYear    = 50
)

type Status string

const (
	StatusDraft     Status = "draft"
	StatusPublished Status = "published"
)

// Funder is a stored, non-deleted funder. LogoKey is the internal base key of
// its logo, never sent to clients.
type Funder struct {
	ID           int
	Name         string
	LogoKey      *string
	LogoAlt      *string
	ProjectCount int
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Project is a stored, non-deleted project. Years are the non-deleted
// support years it is assigned to, ascending.
type Project struct {
	ID         int
	AuthorID   int
	FunderID   *int
	FunderName *string
	Title      string
	Perex      string
	StartsOn   time.Time
	EndsOn     *time.Time
	Years      []int
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// SupportYear is a stored, non-deleted support year with its non-deleted
// projects in their order.
type SupportYear struct {
	ID          int
	Year        int
	Intro       string
	PublishedAt *time.Time
	Projects    []YearProject
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func (y *SupportYear) Status() Status {
	if y.PublishedAt != nil {
		return StatusPublished
	}
	return StatusDraft
}

// YearProject is a project as listed in a support year, with what the
// website and the admin show of its funder.
type YearProject struct {
	ID            int
	Title         string
	Perex         string
	StartsOn      time.Time
	EndsOn        *time.Time
	FunderName    *string
	FunderLogoKey *string
	FunderLogoAlt *string
}

// FunderInput is a validated funder change. On create Name is set; on update
// only set fields change.
type FunderInput struct {
	Name       *string
	LogoAltSet bool
	LogoAlt    *string
}

// ProjectInput is a validated project change. On create every required field
// is set; on update only set fields change.
type ProjectInput struct {
	Title       *string
	Perex       *string
	StartsOn    *time.Time
	EndsOnSet   bool
	EndsOn      *time.Time
	FunderIDSet bool
	FunderID    *int
}

// YearInput is a validated support year change.
type YearInput struct {
	Year  *int
	Intro *string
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
	return "invalid support data: " + strings.Join(fields, ", ")
}

func fieldError(field, message string) *ValidationError {
	return &ValidationError{Errors: []domain.ValidationError{{Field: field, Message: message}}}
}
