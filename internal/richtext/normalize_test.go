package richtext

import (
	"errors"
	"math/rand/v2"
	"strings"
	"testing"
)

var profiles = map[string]func(string) (string, error){
	"article": SanitizeArticleHTML,
	"about":   SanitizeAboutHTML,
	"list":    SanitizeListHTML,
}

func mustSanitize(sanitize func(string) (string, error), s string) string {
	out, err := sanitize(s)
	if err != nil {
		panic(err)
	}
	return out
}

func mustSanitizeArticle(s string) string { return mustSanitize(SanitizeArticleHTML, s) }
func mustSanitizeAbout(s string) string   { return mustSanitize(SanitizeAboutHTML, s) }
func mustSanitizeList(s string) string    { return mustSanitize(SanitizeListHTML, s) }

func TestSanitizeRepairsBrokenMarkupInEveryProfile(t *testing.T) {
	cases := map[string]struct{ in, want string }{
		"unclosed":              {`<p>a <strong>b`, `<p>a <strong>b</strong></p>`},
		"unclosed paragraphs":   {`<p>a<p>b`, `<p>a</p><p>b</p>`},
		"unclosed link":         {`<p><a href="https://e.com">a</p>`, `<p><a href="https://e.com">a</a></p>`},
		"wrong order":           {`<p><strong><em>a</strong>b</em></p>`, `<p><strong><em>a</em></strong><em>b</em></p>`},
		"formatting over block": {`<p><em>a</p>b</em>`, `<p><em>a</em></p><em>b</em>`},
		"paragraph in itself":   {`<p>a<p>b</p>c</p>`, `<p>a</p><p>b</p>c<p></p>`},
		"link in link":          {`<a href="https://a.cz">a<a href="https://b.cz">b</a></a>`, `<a href="https://a.cz">a</a><a href="https://b.cz">b</a>`},
		"stray end tags":        {`a</strong>b</em></a>`, `ab`},
		"self-closing br":       {`<p>a<br/>b</p>`, `<p>a<br>b</p>`},
	}
	for profile, sanitize := range profiles {
		for name, tc := range cases {
			t.Run(profile+"/"+name, func(t *testing.T) {
				got, err := sanitize(tc.in)
				if err != nil || got != tc.want {
					t.Fatalf("sanitize(%q) = %q, %v, want %q", tc.in, got, err, tc.want)
				}
				if again, err := sanitize(got); err != nil || again != got {
					t.Fatalf("a second pass changed %q to %q (%v)", got, again, err)
				}
			})
		}
	}
}

func TestSanitizeRepairsBlocksOfItsProfile(t *testing.T) {
	if got, want := mustSanitizeArticle(`<p>a<h2>b</h2><blockquote>c`), `<p>a</p><h2>b</h2><blockquote>c</blockquote>`; got != want {
		t.Errorf("article: got %q, want %q", got, want)
	}
	for name, sanitize := range map[string]func(string) string{"article": mustSanitizeArticle, "list": mustSanitizeList} {
		if got, want := sanitize(`<ul><li>a<li>b</ul>`), `<ul><li>a</li><li>b</li></ul>`; got != want {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
	}
}

func TestSanitizeKeepsCorrectMarkupByteForByte(t *testing.T) {
	const in = "<p>První &amp; druhý<br>řádek &lt;b&gt;.</p>\n<p></p><p><a href=\"https://e.com/a?b=1&amp;c=2\"><strong>odkaz</strong></a></p>"
	for profile, sanitize := range profiles {
		if got, err := sanitize(in); err != nil || got != in {
			t.Errorf("%s: changed %q to %q (%v)", profile, in, got, err)
		}
	}
}

// Whatever comes in, the stored text is one that another save leaves alone.
func TestSanitizeIsStableForRandomMarkup(t *testing.T) {
	random := rand.New(rand.NewPCG(14, 2026))
	pieces := []string{"x", " ", "&nbsp;", "&", "<br>", `<a href="https://e.com">`, "</a>", "<div>", "</div>"}
	for _, tag := range []string{"p", "strong", "em", "h2", "h3", "ul", "ol", "li", "blockquote"} {
		pieces = append(pieces, "<"+tag+">", "</"+tag+">")
	}
	for range 20_000 {
		var b strings.Builder
		for range 1 + random.IntN(30) {
			b.WriteString(pieces[random.IntN(len(pieces))])
		}
		for profile, sanitize := range profiles {
			first, err := sanitize(b.String())
			if err != nil {
				t.Fatalf("%s: %q: %v", profile, b.String(), err)
			}
			if second, err := sanitize(first); err != nil || second != first {
				t.Fatalf("%s: %q gave %q, then %q (%v)", profile, b.String(), first, second, err)
			}
		}
	}
}

func TestUntilStableGivesUpAfterTheLastPass(t *testing.T) {
	// Each pass removes one character, so n characters take n passes and one
	// more that confirms the result.
	shorten := func(passes *int) func(string) (string, error) {
		return func(s string) (string, error) {
			*passes++
			return strings.TrimPrefix(s, "x"), nil
		}
	}
	passes := 0
	if got, err := untilStable(strings.Repeat("x", maxNormalizePasses-1), shorten(&passes)); err != nil || got != "" || passes != maxNormalizePasses {
		t.Fatalf("got %q, %v after %d passes", got, err, passes)
	}
	passes = 0
	if got, err := untilStable(strings.Repeat("x", maxNormalizePasses), shorten(&passes)); !errors.Is(err, ErrUnstableHTML) || got != "" || passes != maxNormalizePasses {
		t.Fatalf("expected ErrUnstableHTML after %d passes, got %q, %v after %d", maxNormalizePasses, got, err, passes)
	}
}

// The parser refuses extreme nesting, a real input that cannot be repaired.
func TestSanitizeRefusesMarkupItCannotRepair(t *testing.T) {
	for profile, sanitize := range profiles {
		if got, err := sanitize(strings.Repeat("<em>", 600) + "x"); !errors.Is(err, ErrUnstableHTML) || got != "" {
			t.Errorf("%s: expected ErrUnstableHTML, got %d bytes, %v", profile, len(got), err)
		}
	}
}
