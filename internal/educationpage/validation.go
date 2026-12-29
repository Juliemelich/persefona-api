package educationpage

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Juliemelich/persefona-api/internal/translation"
)

// Limits in Unicode characters. maxSteps fits two rows of the four-column
// grid of the website.
const (
	maxSteps           = 8
	maxStepTitleLength = 60
	maxStepTextLength  = 400
	maxPhotoAltLength  = 300
)

// The admin translates every message to Czech.
const (
	nullMessage             = "Must not be null."
	titleRequiredMessage    = "Title is required."
	textRequiredMessage     = "Text is required."
	duplicateTitleMessage   = "Duplicate title."
	photoAltRequiredMessage = "Alt text is required for the photo."
	photoAltWithoutPhoto    = "Alt text can be saved only with a photo."
	contentNeededMessage    = "Add at least one item or a photo before publishing."
	contentPublishedMessage = "A published page needs at least one item or a photo."
)

// apply validates p against the locked page, merges the sent fields into a
// copy and reports all field errors at once. A published page must stay
// publishable, because whatever is saved is public at once.
func apply(current *EducationPage, p Patch) (*EducationPage, error) {
	next := *current
	var errs fieldErrors
	for _, field := range p.Nulls {
		errs.add(field, nullMessage)
	}
	if p.Steps != nil {
		next.Steps = prepareSteps(*p.Steps, &errs)
	}
	if p.PhotoAlt != nil {
		next.PhotoAlt = strings.TrimSpace(*p.PhotoAlt)
		if next.PhotoKey != nil {
			checkPhotoAlt(next.PhotoAlt, &errs)
		} else if next.PhotoAlt != "" {
			errs.add("photo_alt", photoAltWithoutPhoto)
		}
	}
	if err := errs.err(); err != nil {
		return nil, err
	}
	if next.PublishedAt != nil {
		return &next, publishable(&next, contentPublishedMessage)
	}
	return &next, nil
}

// prepareSteps trims and checks every item, keeping the order. A too long
// list is reported once on steps.
func prepareSteps(in []Step, errs *fieldErrors) []Step {
	if len(in) > maxSteps {
		errs.add("steps", fmt.Sprintf("Must not contain more than %d items.", maxSteps))
		return []Step{}
	}
	out := make([]Step, 0, len(in))
	for i, s := range in {
		field := fmt.Sprintf("steps[%d]", i)
		step := Step{Title: squashSpaces(s.Title), Text: strings.TrimSpace(s.Text)}
		switch {
		case step.Title == "":
			errs.add(field+".title", titleRequiredMessage)
		case utf8.RuneCountInString(step.Title) > maxStepTitleLength:
			errs.add(field+".title", fmt.Sprintf("Must not exceed %d characters.", maxStepTitleLength))
		case slices.ContainsFunc(out, func(earlier Step) bool { return strings.EqualFold(earlier.Title, step.Title) }):
			// The website uses the titles as {#each} keys.
			errs.add(field+".title", duplicateTitleMessage)
		}
		switch {
		case step.Text == "":
			errs.add(field+".text", textRequiredMessage)
		case utf8.RuneCountInString(step.Text) > maxStepTextLength:
			errs.add(field+".text", fmt.Sprintf("Must not exceed %d characters.", maxStepTextLength))
		}
		out = append(out, step)
	}
	return out
}

func checkPhotoAlt(alt string, errs *fieldErrors) {
	if alt == "" {
		errs.add("photo_alt", photoAltRequiredMessage)
	} else if utf8.RuneCountInString(alt) > maxPhotoAltLength {
		errs.add("photo_alt", fmt.Sprintf("Must not exceed %d characters.", maxPhotoAltLength))
	}
}

// publishable reports why the page cannot be public: there is nothing to
// show, or a text still contains the working text marker.
func publishable(p *EducationPage, emptyMessage string) error {
	var errs fieldErrors
	if len(p.Steps) == 0 && p.PhotoKey == nil {
		errs.add("steps", emptyMessage)
	}
	check := func(field, text string) {
		if translation.HasWorkingTextMarker(text) {
			errs.add(field, translation.MsgWorkingText)
		}
	}
	for i, s := range p.Steps {
		check(fmt.Sprintf("steps[%d].title", i), s.Title)
		check(fmt.Sprintf("steps[%d].text", i), s.Text)
	}
	check("photo_alt", p.PhotoAlt)
	return errs.err()
}

// changedFields lists the names (never the values) of changed fields.
func changedFields(before, after *EducationPage) []string {
	fields := []string{}
	if !slices.Equal(before.Steps, after.Steps) {
		fields = append(fields, "steps")
	}
	if before.PhotoAlt != after.PhotoAlt {
		fields = append(fields, "photo_alt")
	}
	return fields
}

// squashSpaces trims a one-line text and joins runs of whitespace.
func squashSpaces(s string) string { return strings.Join(strings.Fields(s), " ") }
