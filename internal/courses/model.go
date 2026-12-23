package courses

import (
	"errors"
	"strings"
	"time"

	"github.com/Juliemelich/persefona-api/internal/domain"
)

var (
	ErrCourseNotFound   = errors.New("course not found")
	ErrAlreadyPublished = errors.New("course is already published")
	ErrNotPublished     = errors.New("course is not published")
	ErrSlugConflict     = errors.New("could not allocate a unique slug")
	// ErrOrderChanged means the submitted order no longer matches the
	// non-deleted courses: one was added or deleted in the meantime.
	ErrOrderChanged = errors.New("course list changed")
)

// CourseMinimal holds the fields of a published course shown in the public
// list. All values are display strings and are returned unchanged.
type CourseMinimal struct {
	Slug  string
	Field string
	Title string
	Lead  string
	Hours string
}

// Course is a published course detail. Lists keep their stored order.
type Course struct {
	CourseMinimal
	Meta       []string
	DetailLead string
	ForWhom    []string
	Outcome    []string
	Program    []ProgramBlock
	Lektor     string
}

// ProgramBlock is one element of the courses.program JSONB array. No is the
// block number as text ("01").
type ProgramBlock struct {
	No    string `json:"no"`
	Title string `json:"title"`
	Text  string `json:"text"`
}

type Status string

const (
	StatusDraft     Status = "draft"
	StatusPublished Status = "published"
)

// AdminCourse is a non-deleted course with the fields staff manage.
// PublishedAt is nil for drafts; FirstPublishedAt is set on the first
// publication and never cleared.
type AdminCourse struct {
	Course
	ID               int
	AuthorID         int
	Position         int
	PublishedAt      *time.Time
	FirstPublishedAt *time.Time
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

func (c *AdminCourse) Status() Status {
	if c.PublishedAt != nil {
		return StatusPublished
	}
	return StatusDraft
}

type ListFilters struct {
	Status *Status
	Limit  int
	Offset int
}

// Input is the editable content of a course as received from staff. The
// position is not part of it: new courses go to the end and the order changes
// only through Reorder.
type Input struct {
	Field      string
	Title      string
	Lead       string
	Hours      string
	Meta       []string
	DetailLead string
	ForWhom    []string
	Outcome    []string
	Program    []ProgramBlock
	Lektor     string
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
	return "invalid course: " + strings.Join(fields, ", ")
}
