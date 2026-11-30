package articles

import (
	"strings"
	"sync"
	"testing"
)

func TestSanitizeContentHTMLKeepsAllowedFormattingAndLinks(t *testing.T) {
	cases := []string{
		`<h2>Heading</h2>`,
		`<h3>Sub</h3>`,
		`<strong>strong</strong> <em>em</em>`,
		`<p>Paragraph<br>continued</p>`,
		`<blockquote>Quoted text</blockquote>`,
		`<ul><li>one</li></ul><ol><li>two</li></ol>`,
		`<a href="https://example.com/a?b=c">https</a>`,
		`<a href="http://example.com">http</a>`,
		`<a href="mailto:info@example.com">mail</a>`,
	}
	for _, in := range cases {
		if got := SanitizeContentHTML(in); got != in {
			t.Errorf("expected %q to survive unchanged, got %q", in, got)
		}
	}
}

func TestSanitizeContentHTMLKeepsArticleBlockMarkup(t *testing.T) {
	cases := []string{
		`<p>Paragraph</p>`,
		`<p>First<br>second</p>`,
		`<blockquote>Quoted text</blockquote>`,
	}
	for _, in := range cases {
		if got := SanitizeContentHTML(in); got != in {
			t.Errorf("expected %q to survive unchanged, got %q", in, got)
		}
	}
}

// The allowlist is a contract shared with the admin TipTap configuration, so
// it is pinned exactly: every allowed element survives without attributes and
// every element outside the list is unwrapped to its text.
func TestSanitizeContentHTMLEnforcesExactAllowlist(t *testing.T) {
	allowed := []string{"p", "strong", "em", "h2", "h3", "ul", "ol", "li", "blockquote"}
	for _, el := range allowed {
		in := `<` + el + ` class="c" id="i" style="color:red" title="t" data-x="y" cite="https://e.com">x</` + el + `>`
		want := `<` + el + `>x</` + el + `>`
		if got := SanitizeContentHTML(in); got != want {
			t.Errorf("SanitizeContentHTML(%q) = %q, want %q", in, got, want)
		}
	}
	if got := SanitizeContentHTML(`a<br class="c" style="x">b`); got != `a<br>b` {
		t.Errorf("expected br without attributes, got %q", got)
	}

	disallowed := []string{"b", "i", "u", "s", "del", "code", "pre", "span", "div", "h1", "h4", "h5", "h6", "sub", "sup", "mark", "section", "article", "table", "font", "label"}
	for _, el := range disallowed {
		in := `<` + el + `>x</` + el + `>`
		if got := SanitizeContentHTML(in); got != "x" {
			t.Errorf("SanitizeContentHTML(%q) = %q, want %q", in, got, "x")
		}
	}
	for _, in := range []string{`<img src="https://e.com/a.png" alt="a">x`, `<hr>x`, `<input value="v">x`, `<object data="https://e.com"></object>x`, `<embed src="https://e.com">x`} {
		if got := SanitizeContentHTML(in); got != "x" {
			t.Errorf("SanitizeContentHTML(%q) = %q, want %q", in, got, "x")
		}
	}
}

