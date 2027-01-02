package support

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

// Validation messages. The admin translates each of them to Czech.
const (
	msgNull                = "Must not be null."
	msgTooLongFormat       = "Must not exceed %d characters."
	msgNameRequired        = "Name is required."
	msgNameDuplicate       = "A funder with this name already exists."
	msgTitleRequired       = "Title is required."
	msgPerexRequired       = "Perex is required."
	msgStartsOnRequired    = "Start date is required."
	msgDateInvalid         = "Enter a date as YYYY-MM-DD."
	msgDateRange           = "Date must be between 1990 and 2100."
	msgPeriod              = "End date must not be before the start date."
	msgFunderNotFound      = "Funder not found."
	msgYearRequired        = "Year is required."
	msgYearRange           = "Year must be between 2005 and next year."
	msgYearDuplicate       = "This year already exists."
	msgProjectIDsRequired  = "Project list is required."
	msgTooManyFormat       = "Must not contain more than %d items."
	msgProjectNotFound     = "Project not found."
	msgDuplicate           = "Duplicate item."
	msgPublishNeedsProject = "Add at least one project before publishing."
)

type errorList struct {
	errs []domain.ValidationError
}

func (l *errorList) add(field, message string) {
	l.errs = append(l.errs, domain.ValidationError{Field: field, Message: message})
}

func (l *errorList) err() error {
	if len(l.errs) == 0 {
		return nil
	}
	return &ValidationError{Errors: l.errs}
}

// checkWorkingText reports a text that still contains a working text marker.
func (l *errorList) checkWorkingText(field, text string) {
	if translation.HasWorkingMarker(text) {
		l.add(field, translation.MsgWorkingText)
	}
}

// yearWorkingText reports every text of the year that the website would show
// and that still contains a working text marker: the intro and, per project,
// its texts and those of its funder.
func yearWorkingText(y *SupportYear) error {
	l := &errorList{}
	l.checkWorkingText("intro", y.Intro)
	for i, p := range y.Projects {
		prefix := fmt.Sprintf("projects[%d].", i)
		l.checkWorkingText(prefix+"title", p.Title)
		l.checkWorkingText(prefix+"perex", p.Perex)
		l.checkWorkingText(prefix+"funder_name", deref(p.FunderName))
		l.checkWorkingText(prefix+"funder_logo_alt", deref(p.FunderLogoAlt))
	}
	return l.err()
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func tooLong(s string, limit int) bool {
	return utf8.RuneCountInString(s) > limit
}

func addNulls(l *errorList, nulls []string) {
	for _, field := range nulls {
		l.add(field, msgNull)
	}
}

// ParseFunderRequest validates a funder body. nulls lists fields sent as null
// that must not be null. On create name is required.
func ParseFunderRequest(req domain.FunderRequest, nulls []string, create bool) (FunderInput, error) {
	l := &errorList{}
	addNulls(l, nulls)
	in := FunderInput{}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		switch {
		case name == "":
			l.add("name", msgNameRequired)
		case tooLong(name, maxFunderNameLength):
			l.add("name", fmt.Sprintf(msgTooLongFormat, maxFunderNameLength))
		}
		in.Name = &name
	} else if create && !contains(nulls, "name") {
		l.add("name", msgNameRequired)
	}
	if req.LogoAlt.Set {
		in.LogoAltSet = true
		if req.LogoAlt.Value != nil {
			alt := strings.TrimSpace(*req.LogoAlt.Value)
			if tooLong(alt, maxLogoAltLength) {
				l.add("logo_alt", fmt.Sprintf(msgTooLongFormat, maxLogoAltLength))
			}
			if alt != "" {
				in.LogoAlt = &alt
			}
		}
	}
	return in, l.err()
}

