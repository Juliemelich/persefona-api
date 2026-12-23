package domain

// CourseMinimal is a published course in the public list. The slug identifies
// the course; internal IDs, ordering and authorship are never exposed. hours
// is a display string, not a number.
type CourseMinimal struct {
	Slug  string `json:"slug" example:"pravo-v-praxi"`
	Field string `json:"field" example:"Právo"`
	Title string `json:"title" example:"Právo v praxi"`
	Lead  string `json:"lead" example:"Jedna věta do karty."`
	Hours string `json:"hours" example:"Jednodenní · 8 vyučovacích hodin"`
} // @name CourseMinimal

// Course is a published course detail. Every array is present and empty
// rather than null, and keeps its stored order.
type Course struct {
	CourseMinimal
	Meta       []string             `json:"meta" example:"Akreditace MPSV,Optimálně 15 účastníků"`
	DetailLead string               `json:"detail_lead" example:"Anotace kurzu."`
	ForWhom    []string             `json:"for_whom" example:"Sociální pracovníci"`
	Outcome    []string             `json:"outcome" example:"Orientace v právní úpravě"`
	Program    []CourseProgramBlock `json:"program"`
	Lektor     string               `json:"lektor" example:"Kurz vede zkušená lektorka."`
} // @name Course

// AdminCourse is the staff representation of a draft or published course.
// Timestamps are RFC 3339 in UTC. published_at is null for drafts;
// first_published_at is set on the first publication and kept after
// unpublishing. Every array is present and keeps its stored order.
type AdminCourse struct {
	ID               string               `json:"id" example:"7"`
	AuthorID         int                  `json:"author_id" example:"1"`
	Status           string               `json:"status" enums:"draft,published" example:"draft"`
	Position         int                  `json:"position" example:"0"`
	Slug             string               `json:"slug" example:"pravo-v-praxi"`
	Field            string               `json:"field" example:"Právo"`
	Title            string               `json:"title" example:"Právo v praxi"`
	Lead             string               `json:"lead" example:"Jedna věta do karty."`
	Hours            string               `json:"hours" example:"Jednodenní · 8 vyučovacích hodin"`
	Meta             []string             `json:"meta" example:"Akreditace MPSV,Optimálně 15 účastníků"`
	DetailLead       string               `json:"detail_lead" example:"Anotace kurzu."`
	ForWhom          []string             `json:"for_whom" example:"Sociální pracovníci"`
	Outcome          []string             `json:"outcome" example:"Orientace v právní úpravě"`
	Program          []CourseProgramBlock `json:"program"`
	Lektor           string               `json:"lektor" example:"Kurz vede zkušená lektorka."`
	PublishedAt      *string              `json:"published_at" extensions:"x-nullable" example:"2026-01-02T03:04:05Z"`
	FirstPublishedAt *string              `json:"first_published_at" extensions:"x-nullable" example:"2026-01-02T03:04:05Z"`
	CreatedAt        string               `json:"created_at" example:"2026-01-02T03:04:05Z"`
	UpdatedAt        string               `json:"updated_at" example:"2026-01-02T03:04:05Z"`
} // @name AdminCourse

// CourseRequest creates or replaces a course. All values are plain display
// text (no HTML); strings and array items are trimmed, and arrays keep their
// order. Omitted or null arrays are stored empty. The slug, author,
// publication state and position cannot be set through this request: a new
// course goes to the end and the order changes only through
// PUT /v1/admin/courses/order.
type CourseRequest struct {
	Field      string               `json:"field" example:"Právo"`
	Title      string               `json:"title" maxLength:"120" example:"Právo v praxi"`
	Lead       string               `json:"lead" example:"Jedna věta do karty."`
	Hours      string               `json:"hours" example:"Jednodenní · 8 vyučovacích hodin"`
	Meta       []string             `json:"meta" example:"Akreditace MPSV,Optimálně 15 účastníků"`
	DetailLead string               `json:"detail_lead" example:"Anotace kurzu."`
	ForWhom    []string             `json:"for_whom" example:"Sociální pracovníci"`
	Outcome    []string             `json:"outcome" example:"Orientace v právní úpravě"`
	Program    []CourseProgramBlock `json:"program"`
	Lektor     string               `json:"lektor" example:"Kurz vede zkušená lektorka."`
} // @name CourseRequest

// CourseOrderRequest sets the public course order. ids lists every
// non-deleted course (drafts and published) exactly once, as decimal strings
// in the new order.
type CourseOrderRequest struct {
	IDs []string `json:"ids" example:"7,3,12"`
} // @name CourseOrderRequest

// CourseProgramBlock is one block of the course program. no is the block
// number as text.
type CourseProgramBlock struct {
	No    string `json:"no" example:"01"`
	Title string `json:"title" example:"Úvod"`
	Text  string `json:"text" example:"Popis bloku."`
} // @name CourseProgramBlock
