package domain

// OfficeHours is one interval for visits in person. day 1 is Monday, 7 is
// Sunday; times are HH:MM in the Europe/Prague zone. A lunch break is two
// intervals on the same day.
type OfficeHours struct {
	Day      int    `json:"day" minimum:"1" maximum:"7" example:"1"`
	OpensAt  string `json:"opens_at" example:"09:00"`
	ClosesAt string `json:"closes_at" example:"17:00"`
} // @name OfficeHours

// ContactsPage is the public editable content of the contacts page.
// office_hours are ordered by day and time. directions_html and outreach_html
// are sanitized HTML of the "text with lists" profile (p, br, strong, em, ul,
// ol, li, a[href]). Empty parts are [] or "". office_note_language is the
// language office_note is written in, null without a note: with lang=en the
// note is Czech while it has no up-to-date published translation.
type ContactsPage struct {
	OfficeHours        []OfficeHours `json:"office_hours"`
	OfficeNote         string        `json:"office_note" example:"24. 12. – 1. 1. zavřeno"`
	OfficeNoteLanguage *string       `json:"office_note_language" extensions:"x-nullable" enums:"cs,en" example:"cs"`
	DirectionsHTML     string        `json:"directions_html" example:"<p>Popis cesty</p>"`
	OutreachHTML       string        `json:"outreach_html" example:"<ul><li>Oblast</li></ul>"`
	UpdatedAt          string        `json:"updated_at" example:"2026-01-02T03:04:05Z"`
} // @name ContactsPage

// AdminContactsPage is the staff representation of the contacts page.
// translations always carries every supported language.
type AdminContactsPage struct {
	OfficeHours    []OfficeHours `json:"office_hours"`
	OfficeNote     string        `json:"office_note" example:"24. 12. – 1. 1. zavřeno"`
	DirectionsHTML string        `json:"directions_html" example:"<p>Popis cesty</p>"`
	OutreachHTML   string        `json:"outreach_html" example:"<ul><li>Oblast</li></ul>"`
	CreatedAt      string        `json:"created_at" example:"2026-01-02T03:04:05Z"`
	UpdatedAt      string        `json:"updated_at" example:"2026-01-02T03:04:05Z"`

	Translations AdminContactsPageTranslations `json:"translations"`
} // @name AdminContactsPage

// AdminContactsPageTranslations holds the translations by language code.
type AdminContactsPageTranslations struct {
	En AdminContactsPageTranslation `json:"en"`
} // @name AdminContactsPageTranslations

// AdminContactsPageTranslation is one translation of the contacts page. A
// missing translation has empty texts and null times. is_outdated tells that
// a Czech text has changed since the translation was last saved.
type AdminContactsPageTranslation struct {
	Status         string  `json:"status" enums:"missing,draft,published" example:"draft"`
	IsOutdated     bool    `json:"is_outdated" example:"false"`
	OfficeNote     string  `json:"office_note" example:"Closed 24 December – 1 January"`
	DirectionsHTML string  `json:"directions_html" example:"<p>Directions</p>"`
	OutreachHTML   string  `json:"outreach_html" example:"<ul><li>Area</li></ul>"`
	PublishedAt    *string `json:"published_at" extensions:"x-nullable" example:"2026-01-02T03:04:05Z"`
	CreatedAt      *string `json:"created_at" extensions:"x-nullable" example:"2026-01-02T03:04:05Z"`
	UpdatedAt      *string `json:"updated_at" extensions:"x-nullable" example:"2026-01-02T03:04:05Z"`
} // @name AdminContactsPageTranslation

// ContactsPageTranslationRequest is the whole translation of the contacts
// page. Every field is required, empty values are allowed in a draft.
type ContactsPageTranslationRequest struct {
	OfficeNote     *string `json:"office_note" maxLength:"300" example:"Closed 24 December – 1 January"`
	DirectionsHTML *string `json:"directions_html" example:"<p>Directions</p>"`
	OutreachHTML   *string `json:"outreach_html" example:"<ul><li>Area</li></ul>"`
} // @name ContactsPageTranslationRequest

// ContactsPageRequest changes the contacts page. Only fields present in the
// body change; a missing field is kept, an empty one clears the part and null
// is a validation error on that field. office_hours is always sent whole and
// replaces the stored list.
type ContactsPageRequest struct {
	OfficeHours    *[]OfficeHours `json:"office_hours" maxItems:"14"`
	OfficeNote     *string        `json:"office_note" maxLength:"300" example:"24. 12. – 1. 1. zavřeno"`
	DirectionsHTML *string        `json:"directions_html" example:"<p>Popis cesty</p>"`
	OutreachHTML   *string        `json:"outreach_html" example:"<ul><li>Oblast</li></ul>"`
} // @name ContactsPageRequest
