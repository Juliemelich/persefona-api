package contactspage

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/richtext"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

// Limits in Unicode characters. The text limit is what the website shows,
// the HTML limit bounds the stored value.
const (
	maxOfficeHours      = 14
	maxOfficeNoteLength = 300
	maxVisibleTextChars = 5000
	maxHTMLLength       = 20000
)

const (
	nullMessage        = "Must not be null."
	dayMessage         = "Day must be between 1 and 7."
	timeFormatMessage  = "Time must be in the HH:MM format."
	closesAfterMessage = "Closing time must be after opening time."
	overlapMessage     = "Overlaps another interval of the same day."
)

// timeOfDay is what <input type="time"> sends without seconds. The fixed
// width makes the string order the order in time.
var timeOfDay = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

// apply validates p, merges the sent fields into a copy of the locked page
// and reports all field errors at once. Every field may be empty: the
// website leaves an empty part out.
func apply(current *ContactsPage, p Patch) (*ContactsPage, error) {
	next := *current
	errs := []domain.ValidationError{}
	add := func(field, message string) {
		errs = append(errs, domain.ValidationError{Field: field, Message: message})
	}

	// The page has no draft: whatever is saved is public at once.
	checkMarker := func(field, text string) {
		reported := slices.ContainsFunc(errs, func(e domain.ValidationError) bool { return e.Field == field })
		if !reported && translation.HasWorkingTextMarker(text) {
			add(field, translation.MsgWorkingText)
		}
	}

	for _, field := range p.Nulls {
		add(field, nullMessage)
	}
	if p.OfficeHours != nil {
		next.OfficeHours = prepareOfficeHours(*p.OfficeHours, add)
	}
	if p.OfficeNote != nil {
		next.OfficeNote = prepareNote(*p.OfficeNote, add)
		checkMarker("office_note", next.OfficeNote)
	}
	if p.DirectionsHTML != nil {
		next.DirectionsHTML = prepareHTML("directions_html", *p.DirectionsHTML, add)
		checkMarker("directions_html", richtext.PlainText(next.DirectionsHTML))
	}
	if p.OutreachHTML != nil {
		next.OutreachHTML = prepareHTML("outreach_html", *p.OutreachHTML, add)
		checkMarker("outreach_html", richtext.PlainText(next.OutreachHTML))
	}

	if len(errs) > 0 {
		return nil, &ValidationError{Errors: errs}
	}
	return &next, nil
}

// prepareOfficeHours checks every interval and returns them ordered by day
// and time, so the order of the rows in the form does not matter. Indexes in
// the errors are those of the request. An overlap is reported on the later
// row of the request; intervals that only touch do not overlap.
func prepareOfficeHours(in []OfficeHours, add func(field, message string)) []OfficeHours {
	if len(in) > maxOfficeHours {
		add("office_hours", fmt.Sprintf("Must not contain more than %d items.", maxOfficeHours))
		return []OfficeHours{}
	}
	valid := make([]OfficeHours, 0, len(in))
	for i, h := range in {
		prefix := fmt.Sprintf("office_hours[%d]", i)
		h.OpensAt, h.ClosesAt = strings.TrimSpace(h.OpensAt), strings.TrimSpace(h.ClosesAt)

		dayOK := h.Day >= 1 && h.Day <= 7
		opensOK, closesOK := timeOfDay.MatchString(h.OpensAt), timeOfDay.MatchString(h.ClosesAt)
		if !dayOK {
			add(prefix+".day", dayMessage)
		}
		if !opensOK {
			add(prefix+".opens_at", timeFormatMessage)
		}
		if !closesOK {
			add(prefix+".closes_at", timeFormatMessage)
		}
		if opensOK && closesOK && h.ClosesAt <= h.OpensAt {
			add(prefix+".closes_at", closesAfterMessage)
			closesOK = false
		}
		if !dayOK || !opensOK || !closesOK {
			continue
		}
		if slices.ContainsFunc(valid, func(o OfficeHours) bool {
			return o.Day == h.Day && h.OpensAt < o.ClosesAt && o.OpensAt < h.ClosesAt
		}) {
			add(prefix+".opens_at", overlapMessage)
		}
		valid = append(valid, h)
	}
	slices.SortFunc(valid, func(a, b OfficeHours) int {
		return cmp.Or(cmp.Compare(a.Day, b.Day), cmp.Compare(a.OpensAt, b.OpensAt))
	})
	return valid
}

// prepareNote trims the plain-text note, Czech or translated.
func prepareNote(note string, add func(field, message string)) string {
	note = strings.TrimSpace(note)
	if utf8.RuneCountInString(note) > maxOfficeNoteLength {
		add("office_note", fmt.Sprintf("Must not exceed %d characters.", maxOfficeNoteLength))
	}
	return note
}

// prepareHTML sanitizes a text with lists, Czech or translated. HTML without
// any visible text, such as "<p></p>" of an empty editor, is stored empty.
func prepareHTML(field, text string, add func(field, message string)) string {
	text, err := richtext.SanitizeListHTML(strings.TrimSpace(text))
	if err != nil {
		add(field, richtext.MsgUnstableHTML)
		return ""
	}
	if !richtext.HasText(text) {
		return ""
	}
	switch {
	case utf8.RuneCountInString(text) > maxHTMLLength:
		add(field, fmt.Sprintf("Must not exceed %d characters of HTML.", maxHTMLLength))
	case utf8.RuneCountInString(strings.TrimSpace(richtext.PlainText(text))) > maxVisibleTextChars:
		add(field, fmt.Sprintf("Must not exceed %d characters.", maxVisibleTextChars))
	}
	return text
}

// changedFields lists the names (never the values) of changed fields.
func changedFields(before, after *ContactsPage) []string {
	fields := []string{}
	add := func(name string, changed bool) {
		if changed {
			fields = append(fields, name)
		}
	}
	add("office_hours", !slices.Equal(before.OfficeHours, after.OfficeHours))
	add("office_note", before.OfficeNote != after.OfficeNote)
	add("directions_html", before.DirectionsHTML != after.DirectionsHTML)
	add("outreach_html", before.OutreachHTML != after.OutreachHTML)
	return fields
}
