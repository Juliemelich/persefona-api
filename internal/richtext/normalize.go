package richtext

import (
	"errors"
	"strings"

	"github.com/microcosm-cc/bluemonday"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// ErrUnstableHTML means the markup is so broken or so deeply nested that it
// cannot be brought to a stable form. Nothing may be stored then: the browser
// would repair the text differently from the API.
var ErrUnstableHTML = errors.New("HTML cannot be normalized")

// MsgUnstableHTML is the field error of ErrUnstableHTML. The admin translates
// it to Czech.
const MsgUnstableHTML = "The formatting is broken and could not be repaired. Remove the formatting and try again."

// maxNormalizePasses bounds the repair. Correct HTML needs one pass and
// broken HTML has been seen to need at most two repairs and a pass that
// confirms the result.
const maxNormalizePasses = 5

// clean applies the allowlist of policy and closes, reorders and nests the
// tags the way a browser would, until another pass changes nothing. The
// website inserts the text as it is stored; HTML the browser has to repair
// would no longer match what the server rendered, and the whole page,
// including the bar with the helpline, would be drawn again.
func clean(policy *bluemonday.Policy, s string) (string, error) {
	return untilStable(policy.Sanitize(s), func(s string) (string, error) {
		repaired, err := repair(s)
		if err != nil {
			return "", err
		}
		return policy.Sanitize(repaired), nil
	})
}

// untilStable repeats pass until it returns its input.
func untilStable(s string, pass func(string) (string, error)) (string, error) {
	for range maxNormalizePasses {
		next, err := pass(s)
		if err != nil {
			return "", err
		}
		if next == s {
			return s, nil
		}
		s = next
	}
	return "", ErrUnstableHTML
}

// repair parses s with the HTML5 algorithm browsers use, as the content of a
// div, and writes the resulting tree back.
func repair(s string) (string, error) {
	nodes, err := html.ParseFragment(strings.NewReader(s), &html.Node{
		Type:     html.ElementNode,
		Data:     "div",
		DataAtom: atom.Div,
	})
	if err != nil {
		// The only errors of a string reader are the parser's own limits,
		// such as the nesting depth.
		return "", ErrUnstableHTML
	}
	var b strings.Builder
	for _, node := range nodes {
		if err := html.Render(&b, node); err != nil {
			return "", ErrUnstableHTML
		}
	}
	// html.Render writes XHTML style void elements; the editor and the stored
	// texts use <br>. Text and attributes are escaped, so this only matches
	// tags.
	return strings.ReplaceAll(b.String(), "<br/>", "<br>"), nil
}
