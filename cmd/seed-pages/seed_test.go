package main

import (
	"strings"
	"testing"

	"github.com/Juliemelich/persefona-api/internal/pages"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

func TestSeedPagesAreValidWorkingTextsThatCannotBePublished(t *testing.T) {
	if len(seedPages) != 7 {
		t.Fatalf("expected the six documents of the organisation and one written text, got %d", len(seedPages))
	}
	for _, seed := range seedPages {
		req := seed.request()
		in, err := pages.ParsePageRequest(req)
		if err != nil {
			t.Fatalf("%s: %v", seed.title, err)
		}
		if in.ContentHTML != req.ContentHTML {
			t.Errorf("%s: the API would store different HTML: %q", seed.title, in.ContentHTML)
		}
		if !translation.HasWorkingTextMarker(in.Lead) {
			t.Errorf("%s: the lead must carry the marker", seed.title)
		}
		if !translation.HasWorkingTextMarker(in.ContentHTML) {
			t.Errorf("%s: the text must carry the marker", seed.title)
		}
		if seed.contentHTML != "" {
			continue
		}
		// No text but the marked note, so nothing invented can be mistaken
		// for the text of the organisation.
		if rest := strings.ReplaceAll(in.ContentHTML, bodyText, ""); strings.Contains(rest, "<p>") || strings.Count(in.ContentHTML, bodyText) != len(seed.headings) {
			t.Errorf("%s: every heading must be followed by the marked note only", seed.title)
		}
	}
}

func TestRecogniseViolenceTextFollowsTheLanguageGuide(t *testing.T) {
	seed := seedPages[len(seedPages)-1]
	if seed.systemSlug != "jak-poznam-nasili" {
		t.Fatalf("unexpected page %q", seed.systemSlug)
	}
	if got := strings.Count(seed.contentHTML, "<h2>"); got != 13 {
		t.Errorf("expected the 13 approved sections, got %d", got)
	}
	if !strings.Contains(seed.contentHTML, `href="https://www.persefona.cz/jak-skryt-navstevu#cast-8"`) {
		t.Error("the link to the part about a monitored device is missing")
	}
	// The emergency numbers wait for the decision of the organisation (K20).
	for _, word := range []string{"oběť", "agresor", "násilník", "pachatel", "sexuální násilí", "158", "112"} {
		if strings.Contains(strings.ToLower(seed.contentHTML), word) {
			t.Errorf("the text must not contain %q", word)
		}
	}
}
