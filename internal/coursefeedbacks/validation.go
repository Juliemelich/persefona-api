package coursefeedbacks

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

// Limits in Unicode characters. The course limit is that of a course title.
const (
	maxQuoteLength     = 400
	maxSignatureLength = 80
	maxCourseLength    = 120

	// minConsentYear is the earlier of the two founding years of the
	// organisation; it only catches typing errors.
	minConsentYear = 2005
	// pragueOffset is the largest offset of Czech time from UTC. A consent
	// given today in Czechia must pass after local midnight.
	pragueOffset = 2 * time.Hour
)

// The admin translates every message to Czech.
const (
	quoteRequiredMessage    = "Quote is required."
	consentDateMessage      = "Date must be in the format YYYY-MM-DD."
	consentDateRangeMessage = "Date must be between 2005 and today."
	consentFormMessage      = "Form must be paper, email or online_form."
	consentDateNeeded       = "Date of the consent is required."
	consentFormNeeded       = "Form of the consent is required."
	signatureNeeded         = "Signature is required for publishing."
	courseNeeded            = "Course is required for publishing."
	consentNeeded           = "Confirm the written consent to exactly this text."
	consentNeededForChange  = "The text changed. Confirm the written consent to the new wording."
	orderMessage            = "Must list every feedback exactly once."
	nullByteMessage         = "Must not contain control characters."
)

// fieldErrors collects the errors of one request.
type fieldErrors []domain.ValidationError

func (e *fieldErrors) add(field, message string) {
	*e = append(*e, domain.ValidationError{Field: field, Message: message})
}

func (e fieldErrors) err() error {
	if len(e) == 0 {
		return nil
	}
	return &ValidationError{Errors: e}
}

// PrepareInput validates and normalizes a request as a draft, reporting all
// field errors at once. Whatever the constraints of the table would refuse is
// refused here first.
func PrepareInput(raw RawInput, now time.Time) (Input, error) {
	var errs fieldErrors
	text := func(field, value string, limit int) string {
		value = squashSpaces(value)
		if utf8.RuneCountInString(value) > limit {
			errs.add(field, fmt.Sprintf("Must not exceed %d characters.", limit))
		}
		if strings.ContainsRune(value, 0) {
			errs.add(field, nullByteMessage)
		}
		return value
	}
	out := Input{
		Texts: Texts{
			Quote:     text("quote", raw.Quote, maxQuoteLength),
			Signature: text("signature", raw.Signature, maxSignatureLength),
			Course:    text("course", raw.Course, maxCourseLength),
		},
		ConfirmConsent: raw.ConfirmConsent,
	}
	if out.Quote == "" {
		errs.add("quote", quoteRequiredMessage)
	}

	if raw.ConsentGivenOn != nil {
		date, err := time.Parse(time.DateOnly, *raw.ConsentGivenOn)
		switch {
		case err != nil:
			errs.add("consent_given_on", consentDateMessage)
		case date.Year() < minConsentYear || date.After(now.UTC().Add(pragueOffset)):
			errs.add("consent_given_on", consentDateRangeMessage)
		default:
			out.ConsentGivenOn = &date
		}
	}

	if raw.ConsentForm != nil {
		form := ConsentForm(*raw.ConsentForm)
		if form.valid() {
			out.ConsentForm = &form
		} else {
			errs.add("consent_form", consentFormMessage)
		}
	}
	if out.confirmsConsent() {
		if raw.ConsentGivenOn == nil {
			errs.add("consent_given_on", consentDateNeeded)
		}
		if raw.ConsentForm == nil {
			errs.add("consent_form", consentFormNeeded)
		}
	}
	return out, errs.err()
}

// checkUpdate reports why in cannot replace current: a confirmed consent needs
// its date and form, and a published quote must stay publishable.
func checkUpdate(current *Feedback, in Input) error {
	confirmed := in.consentAfter(current)
	var errs fieldErrors
	if confirmed && in.ConsentGivenOn == nil {
		errs.add("consent_given_on", consentDateNeeded)
	}
	if confirmed && in.ConsentForm == nil {
		errs.add("consent_form", consentFormNeeded)
	}
	if current.PublishedAt != nil {
		message := consentNeeded
		if current.Texts != in.Texts {
			message = consentNeededForChange
		}
		errs = append(errs, publishErrors(in.Texts, confirmed, message)...)
	}
	return errs.err()
}

// publishable reports why a quote cannot be public: a text is missing or
// still contains the working text marker, or the consent is not confirmed.
func publishable(t Texts, consentConfirmed bool) error {
	return publishErrors(t, consentConfirmed, consentNeeded).err()
}

func publishErrors(t Texts, consentConfirmed bool, consentMessage string) fieldErrors {
	var errs fieldErrors
	check := func(field, value, neededMessage string) {
		if value == "" {
			errs.add(field, neededMessage)
		} else if translation.HasWorkingTextMarker(value) {
			errs.add(field, translation.MsgWorkingText)
		}
	}
	check("quote", t.Quote, quoteRequiredMessage)
	check("signature", t.Signature, signatureNeeded)
	check("course", t.Course, courseNeeded)
	if !consentConfirmed {
		errs.add("consent_confirmed", consentMessage)
	}
	return errs
}

// changedFields lists the names (never the values) of changed fields.
func changedFields(before *Feedback, after Input) []string {
	fields := []string{}
	add := func(name string, changed bool) {
		if changed {
			fields = append(fields, name)
		}
	}
	add("quote", before.Quote != after.Quote)
	add("signature", before.Signature != after.Signature)
	add("course", before.Course != after.Course)
	add("consent_given_on", formatDate(before.ConsentGivenOn) != formatDate(after.ConsentGivenOn))
	add("consent_form", formOf(before.ConsentForm) != formOf(after.ConsentForm))
	add("consent_confirmed", (before.ConsentConfirmedAt != nil) != after.consentAfter(before))
	return fields
}

func formOf(f *ConsentForm) ConsentForm {
	if f == nil {
		return ""
	}
	return *f
}

func formatDate(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.Format(time.DateOnly)
}

// parseOrder turns the submitted IDs into numbers. A missing list, an ID that
// is not a positive decimal INT or one listed twice is a malformed request;
// whether the list matches the stored quotes is checked later under lock.
func parseOrder(raw []string) ([]int, error) {
	invalid := &ValidationError{Errors: []domain.ValidationError{{Field: "ids", Message: orderMessage}}}
	if raw == nil {
		return nil, invalid
	}
	ids := make([]int, 0, len(raw))
	for _, s := range raw {
		id, err := strconv.ParseInt(s, 10, 32)
		if err != nil || id < 1 || strconv.FormatInt(id, 10) != s || slices.Contains(ids, int(id)) {
			return nil, invalid
		}
		ids = append(ids, int(id))
	}
	return ids, nil
}

// squashSpaces trims a text and joins runs of whitespace, line breaks
// included: the website shows every text in one paragraph.
func squashSpaces(s string) string { return strings.Join(strings.Fields(s), " ") }
