package courses

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

// Write limits in Unicode characters. They bound every stored value; the
// request body itself is capped separately. title, lead, hours, field, meta
// and program[].no follow the website layout: a title short enough that the
// helpline under it in the detail header stays visible without scrolling on a
// 320 px phone, a one-sentence card text, short tags and a block number that
// does not wrap.
const (
	maxTitleLength        = 120
	maxFieldLength        = 60
	maxHoursLength        = 60
	maxLeadLength         = 300
	maxDetailLeadLength   = 10000
	maxLektorLength       = 2000
	maxMetaItems          = 6
	maxMetaItemLength     = 60
	maxListItems          = 50
	maxListItemLength     = 1000
	maxProgramBlocks      = 50
	maxProgramNoLength    = 4
	maxProgramTitleLength = 300
	maxProgramTextLength  = 5000
)

// courseContent is validated, normalized course content ready to store.
// Arrays are never nil.
type courseContent struct {
	Field      string
	Title      string
	Lead       string
	Hours      string
	Meta       []string
	DetailLead string
	ForWhom    []string
	Outcome    []string
	Program    []ProgramBlock
	Lektor     string
}

// prepareContent trims every value, keeps array order and reports all field
// errors at once. Values are plain text and are otherwise stored unchanged,
// so hours and program[].no stay display strings ("01").
func prepareContent(in Input) (courseContent, error) {
	c := courseContent{
		Field:      strings.TrimSpace(in.Field),
		Title:      strings.TrimSpace(in.Title),
		Lead:       strings.TrimSpace(in.Lead),
		Hours:      strings.TrimSpace(in.Hours),
		DetailLead: strings.TrimSpace(in.DetailLead),
		Lektor:     strings.TrimSpace(in.Lektor),
	}

	errs := []domain.ValidationError{}
	add := func(field, message string) {
		errs = append(errs, domain.ValidationError{Field: field, Message: message})
	}
	tooLong := func(field, value string, limit int) {
		if utf8.RuneCountInString(value) > limit {
			add(field, fmt.Sprintf("Must not exceed %d characters.", limit))
		}
	}
	list := func(field string, items []string, maxItems, maxItemLength int) []string {
		if len(items) > maxItems {
			add(field, fmt.Sprintf("Must not contain more than %d items.", maxItems))
			return []string{}
		}
		out := make([]string, 0, len(items))
		for i, item := range items {
			item = strings.TrimSpace(item)
			name := fmt.Sprintf("%s[%d]", field, i)
			if item == "" {
				add(name, "Item must not be blank.")
			} else if repeatsEarlier(out, item) {
				add(name, duplicateItemMessage)
			}
			tooLong(name, item, maxItemLength)
			out = append(out, item)
		}
		return out
	}

	tooLong("field", c.Field, maxFieldLength)
	if isAllCaps(c.Field) {
		add("field", "Write the field in normal case; the website capitalises it.")
	}
	if c.Title == "" {
		add("title", "Title is required.")
	}
	tooLong("title", c.Title, maxTitleLength)
	tooLong("lead", c.Lead, maxLeadLength)
	tooLong("hours", c.Hours, maxHoursLength)
	c.Meta = list("meta", in.Meta, maxMetaItems, maxMetaItemLength)
	if c.Hours != "" {
		// hours is shown as the first tag already; meta holds only the others.
		for i, item := range c.Meta {
			if sameText(item, c.Hours) {
				add(fmt.Sprintf("meta[%d]", i), "Must not repeat hours.")
			}
		}
	}
	tooLong("detail_lead", c.DetailLead, maxDetailLeadLength)
	c.ForWhom = list("for_whom", in.ForWhom, maxListItems, maxListItemLength)
	c.Outcome = list("outcome", in.Outcome, maxListItems, maxListItemLength)

	c.Program = []ProgramBlock{}
	if len(in.Program) > maxProgramBlocks {
		add("program", fmt.Sprintf("Must not contain more than %d blocks.", maxProgramBlocks))
	} else {
		numbers := make([]string, 0, len(in.Program))
		for i, b := range in.Program {
			b = ProgramBlock{No: strings.TrimSpace(b.No), Title: strings.TrimSpace(b.Title), Text: strings.TrimSpace(b.Text)}
			prefix := fmt.Sprintf("program[%d]", i)
			if b.No == "" {
				add(prefix+".no", "Block number is required.")
			} else if repeatsEarlier(numbers, b.No) {
				add(prefix+".no", duplicateItemMessage)
			}
			numbers = append(numbers, b.No)
			tooLong(prefix+".no", b.No, maxProgramNoLength)
			if b.Title == "" {
				add(prefix+".title", "Block title is required.")
			}
			tooLong(prefix+".title", b.Title, maxProgramTitleLength)
			tooLong(prefix+".text", b.Text, maxProgramTextLength)
			c.Program = append(c.Program, b)
		}
	}

	tooLong("lektor", c.Lektor, maxLektorLength)

	if len(errs) > 0 {
		return courseContent{}, &ValidationError{Errors: errs}
	}
	return c, nil
}

// minAllCapsLetters is the letter count from which an all-uppercase field is
// rejected; shorter abbreviations ("PR") pass.
const minAllCapsLetters = 4

// isAllCaps reports whether v has at least minAllCapsLetters letters and all
// of them are uppercase. The website capitalises the field itself, so stored
// values stay in normal case.
func isAllCaps(v string) bool {
	letters := 0
	for _, r := range v {
		if unicode.IsLetter(r) {
			letters++
		}
	}
	return letters >= minAllCapsLetters && strings.ToUpper(v) == v && strings.ToLower(v) != v
}

