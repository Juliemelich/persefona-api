// Package richtext holds the HTML allowlists shared by the API and the admin
// TipTap editor and repairs broken markup before it is stored. Each profile is a binding contract: the editor may only
// produce what its profile keeps, and both sides change together.
package richtext

import (
	"html"
	"strings"

	"github.com/microcosm-cc/bluemonday"
)

// The policies are built once and never modified afterwards. bluemonday
// policies are not safe to edit concurrently, but a fully built policy is safe
// to use from multiple goroutines, so they stay unexported and are only ever
// used through Sanitize.
var (
	// articlePolicy is the strict allowlist for article bodies: p, br, strong,
	// em, h2, h3, ul, ol, li and blockquote. Only href is allowed, only on a,
	// and only with the http, https and mailto schemes (relative URLs are
	// rejected). Everything else is stripped; script and style elements are
	// dropped together with their content.
	articlePolicy = newArticlePolicy()

	// aboutPolicy is the "Kdo jsme" text profile, a strict subset of
	// articlePolicy without h2, h3, ul, ol, li and blockquote: p, br, strong,
	// em and a[href] with the same schemes. The text is set in two columns on
	// the website, where headings, lists and quotes would break the layout.
	// Whatever this policy keeps, articlePolicy keeps unchanged.
	aboutPolicy = newAboutPolicy()

	// listPolicy is the "text with lists" profile, a strict subset of
	// articlePolicy without h2, h3 and blockquote: p, br, strong, em, ul, ol,
	// li and a[href] with the same schemes. The text is shown under a heading
	// of the page or inside a dialog, where headings from the editor would
	// break the outline. Whatever this policy keeps, articlePolicy keeps
	// unchanged.
	listPolicy = newListPolicy()

	// textPolicy strips every tag. Stripped tags are replaced by a space so
	// that "<h2>a</h2><h3>b</h3>" yields two words instead of "ab".
	textPolicy = bluemonday.StrictPolicy().AddSpaceWhenStrippingTag(true)
)

func newArticlePolicy() *bluemonday.Policy {
	p := bluemonday.NewPolicy()
	p.AllowElements("p", "br", "strong", "em", "h2", "h3", "ul", "ol", "li", "blockquote")
	p.AllowAttrs("href").OnElements("a")
	p.AllowURLSchemes("http", "https", "mailto")
	return p
}

func newAboutPolicy() *bluemonday.Policy {
	p := bluemonday.NewPolicy()
	p.AllowElements("p", "br", "strong", "em")
	p.AllowAttrs("href").OnElements("a")
	p.AllowURLSchemes("http", "https", "mailto")
	return p
}

func newListPolicy() *bluemonday.Policy {
	p := bluemonday.NewPolicy()
	p.AllowElements("p", "br", "strong", "em", "ul", "ol", "li")
	p.AllowAttrs("href").OnElements("a")
	p.AllowURLSchemes("http", "https", "mailto")
	return p
}

// SanitizeListHTML applies the "text with lists" allowlist at write time and
// repairs broken markup, see clean.
func SanitizeListHTML(s string) (string, error) {
	return clean(listPolicy, s)
}

// SanitizeAboutHTML applies the "Kdo jsme" text allowlist at write time and
// repairs broken markup, see clean.
func SanitizeAboutHTML(s string) (string, error) {
	return clean(aboutPolicy, s)
}

// SanitizeArticleHTML applies the article body allowlist. It runs at write
// time on every supplied content_html, so stored HTML is always sanitized and
// well formed, see clean. It returns ErrUnstableHTML for markup that cannot be
// repaired.
func SanitizeArticleHTML(s string) (string, error) {
	return clean(articlePolicy, s)
}

// PlainText returns the visible text of an HTML fragment with tags removed
// and entities decoded.
func PlainText(s string) string {
	return html.UnescapeString(textPolicy.Sanitize(s))
}

// HasText reports whether the HTML fragment contains any visible text.
func HasText(s string) bool {
	return strings.TrimSpace(PlainText(s)) != ""
}
