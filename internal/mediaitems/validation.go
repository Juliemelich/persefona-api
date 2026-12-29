package mediaitems

import (
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

// Limits in Unicode characters.
const (
	maxOutletLength = 60
	maxTitleLength  = 200
	maxKindLength   = 30
	maxURLLength    = 2000

	// minAllCapsLetters is the letter count from which an outlet in capitals
	// is refused. It is one more than for the field of a course, because names
	// such as DVTV are really written so.
	minAllCapsLetters = 5

	// minYear is the earlier of the two founding years of the organisation; it
	// only catches typing errors.
	minYear = 2005
	// pragueOffset is the largest offset of Czech time from UTC. An item
	// published today in Czechia must pass after local midnight.
	pragueOffset = 2 * time.Hour
)

// The admin translates every message to Czech.
const (
	outletRequiredMessage = "Outlet is required."
	titleRequiredMessage  = "Title is required."
	kindRequiredMessage   = "Kind is required."
	dateRequiredMessage   = "Date is required."
	urlRequiredMessage    = "Address is required."
	allCapsMessage        = "Write the outlet in normal case; the website capitalises it."
	controlMessage        = "Must not contain control characters."
	dateMessage           = "Date must be in the format YYYY-MM-DD."
	dateRangeMessage      = "Date must be between 2005 and today."
	urlSchemeMessage      = "Address must start with https://."
	urlMessage            = "Address is not valid."
	urlTakenMessage       = "This address is already in the list."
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

// Prepare validates and normalizes a request, reporting all field errors at
// once. A draft needs every field too: there are only five and all are known
// once somebody has the link.
func Prepare(raw Content, now time.Time) (Content, error) {
	var errs fieldErrors
	text := func(field, value, requiredMessage string, limit int) string {
		// Line breaks included: the website shows every text in one line.
		value = strings.Join(strings.Fields(value), " ")
		switch {
		case value == "":
			errs.add(field, requiredMessage)
		case strings.ContainsFunc(value, unicode.IsControl):
			errs.add(field, controlMessage)
		case utf8.RuneCountInString(value) > limit:
			errs.add(field, tooLongMessage(limit))
		}
		return value
	}
	out := Content{
		Outlet: text("outlet", raw.Outlet, outletRequiredMessage, maxOutletLength),
		Title:  text("title", raw.Title, titleRequiredMessage, maxTitleLength),
		Kind:   text("kind", raw.Kind, kindRequiredMessage, maxKindLength),
		Date:   strings.TrimSpace(raw.Date),
	}
	if isAllCaps(out.Outlet) {
		errs.add("outlet", allCapsMessage)
	}
	if message := checkDate(out.Date, now); message != "" {
		errs.add("date", message)
	}
	address, message := prepareURL(raw.URL)
	if message != "" {
		errs.add("url", message)
	}
	out.URL = address
	return out, errs.err()
}

func tooLongMessage(limit int) string {
	return fmt.Sprintf("Must not exceed %d characters.", limit)
}

func checkDate(value string, now time.Time) string {
	if value == "" {
		return dateRequiredMessage
	}
	date, err := time.Parse(time.DateOnly, value)
	switch {
	case err != nil:
		return dateMessage
	case date.Year() < minYear || date.After(now.UTC().Add(pragueOffset)):
		return dateRangeMessage
	default:
		return ""
	}
}

// prepareURL checks the form of a public https address and returns it with the
// scheme and the host in lower case, the rest as entered. It never opens the
// address. The host must be a plain domain name: a user name in front of it
// could disguise where the link leads, and an IP address, a port or a local
// name is not how a medium publishes.
func prepareURL(raw string) (address, message string) {
	const scheme = "https://"
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", urlRequiredMessage
	}
	if utf8.RuneCountInString(raw) > maxURLLength {
		return raw, tooLongMessage(maxURLLength)
	}
	if len(raw) < len(scheme) || !strings.EqualFold(raw[:len(scheme)], scheme) {
		return raw, urlSchemeMessage
	}
	host, rest := raw[len(scheme):], ""
	if i := strings.IndexAny(host, "/?#"); i >= 0 {
		host, rest = host[:i], host[i:]
	}
	// Browsers read a backslash as a slash and drop line breaks and tabs.
	if !isDomainName(host) || strings.ContainsFunc(rest, func(r rune) bool {
		return r == '\\' || r == utf8.RuneError || unicode.IsSpace(r) || unicode.IsControl(r)
	}) {
		return raw, urlMessage
	}
	address = scheme + strings.ToLower(host) + rest
	if _, err := url.Parse(address); err != nil {
		return raw, urlMessage
	}
	return address, ""
}

// isDomainName accepts a name with at least two labels, also with diacritics.
// The last label must hold a letter, which leaves out IP addresses.
func isDomainName(host string) bool {
	labels := strings.Split(host, ".")
	if len(labels) < 2 || len(host) > 253 {
		return false
	}
	for _, label := range labels {
		if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
		for _, r := range label {
			if r != '-' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
				return false
			}
		}
	}
	return strings.ContainsFunc(labels[len(labels)-1], unicode.IsLetter)
}

// isAllCaps reports a name written in capitals. The website capitalises the
// outlet itself; capitals in the data could be spelled out by a screen reader.
func isAllCaps(s string) bool {
	letters := 0
	for _, r := range s {
		if unicode.IsLetter(r) {
			letters++
		}
	}
	return letters >= minAllCapsLetters && strings.ToUpper(s) == s
}

// publishable reports the fields that still hold the working text marker.
func publishable(c Content) error {
	var errs fieldErrors
	for _, f := range []struct{ name, value string }{{"outlet", c.Outlet}, {"title", c.Title}, {"kind", c.Kind}} {
		if translation.HasWorkingTextMarker(f.value) {
			errs.add(f.name, translation.MsgWorkingText)
		}
	}
	return errs.err()
}

// changedFields lists the names (never the values) of changed fields.
func changedFields(before, after Content) []string {
	fields := []string{}
	for _, f := range []struct{ name, before, after string }{
		{"outlet", before.Outlet, after.Outlet},
		{"title", before.Title, after.Title},
		{"date", before.Date, after.Date},
		{"kind", before.Kind, after.Kind},
		{"url", before.URL, after.URL},
	} {
		if f.before != f.after {
			fields = append(fields, f.name)
		}
	}
	return fields
}
