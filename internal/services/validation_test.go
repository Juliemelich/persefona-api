package services

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/Juliemelich/persefona-api/internal/translation"
)

func checkErrors(t *testing.T, err error, want map[string]string) {
	t.Helper()
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("got %v, want a validation error %v", err, want)
	}
	got := map[string]string{}
	for _, fe := range ve.Errors {
		got[fe.Field] = fe.Message
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestPrepareInputNormalizes(t *testing.T) {
	got, err := PrepareInput(Input{Group: GroupAnger, Content: Content{
		Title: "  Právní \n poradenství ", Eyebrow: " Pro  blízké ", Description: " Popis\nna dva řádky ",
		Tags: []string{" od  16 let "}, DetailHTML: `<h2 class="x">A</h2><p>B <a href="https://x.cz">c</a></p>`,
	}})
	if err != nil {
		t.Fatal(err)
	}
	want := Input{Group: GroupAnger, Content: Content{
		Title: "Právní poradenství", Eyebrow: "Pro blízké", Description: "Popis\nna dva řádky",
		Tags: []string{"od 16 let"}, DetailHTML: `A<p>B <a href="https://x.cz">c</a></p>`,
	}}
	// The profile drops the heading element; its text stays.
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}

	// An empty editor and missing tags are stored as empty.
	got, err = PrepareInput(Input{Group: GroupViolence, Content: Content{Title: "A", DetailHTML: "<p> </p><ul><li></li></ul>"}})
	if err != nil || got.DetailHTML != "" || got.Tags == nil {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestPrepareInputLimitsAreInclusive(t *testing.T) {
	c := Content{
		Title: strings.Repeat("ř", 80), Eyebrow: strings.Repeat("ř", 30), Description: strings.Repeat("ř", 400),
		Tags:       []string{strings.Repeat("ř", 40), "b", "c", "d", "e"},
		DetailHTML: "<p>" + strings.Repeat("ř", 10000-7) + "</p>",
	}
	if _, err := PrepareInput(Input{Group: GroupViolence, Content: c}); err != nil {
		t.Fatal(err)
	}
	c.Title += "a"
	c.Eyebrow += "a"
	c.Description += "a"
	c.Tags = []string{c.Tags[0] + "a"}
	c.DetailHTML = "<p>a" + c.DetailHTML[3:]
	_, err := PrepareInput(Input{Group: "both", Content: c})
	checkErrors(t, err, map[string]string{
		"group": groupMessage, "title": "Must not exceed 80 characters.", "eyebrow": "Must not exceed 30 characters.",
		"description": "Must not exceed 400 characters.", "tags[0]": "Must not exceed 40 characters.",
		"detail_html": "Must not exceed 10000 characters of HTML.",
	})
}

func TestPrepareInputRejects(t *testing.T) {
	_, err := PrepareInput(Input{Content: Content{Title: " ", Eyebrow: "PRO BLÍZKÉ", Tags: []string{"Osobně", " ", "osobně"}}})
	checkErrors(t, err, map[string]string{
		"group": groupMessage, "title": titleRequiredMessage, "eyebrow": allCapsMessage,
		"tags[1]": blankTagMessage, "tags[2]": duplicateTagMessage,
	})
	_, err = PrepareInput(Input{Group: GroupViolence, Content: Content{Title: "A", Tags: make([]string, 6)}})
	checkErrors(t, err, map[string]string{"tags": "Must not contain more than 5 items."})
	// Short abbreviations are not shouting.
	if _, err := PrepareInput(Input{Group: GroupViolence, Content: Content{Title: "A", Eyebrow: "MSP"}}); err != nil {
		t.Error(err)
	}
}

func TestPublishable(t *testing.T) {
	marker := translation.WorkingTextMarker
	checkErrors(t, publishable(Content{}, translation.HasWorkingTextMarker), map[string]string{
		"title": "Title is required for publishing.", "description": "Description is required for publishing.",
	})
	// The marker counts also when formatting splits it.
	checkErrors(t, publishable(Content{
		Title: marker, Eyebrow: marker, Description: marker, Tags: []string{"a", marker}, DetailHTML: "<p>[PRACOVNÍ <strong>TEXT]</strong></p>",
	}, translation.HasWorkingTextMarker), map[string]string{
		"title": translation.MsgWorkingText, "eyebrow": translation.MsgWorkingText, "description": translation.MsgWorkingText,
		"tags[1]": translation.MsgWorkingText, "detail_html": translation.MsgWorkingText,
	})
	if err := publishable(Content{Title: "A", Description: "B"}, translation.HasWorkingTextMarker); err != nil {
		t.Error(err)
	}
}

func TestParseOrder(t *testing.T) {
	if ids, err := parseOrder([]string{"3", "1"}); err != nil || !reflect.DeepEqual(ids, []int{3, 1}) {
		t.Errorf("got %v, %v", ids, err)
	}
	for _, raw := range [][]string{nil, {"1", "1"}, {"0"}, {"-1"}, {"01"}, {"x"}, {"99999999999"}} {
		_, err := parseOrder(raw)
		checkErrors(t, err, map[string]string{"ids": orderMessage})
	}
}

func TestSourceHashIgnoresTheOrderOfTags(t *testing.T) {
	a := Content{Title: "A", Tags: []string{"x", "y"}}
	b := Content{Title: "A", Tags: []string{"y", "x"}}
	if SourceHash(a) != SourceHash(b) {
		t.Error("the order of tags must not make a translation outdated")
	}
	b.Tags = []string{"y", "z"}
	if SourceHash(a) == SourceHash(b) {
		t.Error("a changed tag must make a translation outdated")
	}
}

func TestLocalizeDropsPartsRemovedInCzech(t *testing.T) {
	tr := &Translation{Content: Content{Title: "En", Eyebrow: "E", Description: "D", Tags: []string{"t"}, DetailHTML: "<p>x</p>"}}
	got := localize(&HelpService{ID: 1, Group: GroupAnger, Content: Content{Title: "Cs", Description: "P"}}, tr)
	want := Content{Title: "En", Description: "D", Tags: []string{}}
	if !reflect.DeepEqual(got.Content, want) || got.Group != GroupAnger || got.ID != 1 {
		t.Errorf("got %+v", got)
	}
}

func TestTranslationInputRequiresEveryField(t *testing.T) {
	_, err := TranslationInput{}.content()
	checkErrors(t, err, map[string]string{
		"title": fieldRequiredMessage, "eyebrow": fieldRequiredMessage, "description": fieldRequiredMessage,
		"tags": fieldRequiredMessage, "detail_html": fieldRequiredMessage,
	})
	empty, tags := "", []string{}
	if _, err := (TranslationInput{&empty, &empty, &empty, &tags, &empty}).content(); err != nil {
		t.Errorf("a draft may be empty: %v", err)
	}
}
