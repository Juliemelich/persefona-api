// Package contactspage serves the editable parts of the contacts page: the
// office hours with a note, the way to the office and the outreach services.
// One always-public row and its translations, as in aboutpage. Phone numbers,
// e-mails, the address, the helpline hours and the donation account live in
// the website code on purpose. Every change writes its audit event in the
// same transaction.
package contactspage

import (
	"strings"
	"time"

	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

// ID is the primary key of the single contacts_page row and the audit
// subject and entity ID of the page.
const ID = 1

// OfficeHours is one item of the contacts_page.office_hours JSONB array: an
// interval on one weekday, 1 is Monday and 7 is Sunday. Times are HH:MM. A
// lunch break is two intervals on the same day.
type OfficeHours struct {
	Day      int    `json:"day"`
	OpensAt  string `json:"opens_at"`
	ClosesAt string `json:"closes_at"`
}

// ContactsPage is the stored page. OfficeHours are ordered by day and time.
// NoteLanguage is the language OfficeNote is written in; only localize sets
// it to another one than Czech. Translations is filled only for staff.
type ContactsPage struct {
	OfficeHours    []OfficeHours
	OfficeNote     string
	NoteLanguage   translation.Language
	DirectionsHTML string
	OutreachHTML   string
	CreatedAt      time.Time
	UpdatedAt      time.Time

	Translations map[translation.Language]*Translation
}

// Patch holds the fields sent in one PATCH. A field missing from the body
// stays unchanged (nil). A null field is listed in Nulls and is a field
// error; an empty value clears the field.
type Patch struct {
	OfficeHours    *[]OfficeHours
	OfficeNote     *string
	DirectionsHTML *string
	OutreachHTML   *string
	Nulls          []string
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
	return "invalid contacts page: " + strings.Join(fields, ", ")
}
