package aboutpage

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/richtext"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

// Limits in Unicode characters. The HTML limit bounds the stored value, the
// text limit what the website shows. A value wider than maxStatValueLength
// overflows its column of the website grid (text-5xl); maxStats fits two rows
// of the four-column grid.
const (
	maxTextHTMLLength   = 20000
	maxVisibleTextChars = 6000
	maxStats            = 8
	maxStatValueLength  = 12
	maxStatLabelLength  = 120
	maxPhotoAltLength   = 300
	minStatsYear        = 1990
)

const (
	nbsp = '\u00a0'

	textRequiredMessage     = "Text is required."
	photoAltRequiredMessage = "Alt text is required for the photo."
	duplicateItemMessage    = "Duplicate item."
	statValueCharsMessage   = "Use only digits, spaces and the characters , . % + –."
	statValueDigitMessage   = "Value must contain a digit."
	statsYearNeededMessage  = "Year is required when there are figures."
	nullMessage             = "Must not be null."
)

// apply validates p against the locked page, merges the sent fields into a
// copy and reports all field errors at once. maxYear is the current year + 1.
func apply(current *AboutPage, p Patch, maxYear int) (*AboutPage, error) {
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

	if p.TextHTML != nil {
		text, err := richtext.SanitizeAboutHTML(strings.TrimSpace(*p.TextHTML))
		if err != nil {
			add("text_html", richtext.MsgUnstableHTML)
		} else if !richtext.HasText(text) {
			add("text_html", textRequiredMessage)
		} else if message := textLengthError(text); message != "" {
			add("text_html", message)
		}
		checkMarker("text_html", richtext.PlainText(text))
		next.TextHTML = text
	}

	yearValid := true
	if p.StatsYearSet {
		next.StatsYear = p.StatsYear
		if p.StatsYear != nil && (*p.StatsYear < minStatsYear || *p.StatsYear > maxYear) {
			add("stats_year", fmt.Sprintf("Year must be between %d and %d.", minStatsYear, maxYear))
			yearValid = false
		}
	}

	if p.Stats != nil {
		next.Stats = prepareStats(*p.Stats, add)
		for i, s := range next.Stats {
			checkMarker(fmt.Sprintf("stats[%d].label", i), s.Label)
		}
	}

	if p.PhotoAlt != nil {
		next.PhotoAlt = strings.TrimSpace(*p.PhotoAlt)
		if utf8.RuneCountInString(next.PhotoAlt) > maxPhotoAltLength {
			add("photo_alt", fmt.Sprintf("Must not exceed %d characters.", maxPhotoAltLength))
		} else if next.PhotoAlt == "" && next.PhotoKey != nil {
			add("photo_alt", photoAltRequiredMessage)
		}
		checkMarker("photo_alt", next.PhotoAlt)
	}

	if yearValid && len(next.Stats) > 0 && next.StatsYear == nil {
		add("stats_year", statsYearNeededMessage)
	}

	if len(errs) > 0 {
		return nil, &ValidationError{Errors: errs}
	}
	return &next, nil
}

// textLengthError checks the length limits of a sanitized text, Czech or
// translated; "" means it fits.
func textLengthError(text string) string {
	switch {
	case utf8.RuneCountInString(text) > maxTextHTMLLength:
		return fmt.Sprintf("Must not exceed %d characters of HTML.", maxTextHTMLLength)
	case utf8.RuneCountInString(strings.TrimSpace(richtext.PlainText(text))) > maxVisibleTextChars:
		return fmt.Sprintf("Must not exceed %d characters.", maxVisibleTextChars)
	}
	return ""
}

// prepareStats trims and checks every figure, keeping the order. A too long
// list is reported once on stats and stored as nothing.
func prepareStats(in []Stat, add func(field, message string)) []Stat {
	if len(in) > maxStats {
		add("stats", fmt.Sprintf("Must not contain more than %d items.", maxStats))
		return []Stat{}
	}
	out := make([]Stat, 0, len(in))
	labels := make([]string, 0, len(in))
	for i, s := range in {
		prefix := fmt.Sprintf("stats[%d]", i)
		value := normalizeStatValue(s.Value)
		label := strings.TrimSpace(s.Label)

		switch {
		case value == "":
			add(prefix+".value", "Value is required.")
		case !validStatChars(value):
			add(prefix+".value", statValueCharsMessage)
		case !strings.ContainsAny(value, "0123456789"):
			add(prefix+".value", statValueDigitMessage)
		case utf8.RuneCountInString(value) > maxStatValueLength:
			add(prefix+".value", fmt.Sprintf("Must not exceed %d characters.", maxStatValueLength))
		}

		switch {
		case label == "":
			add(prefix+".label", "Label is required.")
		case utf8.RuneCountInString(label) > maxStatLabelLength:
			add(prefix+".label", fmt.Sprintf("Must not exceed %d characters.", maxStatLabelLength))
		case slices.ContainsFunc(labels, func(e string) bool { return sameText(e, label) }):
			// The website keys the figures by label.
			add(prefix+".label", duplicateItemMessage)
		}
		labels = append(labels, label)
		out = append(out, Stat{Value: value, Label: label})
	}
	return out
}

// normalizeStatValue trims the value and turns a plain space between two
// digits into a non-breaking space, the Czech thousands separator, so
// "2 859" never wraps on the website. Other spaces are kept.
func normalizeStatValue(v string) string {
	r := []rune(strings.TrimSpace(v))
	for i := 1; i < len(r)-1; i++ {
		if r[i] == ' ' && isDigit(r[i-1]) && isDigit(r[i+1]) {
			r[i] = nbsp
		}
	}
	return string(r)
}

// validStatChars allows digits, plain and non-breaking spaces, "," "." "%"
// "+" and the en dash "–". The non-breaking space is what the API stores, so
// the admin sends it back unchanged.
func validStatChars(v string) bool {
	for _, c := range v {
		if !isDigit(c) && !strings.ContainsRune(" \u00a0,.%+–", c) {
			return false
		}
	}
	return true
}

func isDigit(r rune) bool { return r >= '0' && r <= '9' }

// sameText reports whether two trimmed values are the same text, ignoring
// letter case and runs of whitespace, as for course list items.
func sameText(a, b string) bool {
	return strings.EqualFold(strings.Join(strings.Fields(a), " "), strings.Join(strings.Fields(b), " "))
}

// changedFields lists the names (never the values) of changed fields.
func changedFields(before, after *AboutPage) []string {
	fields := []string{}
	add := func(name string, changed bool) {
		if changed {
			fields = append(fields, name)
		}
	}
	add("text_html", before.TextHTML != after.TextHTML)
	add("stats_year", !equalYear(before.StatsYear, after.StatsYear))
	add("stats", !slices.Equal(before.Stats, after.Stats))
	add("photo_alt", before.PhotoAlt != after.PhotoAlt)
	return fields
}

func equalYear(a, b *int) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
