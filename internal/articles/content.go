package articles

import (
	"html"
	"strings"

	"github.com/microcosm-cc/bluemonday"
)

// wordsPerMinute is the reading speed used for the default reading time.
const wordsPerMinute = 200

// Both policies are built once and never modified afterwards. bluemonday
// policies are not safe to edit concurrently, but a fully built policy is safe
// to use from multiple goroutines, so they stay unexported and are only ever
// used through Sanitize.
var (
	// contentPolicy is the strict allowlist for article bodies: p, br, strong,
	// em, h2, h3, ul, ol, li and blockquote. Only href is allowed, only on a,
	// and only with the http, https and mailto schemes (relative URLs are
	// rejected). Everything else is stripped; script and style elements are
	// dropped together with their content.
	contentPolicy = newContentPolicy()

	// textPolicy strips every tag. Stripped tags are replaced by a space so
	// that "<h2>a</h2><h3>b</h3>" yields two words instead of "ab".
	textPolicy = bluemonday.StrictPolicy().AddSpaceWhenStrippingTag(true)
)

func newContentPolicy() *bluemonday.Policy {
	p := bluemonday.NewPolicy()
	p.AllowElements("p", "br", "strong", "em", "h2", "h3", "ul", "ol", "li", "blockquote")
	p.AllowAttrs("href").OnElements("a")
	p.AllowURLSchemes("http", "https", "mailto")
	return p
}

// SanitizeContentHTML applies the article body allowlist. It runs at write
// time on every supplied content_html, so stored HTML is always sanitized.
func SanitizeContentHTML(s string) string {
	return contentPolicy.Sanitize(s)
}

// plainText returns the visible text of an HTML fragment with tags removed and
// entities decoded.
func plainText(s string) string {
	return html.UnescapeString(textPolicy.Sanitize(s))
}

// HasText reports whether the HTML fragment contains any visible text.
func HasText(s string) bool {
	return strings.TrimSpace(plainText(s)) != ""
}

// DefaultReadingMinutes estimates the reading time as
// ceil(words / wordsPerMinute), with a minimum of one minute. Words are
// counted in the text with HTML tags removed.
func DefaultReadingMinutes(s string) int {
	words := len(strings.Fields(plainText(s)))
	minutes := (words + wordsPerMinute - 1) / wordsPerMinute
	return max(minutes, 1)
}