func TestSanitizeContentHTMLLinkRules(t *testing.T) {
	cases := map[string]struct{ in, want string }{
		"anchor without href": {`<a>x</a>`, `x`},
		"anchor name only":    {`<a name="n">x</a>`, `x`},
		"no rel is injected":  {`<a href="https://e.com">x</a>`, `<a href="https://e.com">x</a>`},
		"uppercase https":     {`<a href="HTTPS://e.com">x</a>`, `<a href="https://e.com">x</a>`},
		"tel scheme":          {`<a href="tel:+420123">x</a>`, `x`},
		"fragment only":       {`<a href="#top">x</a>`, `x`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if got := SanitizeContentHTML(tc.in); got != tc.want {
				t.Fatalf("SanitizeContentHTML(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

// Placeholder articles join paragraphs with a newline; the newline must
// survive so seeded content stays byte-identical.
func TestSanitizeContentHTMLKeepsParagraphSequenceVerbatim(t *testing.T) {
	in := "<p>Pro řadu lidí — první krok.</p>\n<p>Druhý odstavec, 4.–15. srpna.</p>"
	if got := SanitizeContentHTML(in); got != in {
		t.Fatalf("expected paragraphs to survive unchanged, got %q", got)
	}
}

func TestSanitizeContentHTMLRemovesUnsafeMarkup(t *testing.T) {
	cases := map[string]struct{ in, want string }{
		"script with content": {`<h2>T</h2><script>alert(1)</script>`, `<h2>T</h2>`},
		"style with content":  {`<style>body{}</style><strong>x</strong>`, `<strong>x</strong>`},
		"iframe":              {`<iframe src="https://evil.example"></iframe>ok`, `ok`},
		"img onerror":         {`<img src=x onerror="alert(1)">ok`, `ok`},
		"event handler":       {`<strong onclick="alert(1)">x</strong>`, `<strong>x</strong>`},
		"style attribute":     {`<em style="color:red">x</em>`, `<em>x</em>`},
		"class and id":        {`<h2 class="c" id="i">x</h2>`, `<h2>x</h2>`},
		"disallowed tags":     {`<b>bold</b><i>italic</i><div>div</div><h1>h1</h1><h4>h4</h4><span>s</span>`, `bolditalicdivh1h4s`},
		"javascript scheme":   {`<a href="javascript:alert(1)">x</a>`, `x`},
		"data scheme":         {`<a href="data:text/html;base64,PHNjcmlwdD4=">x</a>`, `x`},
		"vbscript scheme":     {`<a href="vbscript:msgbox(1)">x</a>`, `x`},
		"ftp scheme":          {`<a href="ftp://example.com">x</a>`, `x`},
		"relative url":        {`<a href="/relative">x</a>`, `x`},
		"protocol relative":   {`<a href="//evil.example">x</a>`, `x`},
		"target and rel":      {`<a href="https://e.com" target="_blank" rel="noopener">x</a>`, `<a href="https://e.com">x</a>`},
		"other attrs on a":    {`<a href="https://e.com" title="t" onclick="x()">x</a>`, `<a href="https://e.com">x</a>`},
		"href on other tag":   {`<strong href="https://e.com">x</strong>`, `<strong>x</strong>`},
		"html comment":        {`<!-- secret --><strong>x</strong>`, `<strong>x</strong>`},
		"encoded javascript":  {`<a href="&#106;avascript:alert(1)">x</a>`, `x`},
		"mixed case scheme":   {`<a href="JaVaScRiPt:alert(1)">x</a>`, `x`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if got := SanitizeContentHTML(tc.in); got != tc.want {
				t.Fatalf("SanitizeContentHTML(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestSanitizeContentHTMLIsSafeForConcurrentUse(t *testing.T) {
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if got := SanitizeContentHTML(`<strong onclick="x">ok</strong><script>x</script>`); got != `<strong>ok</strong>` {
				t.Errorf("unexpected %q", got)
			}
		}()
	}
	wg.Wait()
}

func TestDefaultReadingMinutes(t *testing.T) {
	words := func(n int) string { return strings.TrimSpace(strings.Repeat("slovo ", n)) }
	cases := map[string]struct {
		html string
		want int
	}{
		"empty is minimum one":     {"", 1},
		"tags only":                {"<h2></h2><b></b>", 1},
		"200 words":                {words(200), 1},
		"201 words rounds up":      {words(201), 2},
		"400 words":                {"<ul><li>" + words(400) + "</li></ul>", 2},
		"tags separate words":      {"<h2>" + words(100) + "</h2><h3>" + words(101) + "</h3>", 2},
		"attributes are not words": {`<a href="https://example.com/a b c d">` + words(200) + `</a>`, 1},
		"nbsp separates words":     {strings.Repeat("a&nbsp;", 201), 2},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if got := DefaultReadingMinutes(tc.html); got != tc.want {
				t.Fatalf("DefaultReadingMinutes = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestHasText(t *testing.T) {
	if HasText("<strong> </strong><h2>&nbsp;</h2>") {
		t.Fatal("markup without text must not count as content")
	}
	if !HasText("<strong>x</strong>") {
		t.Fatal("expected text")
	}
}
