package richtext

import "testing"

func TestSanitizeListHTMLKeepsAllowedMarkup(t *testing.T) {
	cases := []string{
		`<p>Paragraph<br>continued</p>`,
		`<p><strong>strong</strong> <em>em</em></p>`,
		`<p><a href="https://example.com/a?b=c">https</a></p>`,
		`<p><a href="http://example.com">http</a></p>`,
		`<p><a href="mailto:info@example.com">mail</a></p>`,
		`<ul><li>jedna</li><li><p>dvě</p></li></ul>`,
		`<ol><li>jedna<ul><li>vnořená</li></ul></li></ol>`,
		"<p>První — 2007.</p>\n<p>Druhý.</p>",
	}
	for _, in := range cases {
		if got := mustSanitizeList(in); got != in {
			t.Errorf("expected %q to survive unchanged, got %q", in, got)
		}
	}
}

// The subset is a contract shared with the admin TipTap configuration of the
// "text with lists" editors, so it is pinned exactly: the article-only
// elements are unwrapped to their text.
func TestSanitizeListHTMLEnforcesExactAllowlist(t *testing.T) {
	for _, el := range []string{"p", "strong", "em", "ul", "ol", "li"} {
		in := `<` + el + ` class="c" id="i" style="color:red" title="t">x</` + el + `>`
		want := `<` + el + `>x</` + el + `>`
		if got := mustSanitizeList(in); got != want {
			t.Errorf("SanitizeListHTML(%q) = %q, want %q", in, got, want)
		}
	}
	for _, el := range []string{"h2", "h3", "blockquote", "h1", "b", "i", "u", "span", "div"} {
		in := `<` + el + `>x</` + el + `>`
		if got := mustSanitizeList(in); got != "x" {
			t.Errorf("SanitizeListHTML(%q) = %q, want %q", in, got, "x")
		}
	}
	if got := mustSanitizeList(`<h2>Nadpis</h2><ul><li>a</li></ul>`); got != `Nadpis<ul><li>a</li></ul>` {
		t.Errorf("expected only the heading unwrapped, got %q", got)
	}
}

func TestSanitizeListHTMLLinkRules(t *testing.T) {
	cases := map[string]struct{ in, want string }{
		"relative url":      {`<a href="/vyrocni-zpravy">zprávy</a>`, `zprávy`},
		"protocol relative": {`<a href="//evil.example">x</a>`, `x`},
		"fragment only":     {`<a href="#top">x</a>`, `x`},
		"tel scheme":        {`<a href="tel:+420123">x</a>`, `x`},
		"javascript scheme": {`<a href="javascript:alert(1)">x</a>`, `x`},
		"target and rel":    {`<a href="https://e.com" target="_blank" rel="noopener">x</a>`, `<a href="https://e.com">x</a>`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if got := mustSanitizeList(tc.in); got != tc.want {
				t.Fatalf("SanitizeListHTML(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestSanitizeListHTMLRemovesUnsafeMarkup(t *testing.T) {
	cases := map[string]struct{ in, want string }{
		"script": {`<p>T</p><script>alert(1)</script>`, `<p>T</p>`},
		"style":  {`<style>p{}</style><p>x</p>`, `<p>x</p>`},
		"img":    {`<img src=x onerror="alert(1)">ok`, `ok`},
		"event":  {`<strong onclick="alert(1)">x</strong>`, `<strong>x</strong>`},
		"iframe": {`<iframe src="https://evil.example"></iframe>ok`, `ok`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if got := mustSanitizeList(tc.in); got != tc.want {
				t.Fatalf("SanitizeListHTML(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

// Whatever the subset keeps, the article sanitizer keeps unchanged.
func TestSanitizeListHTMLIsSubsetOfArticleProfile(t *testing.T) {
	inputs := []string{
		`<p>a<br>b</p>`,
		`<p><strong>s</strong><em>e</em></p>`,
		`<p><a href="https://e.com/x?y=1&amp;z=2">l</a> <a href="mailto:a@b.cz">m</a></p>`,
		`<h2>h</h2><ul><li>x</li></ul><blockquote>q</blockquote>`,
		`<p class="c">x</p><a href="/rel">r</a><script>s</script>`,
		"<p>První — 2007.</p>\n<p>Druhý&nbsp;odstavec &amp; &lt;b&gt;</p>",
	}
	for _, in := range inputs {
		list := mustSanitizeList(in)
		if got := mustSanitizeArticle(list); got != list {
			t.Errorf("article profile changed list output %q to %q", list, got)
		}
	}
}
