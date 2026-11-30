package articles

import (
	"strings"
	"testing"
)

func TestSlugify(t *testing.T) {
	cases := map[string]string{
		"Hello World": "hello-world",
		"  Příliš žluťoučký kůň úpěl ďábelské ódy  ": "prilis-zlutoucky-kun-upel-dabelske-ody",
		"ŘEŠENÍ: 100 % & víc!":                       "reseni-100-vic",
		"Ärger über Straße":                          "arger-uber-strasse",
		"multiple---dashes__and_underscore":          "multiple-dashes-and-underscore",
		"!!!":                                        "",
		"日本語":                                        "",
	}
	for in, want := range cases {
		if got := Slugify(in); got != want {
			t.Errorf("Slugify(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSlugifyTruncatesAtWordBoundary(t *testing.T) {
	got := Slugify(strings.Repeat("abcdefghi ", 20))
	if len(got) > maxSlugLength {
		t.Fatalf("slug too long: %d", len(got))
	}
	if strings.HasSuffix(got, "-") || strings.HasPrefix(got, "-") {
		t.Fatalf("slug must not start or end with a dash: %q", got)
	}
}

func TestBaseSlugFallsBackWhenTitleHasNoSlugCharacters(t *testing.T) {
	if got := baseSlug("!!!"); got != fallbackSlug {
		t.Fatalf("expected fallback slug, got %q", got)
	}
	if got := baseSlug("Ahoj"); got != "ahoj" {
		t.Fatalf("unexpected slug %q", got)
	}
}

func TestNextFreeSlug(t *testing.T) {
	cases := []struct {
		name  string
		base  string
		taken []string
		want  string
	}{
		{"free", "a", nil, "a"},
		{"first collision", "a", []string{"a"}, "a-2"},
		{"several", "a", []string{"a", "a-2", "a-3"}, "a-4"},
		{"fills gap", "a", []string{"a", "a-3"}, "a-2"},
		{"ignores non numeric suffix", "a", []string{"a", "a-b", "a-2x"}, "a-2"},
		{"suffix free but base taken", "a-2", []string{"a-2"}, "a-2-2"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := nextFreeSlug(tc.base, tc.taken); got != tc.want {
				t.Fatalf("nextFreeSlug = %q, want %q", got, tc.want)
			}
		})
	}
}
