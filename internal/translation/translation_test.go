package translation

import (
	"errors"
	"net/url"
	"testing"
	"time"
)

func TestFromQuery(t *testing.T) {
	for query, want := range map[string]Language{"": Czech, "other=1": Czech, "lang=cs": Czech, "lang=en": English} {
		q, _ := url.ParseQuery(query)
		if got, err := FromQuery(q); err != nil || got != want {
			t.Errorf("%q: got %q, %v", query, got, err)
		}
	}
	for _, query := range []string{"lang=", "lang=de", "lang=EN", "lang=en-GB"} {
		q, _ := url.ParseQuery(query)
		if _, err := FromQuery(q); !errors.Is(err, ErrUnsupportedLanguage) {
			t.Errorf("%q: got %v", query, err)
		}
	}
}

func TestParseTargetRefusesTheOriginalLanguage(t *testing.T) {
	if got, err := ParseTarget("en"); err != nil || got != English {
		t.Errorf("en: got %q, %v", got, err)
	}
	for _, code := range []string{"cs", "", "de"} {
		if _, err := ParseTarget(code); !errors.Is(err, ErrUnsupportedLanguage) {
			t.Errorf("%q: got %v", code, err)
		}
	}
}

func TestStatusOf(t *testing.T) {
	now := time.Now()
	if StatusOf(nil) != StatusDraft || StatusOf(&now) != StatusPublished {
		t.Fatal("unexpected status")
	}
}

func TestSourceHash(t *testing.T) {
	// The stored hash is compared with one computed by a later release.
	if got := SourceHash("a", "b"); got != "0473ef2dc0d324ab659d3580c1134e9d812035905c4781fdd6d529b0c6860e13" {
		t.Fatalf("the hash must be stable, got %s", got)
	}
	seen := map[string]bool{}
	for _, texts := range [][]string{{"ab", "c"}, {"a", "bc"}, {"abc"}, {"c", "ab"}, {"abc", ""}} {
		h := SourceHash(texts...)
		if len(h) != 64 || seen[h] {
			t.Errorf("%q: unexpected hash %s", texts, h)
		}
		seen[h] = true
	}
	if IsOutdated("a", "a") || !IsOutdated("a", "b") {
		t.Fatal("unexpected IsOutdated")
	}
}

func TestHasWorkingDraftMarker(t *testing.T) {
	for _, s := range []string{"[WORKING DRAFT]", "Text [working draft] text", "[WORKING\u00a0DRAFT]", "[ WORKING \n DRAFT ]"} {
		if !HasWorkingDraftMarker(s) {
			t.Errorf("%q must contain the marker", s)
		}
	}
	for _, s := range []string{"", "a working draft of the law", "[draft]"} {
		if HasWorkingDraftMarker(s) {
			t.Errorf("%q must not contain the marker", s)
		}
	}
}

func TestHasWorkingTextMarker(t *testing.T) {
	for _, s := range []string{"[PRACOVNÍ TEXT]", "Text [pracovní text] text", "[PRACOVNÍ\u00a0TEXT]"} {
		if !HasWorkingTextMarker(s) {
			t.Errorf("%q must contain the marker", s)
		}
	}
	for _, s := range []string{"", "pracovní text zákona", "[WORKING DRAFT]"} {
		if HasWorkingTextMarker(s) {
			t.Errorf("%q must not contain the marker", s)
		}
	}
}

func TestEnglishFigure(t *testing.T) {
	for in, want := range map[string]string{
		"458":                 "458",
		"2\u00a0859":          "2,859",
		"2 859":               "2,859",
		"1\u00a0234\u00a0567": "1,234,567",
		"4,5":                 "4.5",
		"1\u00a0234,56":       "1,234.56",
		"95 %":                "95%",
		"95\u00a0%":           "95%",
		"4,5 %":               "4.5%",
		"100+":                "100+",
		"10–20":               "10–20",
		"10 – 20":             "10 – 20",
		"24 7":                "24 7",
		"2020 2021":           "2020 2021",
		"2.5":                 "2.5",
		"5,":                  "5,",
		"":                    "",
	} {
		if got := EnglishFigure(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}
