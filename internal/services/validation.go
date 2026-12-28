package services

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/richtext"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

// Limits in Unicode characters, the same in every language. They follow the
// card on the website: a title of two or three lines, a note that fits next
// to the number of the card and short tags.
const (
	maxTitleLength       = 80
	maxEyebrowLength     = 30
	maxDescriptionLength = 400
	maxTags              = 5
	maxTagLength         = 40
	maxDetailLength      = 10000

	// minAllCapsLetters is the letter count from which an all-uppercase
	// eyebrow is rejected; abbreviations pass.
	minAllCapsLetters = 4
)

// The admin translates every message to Czech.
const (
	groupMessage         = "Group must be violence or anger."
	titleRequiredMessage = "Title is required."
	titleTakenMessage    = "Another service of this group has the same title."
	allCapsMessage       = "Write the note in normal case; the website capitalises it."
	blankTagMessage      = "Item must not be blank."
	duplicateTagMessage  = "Duplicate item."
	fieldRequiredMessage = "Field is required."
	orderMessage         = "Must list every service of the group exactly once."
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

// PrepareInput validates and normalizes a Czech service as a draft, reporting
// all field errors at once.
func PrepareInput(in Input) (Input, error) {
	var errs fieldErrors
	if !in.Group.valid() {
		errs.add("group", groupMessage)
	}
	out := Input{Group: in.Group, Content: prepareContent(in.Content, &errs)}
	if out.Title == "" {
		errs.add("title", titleRequiredMessage)
	}
	return out, errs.err()
}

// PrepareTranslation validates and normalizes the texts of a translation as
// a draft, which may be incomplete.
func PrepareTranslation(c Content) (Content, error) {
	var errs fieldErrors
	out := prepareContent(c, &errs)
	return out, errs.err()
}

// prepareContent trims the plain texts and sanitizes the details. Tags are
// never nil in the result.
func prepareContent(c Content, errs *fieldErrors) Content {
	tooLong := func(field, value string, limit int) {
		if utf8.RuneCountInString(value) > limit {
			errs.add(field, fmt.Sprintf("Must not exceed %d characters.", limit))
		}
	}
	out := Content{
		Title:       squashSpaces(c.Title),
		Eyebrow:     squashSpaces(c.Eyebrow),
		Description: strings.TrimSpace(c.Description),
		Tags:        []string{},
	}
	tooLong("title", out.Title, maxTitleLength)
	tooLong("eyebrow", out.Eyebrow, maxEyebrowLength)
	if isAllCaps(out.Eyebrow) {
		errs.add("eyebrow", allCapsMessage)
	}
	tooLong("description", out.Description, maxDescriptionLength)

	if len(c.Tags) > maxTags {
		errs.add("tags", fmt.Sprintf("Must not contain more than %d items.", maxTags))
	} else {
		for i, tag := range c.Tags {
			tag, field := squashSpaces(tag), fmt.Sprintf("tags[%d]", i)
			if tag == "" {
				errs.add(field, blankTagMessage)
			} else if slices.ContainsFunc(out.Tags, func(earlier string) bool { return strings.EqualFold(earlier, tag) }) {
				// The website uses the tags as {#each} keys.
				errs.add(field, duplicateTagMessage)
			}
			tooLong(field, tag, maxTagLength)
			out.Tags = append(out.Tags, tag)
		}
	}

	out.DetailHTML = prepareDetail(c.DetailHTML, errs)
	return out
}

// prepareDetail stores HTML without any visible text, such as "<p></p>" of an
// empty editor, as empty: the website offers details only when there are any.
func prepareDetail(text string, errs *fieldErrors) string {
	text, err := richtext.SanitizeListHTML(strings.TrimSpace(text))
	if err != nil {
		errs.add("detail_html", richtext.MsgUnstableHTML)
		return ""
	}
	if !richtext.HasText(text) {
		return ""
	}
	if utf8.RuneCountInString(text) > maxDetailLength {
		errs.add("detail_html", fmt.Sprintf("Must not exceed %d characters of HTML.", maxDetailLength))
	}
	return text
}

// publishable reports why a text cannot be public: the card would miss its
// title or description, or a field still contains the working text marker of
// its language.
func publishable(c Content, hasMarker func(string) bool) error {
	var errs fieldErrors
	check := func(field, text string) {
		if hasMarker(text) {
			errs.add(field, translation.MsgWorkingText)
		}
	}
	if c.Title == "" {
		errs.add("title", "Title is required for publishing.")
	}
	check("title", c.Title)
	check("eyebrow", c.Eyebrow)
	if c.Description == "" {
		errs.add("description", "Description is required for publishing.")
	}
	check("description", c.Description)
	for i, tag := range c.Tags {
		check(fmt.Sprintf("tags[%d]", i), tag)
	}
	check("detail_html", richtext.PlainText(c.DetailHTML))
	return errs.err()
}

// changedFields lists the names (never the values) of changed texts.
func changedFields(before, after Content) []string {
	fields := []string{}
	add := func(name string, changed bool) {
		if changed {
			fields = append(fields, name)
		}
	}
	add("title", before.Title != after.Title)
	add("eyebrow", before.Eyebrow != after.Eyebrow)
	add("description", before.Description != after.Description)
	add("tags", !slices.Equal(before.Tags, after.Tags))
	add("detail_html", before.DetailHTML != after.DetailHTML)
	return fields
}

// parseOrder turns the submitted IDs into numbers. A missing list, an ID that
// is not a positive decimal INT or one listed twice is a malformed request;
// whether the list matches the group is checked later under lock.
func parseOrder(raw []string) ([]int, error) {
	invalid := fieldError("ids", orderMessage)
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

// squashSpaces trims a one-line text and joins runs of whitespace, so two
// texts that look the same are the same.
func squashSpaces(s string) string { return strings.Join(strings.Fields(s), " ") }

// isAllCaps reports a text written in capitals. The website capitalises the
// eyebrow itself; capitals in the data could be spelled out by a screen
// reader.
func isAllCaps(s string) bool {
	letters := 0
	for _, r := range s {
		if unicode.IsLetter(r) {
			letters++
		}
	}
	return letters >= minAllCapsLetters && strings.ToUpper(s) == s
}