// duplicateItemMessage marks the second and later occurrence of an item the
// website uses as an {#each} key.
const duplicateItemMessage = "Duplicate item."

// sameText reports whether two trimmed values are the same text, ignoring
// letter case and runs of whitespace, so near-identical items are caught too.
func sameText(a, b string) bool {
	return strings.EqualFold(strings.Join(strings.Fields(a), " "), strings.Join(strings.Fields(b), " "))
}

// repeatsEarlier reports whether item is the same text as any earlier item.
func repeatsEarlier(earlier []string, item string) bool {
	for _, e := range earlier {
		if sameText(e, item) {
			return true
		}
	}
	return false
}

// CheckSeedContent validates content exactly as a staff create and the
// publish check would. It is for the local development seed, which stores
// courses without the HTTP API.
func CheckSeedContent(in Input) error {
	c, err := prepareContent(in)
	if err != nil {
		return err
	}
	return validateForPublish(c.asCourse())
}

// validateForPublish requires the texts every public card and detail shows
// and at least one program block, so the detail never has an empty "Obsah
// kurzu" section. meta, for_whom and outcome may stay empty. No text may
// contain a working text marker. It applies when
// publishing and to every update of a published course.
func validateForPublish(c *Course) error {
	errs := []domain.ValidationError{}
	for _, f := range []struct{ field, value, label string }{
		{"title", c.Title, "Title"},
		{"field", c.Field, "Field"},
		{"lead", c.Lead, "Lead"},
		{"hours", c.Hours, "Hours"},
		{"detail_lead", c.DetailLead, "Detail lead"},
		{"lektor", c.Lektor, "Lektor"},
	} {
		if strings.TrimSpace(f.value) == "" {
			errs = append(errs, domain.ValidationError{Field: f.field, Message: f.label + " is required for publishing."})
		}
	}
	if len(c.Program) == 0 {
		errs = append(errs, domain.ValidationError{Field: "program", Message: "At least one program block is required for publishing."})
	}
	errs = append(errs, workingTextErrors(c)...)
	if len(errs) > 0 {
		return &ValidationError{Errors: errs}
	}
	return nil
}

// workingTextErrors reports every text that still contains a working text
// marker.
func workingTextErrors(c *Course) []domain.ValidationError {
	errs := []domain.ValidationError{}
	check := func(field, text string) {
		if translation.HasWorkingMarker(text) {
			errs = append(errs, domain.ValidationError{Field: field, Message: translation.MsgWorkingText})
		}
	}
	list := func(field string, items []string) {
		for i, item := range items {
			check(fmt.Sprintf("%s[%d]", field, i), item)
		}
	}
	check("title", c.Title)
	check("field", c.Field)
	check("lead", c.Lead)
	check("hours", c.Hours)
	list("meta", c.Meta)
	check("detail_lead", c.DetailLead)
	list("for_whom", c.ForWhom)
	list("outcome", c.Outcome)
	// A block number is too short to hold a marker.
	for i, b := range c.Program {
		check(fmt.Sprintf("program[%d].title", i), b.Title)
		check(fmt.Sprintf("program[%d].text", i), b.Text)
	}
	check("lektor", c.Lektor)
	return errs
}

// asCourse is the content as the website would show it, for the publish
// check of an update.
func (c courseContent) asCourse() *Course {
	return &Course{
		CourseMinimal: CourseMinimal{Field: c.Field, Title: c.Title, Lead: c.Lead, Hours: c.Hours},
		Meta:          c.Meta,
		DetailLead:    c.DetailLead,
		ForWhom:       c.ForWhom,
		Outcome:       c.Outcome,
		Program:       c.Program,
		Lektor:        c.Lektor,
	}
}

// changedFields lists the names (never the values) of edited fields.
func changedFields(before *AdminCourse, after courseContent) []string {
	fields := []string{}
	add := func(name string, changed bool) {
		if changed {
			fields = append(fields, name)
		}
	}
	add("field", before.Field != after.Field)
	add("title", before.Title != after.Title)
	add("lead", before.Lead != after.Lead)
	add("hours", before.Hours != after.Hours)
	add("meta", !slices.Equal(nonNil(before.Meta), after.Meta))
	add("detail_lead", before.DetailLead != after.DetailLead)
	add("for_whom", !slices.Equal(nonNil(before.ForWhom), after.ForWhom))
	add("outcome", !slices.Equal(nonNil(before.Outcome), after.Outcome))
	add("program", !slices.Equal(before.Program, after.Program))
	add("lektor", before.Lektor != after.Lektor)
	return fields
}

// orderMessage is the ids error of a malformed reorder request.
const orderMessage = "Must list every course exactly once."

// parseOrder turns the submitted course IDs into numbers. A missing list, an
// ID that is not a positive decimal INT or an ID listed twice is a malformed
// request; whether the list matches the current courses is checked later
// under lock.
func parseOrder(raw []string) ([]int, error) {
	invalid := &ValidationError{Errors: []domain.ValidationError{{Field: "ids", Message: orderMessage}}}
	if raw == nil {
		return nil, invalid
	}
	ids := make([]int, 0, len(raw))
	seen := make(map[int]struct{}, len(raw))
	for _, s := range raw {
		id, err := strconv.ParseInt(s, 10, 32)
		if err != nil || id < 1 || strconv.FormatInt(id, 10) != s {
			return nil, invalid
		}
		if _, dup := seen[int(id)]; dup {
			return nil, invalid
		}
		seen[int(id)] = struct{}{}
		ids = append(ids, int(id))
	}
	return ids, nil
}
