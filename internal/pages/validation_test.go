package pages

import (
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/richtext"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

func ptr[T any](v T) *T { return &v }

func fieldErrors(err error) map[string]string {
	out := map[string]string{}
	var v *ValidationError
	if errors.As(err, &v) {
		for _, e := range v.Errors {
			out[e.Field] = e.Message
		}
	}
	return out
}

func TestParsePageRequestCleansTexts(t *testing.T) {
	in, err := ParsePageRequest(domain.PageRequest{
		Title: "  Stížnosti ", Lead: " Perex ", ContentHTML: ` <h2 id="x">A<p>b <strong>c `, EffectiveOn: ptr(" 2027-01-31 "),
	})
	if err != nil {
		t.Fatal(err)
	}
	if in.Title != "Stížnosti" || in.Lead != "Perex" || formatDate(in.EffectiveOn) != "2027-01-31" ||
		in.ContentHTML != `<h2>A<p>b <strong>c</strong></p></h2>` {
		t.Fatalf("got %+v", in)
	}
	// An empty editor and a blank date are stored as nothing.
	in, err = ParsePageRequest(domain.PageRequest{Title: "x", ContentHTML: "<p></p>", EffectiveOn: ptr("")})
	if err != nil || in.ContentHTML != "" || in.EffectiveOn != nil {
		t.Fatalf("got %+v, %v", in, err)
	}
}

func TestParsePageRequestLimits(t *testing.T) {
	for name, tc := range map[string]struct {
		req  domain.PageRequest
		want map[string]string
	}{
		"at the limits": {domain.PageRequest{Title: strings.Repeat("ř", 120), Lead: strings.Repeat("ř", 300)}, map[string]string{}},
		"nothing":       {domain.PageRequest{}, map[string]string{"title": msgTitleRequired}},
		"everything wrong": {
			domain.PageRequest{Title: strings.Repeat("ř", 121), Lead: strings.Repeat("ř", 301), ContentHTML: strings.Repeat("ř", maxContentHTMLLength+1), EffectiveOn: ptr("31. 1. 2027")},
			map[string]string{
				"title": "Must not exceed 120 characters.", "lead": "Must not exceed 300 characters.",
				"content_html": "Must not exceed 100000 characters of HTML.", "effective_on": msgDateInvalid,
			},
		},
		"broken HTML":    {domain.PageRequest{Title: "x", ContentHTML: strings.Repeat("<em>", 600) + "x"}, map[string]string{"content_html": richtext.MsgUnstableHTML}},
		"date too early": {domain.PageRequest{Title: "x", EffectiveOn: ptr("1989-12-31")}, map[string]string{"effective_on": msgDateRange}},
	} {
		if _, err := ParsePageRequest(tc.req); !maps.Equal(fieldErrors(err), tc.want) {
			t.Errorf("%s: got %v, want %v", name, fieldErrors(err), tc.want)
		}
	}
}

func TestPublishablePageNeedsApprovedTexts(t *testing.T) {
	if err := (PageInput{Title: "x", Lead: "x", ContentHTML: "<p>x</p>"}).publishable(); err != nil {
		t.Fatal(err)
	}
	if got := fieldErrors((PageInput{Title: "x"}).publishable()); len(got) != 2 || got["lead"] != msgLeadRequired || got["content_html"] != msgContentRequired {
		t.Errorf("empty: got %v", got)
	}
	// Formatting inside the marker and the letter case do not hide it.
	got := fieldErrors((PageInput{Title: "[Pracovní text] x", Lead: "[WORKING DRAFT]", ContentHTML: "<p>[PRACOVNÍ <strong>TEXT</strong>]</p>"}).publishable())
	for _, field := range []string{"title", "lead", "content_html"} {
		if got[field] != translation.MsgWorkingText {
			t.Errorf("%s: got %q", field, got[field])
		}
	}
}

func TestParseDocumentRequest(t *testing.T) {
	in, err := ParseDocumentRequest(domain.DocumentRequest{Title: " Formulář "})
	if err != nil || in.Title != "Formulář" || in.Language != translation.Czech {
		t.Fatalf("got %+v, %v", in, err)
	}
	if got := fieldErrors(second(ParseDocumentRequest(domain.DocumentRequest{Language: "de"}))); got["title"] != msgTitleRequired || got["language"] != translation.MsgUnsupportedLanguage {
		t.Errorf("got %v", got)
	}
	if got := fieldErrors((DocumentInput{Title: "[PRACOVNÍ TEXT]"}).publishable()); got["title"] != translation.MsgWorkingText {
		t.Errorf("got %v", got)
	}
}

func second[T any](_ T, err error) error { return err }

func TestParseLists(t *testing.T) {
	if ids, err := ParseDocumentIDs([]string{"3", "1"}); err != nil || ids[0] != 3 || ids[1] != 1 {
		t.Fatalf("got %v, %v", ids, err)
	}
	if ids, err := ParseDocumentIDs([]string{}); err != nil || ids == nil || len(ids) != 0 {
		t.Fatalf("an empty list detaches everything, got %v, %v", ids, err)
	}
	if got := fieldErrors(second(ParseDocumentIDs(nil))); got["document_ids"] != msgListRequired {
		t.Errorf("missing: got %v", got)
	}
	if got := fieldErrors(second(ParseDocumentIDs(make([]string, 21)))); got["document_ids"] != "Must not contain more than 20 items." {
		t.Errorf("too many: got %v", got)
	}
	if got := fieldErrors(second(ParseDocumentIDs([]string{"1", "x", "1"}))); len(got) != 2 || got["document_ids[1]"] != msgDocumentNotFound || got["document_ids[2]"] != msgDuplicate {
		t.Errorf("got %v", got)
	}

	// A page and a document may share an ID.
	refs, err := ParsePlacementItems([]domain.PlacementItemRequest{{Kind: "document", ID: "1"}, {Kind: "page", ID: "1"}})
	if err != nil || len(refs) != 2 || refs[0] != (ItemRef{KindDocument, 1}) || refs[1] != (ItemRef{KindPage, 1}) {
		t.Fatalf("got %v, %v", refs, err)
	}
	got := fieldErrors(second(ParsePlacementItems([]domain.PlacementItemRequest{{Kind: "page", ID: "1"}, {Kind: "page", ID: "1"}, {Kind: "link", ID: "1"}, {Kind: "page", ID: "0"}})))
	if len(got) != 3 || got["items[1]"] != msgDuplicate || got["items[2]"] != msgKindInvalid || got["items[3]"] != msgPageNotFound {
		t.Errorf("got %v", got)
	}
	if got := fieldErrors(second(ParsePlacementItems(nil))); got["items"] != msgListRequired {
		t.Errorf("missing: got %v", got)
	}
}

func TestSlugsAndDownloadNames(t *testing.T) {
	if got := nextFreeSlug(baseSlug("Stížnosti"), []string{"stiznosti", "stiznosti-2"}); got != "stiznosti-3" {
		t.Errorf("got %q", got)
	}
	if got := baseSlug("…"); got != fallbackSlug {
		t.Errorf("got %q", got)
	}
	if got := downloadName(`Formulář "stížnosti"`); got != "formular-stiznosti.pdf" {
		t.Errorf("got %q", got)
	}
	if got := downloadName("…"); got != "dokument.pdf" {
		t.Errorf("got %q", got)
	}
}

func TestParsePlacements(t *testing.T) {
	names, err := ParsePlacements([]string{"help_violence", "legal"})
	if err != nil || len(names) != 2 {
		t.Fatalf("got %v, %v", names, err)
	}
	if got := fieldErrors(second(ParsePlacements(nil))); got["placements"] != msgListRequired {
		t.Errorf("got %v", got)
	}
	if got := fieldErrors(second(ParsePlacements([]string{"legal", "help", "legal"}))); len(got) != 2 || got["placements[1]"] != msgPlacementUnknown || got["placements[2]"] != msgDuplicate {
		t.Errorf("got %v", got)
	}
}
