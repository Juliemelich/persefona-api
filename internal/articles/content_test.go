package articles

import (
	"strings"
	"testing"
)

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