// ParseProjectRequest validates a project body. The period (ends_on not
// before starts_on) and the funder are checked by the service against the
// stored values.
func ParseProjectRequest(req domain.ProjectRequest, nulls []string, create bool) (ProjectInput, error) {
	l := &errorList{}
	addNulls(l, nulls)
	in := ProjectInput{}
	// missing reports a required field absent on create; a null one is
	// already reported as null.
	missing := func(field string) bool {
		return create && !contains(nulls, field)
	}

	if req.Title != nil {
		title := strings.TrimSpace(*req.Title)
		switch {
		case title == "":
			l.add("title", msgTitleRequired)
		case tooLong(title, maxProjectTitleLength):
			l.add("title", fmt.Sprintf(msgTooLongFormat, maxProjectTitleLength))
		}
		in.Title = &title
	} else if missing("title") {
		l.add("title", msgTitleRequired)
	}

	if req.Perex != nil {
		perex := strings.TrimSpace(*req.Perex)
		switch {
		case perex == "":
			l.add("perex", msgPerexRequired)
		case tooLong(perex, maxProjectPerexLength):
			l.add("perex", fmt.Sprintf(msgTooLongFormat, maxProjectPerexLength))
		}
		in.Perex = &perex
	} else if missing("perex") {
		l.add("perex", msgPerexRequired)
	}

	if req.StartsOn != nil {
		if strings.TrimSpace(*req.StartsOn) == "" {
			l.add("starts_on", msgStartsOnRequired)
		} else if d, msg := parseDate(*req.StartsOn); msg != "" {
			l.add("starts_on", msg)
		} else {
			in.StartsOn = &d
		}
	} else if missing("starts_on") {
		l.add("starts_on", msgStartsOnRequired)
	}

	if req.EndsOn.Set {
		in.EndsOnSet = true
		if req.EndsOn.Value != nil && strings.TrimSpace(*req.EndsOn.Value) != "" {
			if d, msg := parseDate(*req.EndsOn.Value); msg != "" {
				l.add("ends_on", msg)
			} else {
				in.EndsOn = &d
			}
		}
	}

	if req.FunderID.Set {
		in.FunderIDSet = true
		if req.FunderID.Value != nil && strings.TrimSpace(*req.FunderID.Value) != "" {
			id, ok := parseID(*req.FunderID.Value)
			if !ok {
				l.add("funder_id", msgFunderNotFound)
			} else {
				in.FunderID = &id
			}
		}
	}

	if in.StartsOn != nil && in.EndsOn != nil && in.EndsOn.Before(*in.StartsOn) {
		l.add("ends_on", msgPeriod)
	}
	return in, l.err()
}

// ParseYearRequest validates a support year body against the year of now.
func ParseYearRequest(req domain.SupportYearRequest, nulls []string, create bool, now time.Time) (YearInput, error) {
	l := &errorList{}
	addNulls(l, nulls)
	in := YearInput{}
	if req.Year != nil {
		if *req.Year < MinYear || *req.Year > now.Year()+1 {
			l.add("year", msgYearRange)
		}
		in.Year = req.Year
	} else if create && !contains(nulls, "year") {
		l.add("year", msgYearRequired)
	}
	if req.Intro != nil {
		intro := strings.TrimSpace(*req.Intro)
		if tooLong(intro, maxIntroLength) {
			l.add("intro", fmt.Sprintf(msgTooLongFormat, maxIntroLength))
		}
		in.Intro = &intro
	}
	return in, l.err()
}

// ParseProjectIDs validates the projects of a year: a list (possibly empty)
// of at most maxProjectsPerYear IDs, each once. A malformed ID is reported
// like a missing project. Errors point at the item (project_ids[3]).
func ParseProjectIDs(raw []string) ([]int, error) {
	if raw == nil {
		return nil, fieldError("project_ids", msgProjectIDsRequired)
	}
	if len(raw) > maxProjectsPerYear {
		return nil, fieldError("project_ids", fmt.Sprintf(msgTooManyFormat, maxProjectsPerYear))
	}
	l := &errorList{}
	ids := make([]int, 0, len(raw))
	seen := make(map[int]bool, len(raw))
	for i, s := range raw {
		field := fmt.Sprintf("project_ids[%d]", i)
		id, ok := parseID(s)
		switch {
		case !ok:
			l.add(field, msgProjectNotFound)
		case seen[id]:
			l.add(field, msgDuplicate)
		default:
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if err := l.err(); err != nil {
		return nil, err
	}
	return ids, nil
}

// parseDate parses YYYY-MM-DD within minDate and maxDate and returns an
// error message for invalid input.
func parseDate(s string) (time.Time, string) {
	d, err := time.Parse(dateLayout, strings.TrimSpace(s))
	if err != nil {
		return time.Time{}, msgDateInvalid
	}
	if d.Before(minDate) || d.After(maxDate) {
		return time.Time{}, msgDateRange
	}
	return d, ""
}

// parseID parses a positive INT ID sent as a string.
func parseID(s string) (int, bool) {
	id, err := strconv.ParseInt(strings.TrimSpace(s), 10, 32)
	if err != nil || id < 1 {
		return 0, false
	}
	return int(id), true
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func formatDate(t time.Time) string {
	return t.Format(dateLayout)
}
