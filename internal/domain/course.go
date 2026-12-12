package domain

// CourseMinimal is a published course in the public list. The slug identifies
// the course; internal IDs, ordering and authorship are never exposed. hours
// is a display string, not a number.
type CourseMinimal struct {
	Slug  string `json:"slug" example:"pravo-v-praxi"`
	Field string `json:"field" example:"PRÁVO"`
	Title string `json:"title" example:"Právo v praxi"`
	Lead  string `json:"lead" example:"Jedna věta do karty."`
	Hours string `json:"hours" example:"8 vyučovacích hodin"`
} // @name CourseMinimal

// Course is a published course detail. Every array is present and empty
// rather than null, and keeps its stored order.
type Course struct {
	CourseMinimal
	Meta       []string             `json:"meta" example:"8 vyučovacích hodin,Akreditace MPSV"`
	DetailLead string               `json:"detail_lead" example:"Anotace kurzu."`
	ForWhom    []string             `json:"for_whom" example:"Sociální pracovníci"`
	Outcome    []string             `json:"outcome" example:"Orientace v právní úpravě"`
	Program    []CourseProgramBlock `json:"program"`
	Lektor     string               `json:"lektor" example:"Kurz vede zkušená lektorka."`
} // @name Course

// CourseProgramBlock is one block of the course program. no is the block
// number as text.
type CourseProgramBlock struct {
	No    string `json:"no" example:"01"`
	Title string `json:"title" example:"Úvod"`
	Text  string `json:"text" example:"Popis bloku."`
} // @name CourseProgramBlock
