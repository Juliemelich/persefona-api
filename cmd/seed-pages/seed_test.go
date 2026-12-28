package main

import (
	"strings"
	"testing"

	"github.com/Juliemelich/persefona-api/internal/pages"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

func TestSeedPagesAreValidWorkingTextsThatCannotBePublished(t *testing.T) {
	if len(seedPages) != 6 {
		t.Fatalf("expected the six documents of the organisation, got %d", len(seedPages))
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
		// No text but the marked note, so nothing invented can be mistaken
		// for the text of the organisation.
		if rest := strings.ReplaceAll(in.ContentHTML, bodyText, ""); strings.Contains(rest, "<p>") || strings.Count(in.ContentHTML, bodyText) != len(seed.headings) {
			t.Errorf("%s: every heading must be followed by the marked note only", seed.title)
		}
	}
}
