package contactspage

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/Juliemelich/persefona-api/internal/translation"
)

// translated is a complete, up-to-date translation of basePage.
func translated(published bool) *Translation {
	tr := &Translation{
		Language:       translation.English,
		OfficeNote:     "Closed 24 December",
		DirectionsHTML: "<p>Directions</p>",
		OutreachHTML:   "<ul><li>Area</li></ul>",
		SourceHash:     sourceHash(basePage()),
	}
	if published {
		tr.PublishedAt = ptr(time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC))
	}
	return tr
}

func fullInput() TranslationInput {
	tr := translated(false)
	return TranslationInput{OfficeNote: &tr.OfficeNote, DirectionsHTML: &tr.DirectionsHTML, OutreachHTML: &tr.OutreachHTML}
}

func TestSourceHashCoversOnlyTheTexts(t *testing.T) {
	want := sourceHash(basePage())
	page := basePage()
	page.OfficeHours, page.UpdatedAt = nil, time.Now()
	if sourceHash(page) != want {
		t.Error("new office hours must not make a translation outdated")
	}
	for name, change := range map[string]func(p *ContactsPage){
		"note":       func(p *ContactsPage) { p.OfficeNote = "x" },
		"directions": func(p *ContactsPage) { p.DirectionsHTML = "x" },
		"outreach":   func(p *ContactsPage) { p.OutreachHTML = "x" },
	} {
		page := basePage()
		change(page)
		if sourceHash(page) == want {
			t.Errorf("a changed %s must change the hash", name)
		}
	}
}

func TestLocalize(t *testing.T) {
	const (
		czechNote   = "Zavřeno 24. 12."
		englishNote = "Closed 24 December"
		directions  = "<p>Directions</p>"
		outreach    = "<ul><li>Area</li></ul>"
	)
	for name, tc := range map[string]struct {
		page                       func(p *ContactsPage)
		tr                         func(tr *Translation) *Translation
		note, directions, outreach string
		language                   translation.Language
	}{
		"up to date": {note: englishNote, language: "en", directions: directions, outreach: outreach},
		"no translation": {
			tr:   func(*Translation) *Translation { return nil },
			note: czechNote, language: "cs",
		},
		"outdated keeps the other texts": {
			page: func(p *ContactsPage) { p.DirectionsHTML = "<p>Nová</p>" },
			note: czechNote, language: "cs", directions: directions, outreach: outreach,
		},
		"note not translated": {
			tr:   func(tr *Translation) *Translation { tr.OfficeNote = ""; return tr },
			note: czechNote, language: "cs", directions: directions, outreach: outreach,
		},
		"text not translated": {
			tr:   func(tr *Translation) *Translation { tr.OutreachHTML = ""; return tr },
			note: englishNote, language: "en", directions: directions,
		},
		"removed in Czech": {
			page:     func(p *ContactsPage) { p.OfficeNote, p.DirectionsHTML, p.OutreachHTML = "", "", "" },
			language: "cs",
		},
		"removed in Czech and confirmed": {
			page: func(p *ContactsPage) { p.OfficeNote, p.OutreachHTML = "", "" },
			tr: func(tr *Translation) *Translation {
				tr.SourceHash = translation.SourceHash("", "<p>Cesta</p>", "")
				return tr
			},
			language: "cs", directions: directions,
		},
	} {
		t.Run(name, func(t *testing.T) {
			page, tr := basePage(), translated(true)
			if tc.page != nil {
				tc.page(page)
			}
			if tc.tr != nil {
				tr = tc.tr(tr)
			}
			before := *page
			got := localize(page, tr)
			if got.OfficeNote != tc.note || got.NoteLanguage != tc.language || got.DirectionsHTML != tc.directions || got.OutreachHTML != tc.outreach {
				t.Errorf("unexpected %+v", got)
			}
			if !slices.Equal(got.OfficeHours, page.OfficeHours) || len(got.OfficeHours) == 0 {
				t.Errorf("the hours are the same in every language, got %v", got.OfficeHours)
			}
			if len(changedFields(&before, page)) != 0 {
				t.Error("the Czech page must not be modified")
			}
		})
	}
}

func TestApplyTranslationDraft(t *testing.T) {
	next, err := applyTranslation(basePage(), &Translation{Language: translation.English}, TranslationInput{
		OfficeNote: ptr(" "), DirectionsHTML: ptr("<p></p>"), OutreachHTML: ptr(`<h2>[WORKING DRAFT]</h2><ol><li style="x">a</li></ol>`),
	})
	if err != nil || next.OfficeNote != "" || next.DirectionsHTML != "" || next.OutreachHTML != "[WORKING DRAFT]<ol><li>a</li></ol>" || next.SourceHash != sourceHash(basePage()) {
		t.Fatalf("got %+v, %v", next, err)
	}
}

func TestApplyTranslationErrors(t *testing.T) {
	_, err := applyTranslation(basePage(), translated(false), TranslationInput{})
	checkErrors(t, err, map[string]string{
		"office_note": fieldRequiredMessage, "directions_html": fieldRequiredMessage, "outreach_html": fieldRequiredMessage,
	})
}

func TestSavingAPublishedTranslationKeepsItPublishable(t *testing.T) {
	_, err := applyTranslation(basePage(), translated(true), TranslationInput{
		OfficeNote:     ptr("[pracovní text] Closed"),
		DirectionsHTML: ptr("<p>[WORKING <strong>DRAFT</strong>] x</p>"),
		OutreachHTML:   ptr("<ul><li>[WORKING DRAFT]</li></ul>"),
	})
	checkErrors(t, err, map[string]string{
		"office_note": translation.MsgWorkingText, "directions_html": translation.MsgWorkingText, "outreach_html": translation.MsgWorkingText,
	})
	empty := TranslationInput{OfficeNote: ptr(""), DirectionsHTML: ptr("<p></p>"), OutreachHTML: ptr("")}
	if _, err := applyTranslation(basePage(), translated(true), empty); !errors.Is(err, errNoText) {
		t.Errorf("got %v", err)
	}
	empty.OfficeNote = ptr("Closed")
	if _, err := applyTranslation(basePage(), translated(true), empty); err != nil {
		t.Errorf("one text is enough, got %v", err)
	}
}
