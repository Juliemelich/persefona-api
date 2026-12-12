package courses

import "errors"

var ErrCourseNotFound = errors.New("course not found")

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
