package aboutpage

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Juliemelich/persefona-api/internal/richtext"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

const testMaxYear = 2027

func ptr[T any](v T) *T { return &v }

func basePage() *AboutPage {
	return &AboutPage{
		TextHTML:  "<p>Text</p>",
		StatsYear: ptr(2020),
		Stats:     []Stat{{Value: "458", Label: "lidí"}},
		PhotoAlt:  "",
	}
}

func fieldErrors(t *testing.T, err error) map[string]string {
	t.Helper()
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected ValidationError, got %v", err)
	}
	out := map[string]string{}
	for _, e := range ve.Errors {
		if _, dup := out[e.Field]; dup {
			t.Errorf("field %s reported twice", e.Field)
		}
		out[e.Field] = e.Message
	}
	return out
}

func TestApplyChangesOnlySentFields(t *testing.T) {
	current := basePage()
	current.PhotoAlt = "Alt"
	next, err := apply(current, Patch{TextHTML: ptr("<p>Nový</p>")}, testMaxYear)
	if err != nil {
		t.Fatal(err)
	}
	if next.TextHTML != "<p>Nový</p>" || *next.StatsYear != 2020 || len(next.Stats) != 1 || next.PhotoAlt != "Alt" {
		t.Fatalf("unexpected merge %+v", next)
	}
	if got := changedFields(current, next); !slices.Equal(got, []string{"text_html"}) {
		t.Fatalf("changed fields %v", got)
	}
	if current.TextHTML != "<p>Text</p>" {
		t.Fatal("apply must not modify the current page")
	}
}

func TestApplySanitizesTextWithAboutProfile(t *testing.T) {
	next, err := apply(basePage(), Patch{TextHTML: ptr(`  <h2>Nadpis</h2><p><strong>a</strong> <a href="/vyrocni-zpravy">b</a> <a href="https://e.cz" target="_blank">c</a></p><script>x</script>  `)}, testMaxYear)
	if err != nil {
		t.Fatal(err)
	}
	if want := `Nadpis<p><strong>a</strong> b <a href="https://e.cz">c</a></p>`; next.TextHTML != want {
		t.Fatalf("got %q, want %q", next.TextHTML, want)
	}
}

func TestApplyTextLimits(t *testing.T) {
	cases := map[string]struct {
		text, want string
	}{
		"empty":           {"", textRequiredMessage},
		"markup only":     {"<p> </p><p>&nbsp;</p>", textRequiredMessage},
		"only disallowed": {"<script>x</script><img src=x>", textRequiredMessage},
		"html too long":   {"<p>" + strings.Repeat("<strong>a</strong>", 1200) + "</p>", "Must not exceed 20000 characters of HTML."},
		"text too long":   {"<p>" + strings.Repeat("á", 6001) + "</p>", "Must not exceed 6000 characters."},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := apply(basePage(), Patch{TextHTML: &tc.text}, testMaxYear)
			if got := fieldErrors(t, err)["text_html"]; got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
	if _, err := apply(basePage(), Patch{TextHTML: ptr("<p>" + strings.Repeat("á", 6000) + "</p>")}, testMaxYear); err != nil {
		t.Fatalf("6000 characters must pass: %v", err)
	}
}

func TestApplyStatsNormalizesAndValidates(t *testing.T) {
	next, err := apply(basePage(), Patch{Stats: &[]Stat{
		{Value: " 2 859 ", Label: " konzultací "},
		{Value: "1 000 000", Label: "b"},
		{Value: "50 %", Label: "c"},
		{Value: "2\u00a0727", Label: "d"},
		{Value: "+12,5", Label: "e"},
		{Value: "2019–2020", Label: "f"},
	}}, testMaxYear)
	if err != nil {
		t.Fatal(err)
	}
	want := []Stat{
		{Value: "2\u00a0859", Label: "konzultací"},
		{Value: "1\u00a0000\u00a0000", Label: "b"},
		{Value: "50 %", Label: "c"},
		{Value: "2\u00a0727", Label: "d"},
		{Value: "+12,5", Label: "e"},
		{Value: "2019–2020", Label: "f"},
	}
	if !slices.Equal(next.Stats, want) {
		t.Fatalf("got %q, want %q", next.Stats, want)
	}
}

func TestApplyStatsErrors(t *testing.T) {
	_, err := apply(basePage(), Patch{Stats: &[]Stat{
		{Value: "", Label: ""},
		{Value: "12a", Label: strings.Repeat("x", 121)},
		{Value: "%", Label: "Lidí"},
		{Value: "1234567890123", Label: "  lidí  "},
		{Value: "1-2", Label: "jiné"},
		{Value: "12 345 678 9", Label: "LIDÍ"},
	}}, testMaxYear)
	got := fieldErrors(t, err)
	want := map[string]string{
		"stats[0].value": "Value is required.",
		"stats[0].label": "Label is required.",
		"stats[1].value": statValueCharsMessage,
		"stats[1].label": "Must not exceed 120 characters.",
		"stats[2].value": statValueDigitMessage,
		"stats[3].value": "Must not exceed 12 characters.",
		"stats[3].label": duplicateItemMessage,
		"stats[4].value": statValueCharsMessage,
		"stats[5].label": duplicateItemMessage,
	}
	for field, message := range want {
		if got[field] != message {
			t.Errorf("%s: got %q, want %q", field, got[field], message)
		}
	}
	if len(got) != len(want) {
		t.Errorf("unexpected errors %v", got)
	}
}

func TestApplyStatsLimits(t *testing.T) {
	eight := make([]Stat, 8)
	for i := range eight {
		eight[i] = Stat{Value: "123\u00a0456\u00a0789", Label: strings.Repeat("x", 119) + string(rune('a'+i))}
	}
	if _, err := apply(basePage(), Patch{Stats: &eight}, testMaxYear); err != nil {
		t.Fatalf("8 items with 12-character values must pass: %v", err)
	}
	nine := append(eight, Stat{Value: "1", Label: "z"})
	if got := fieldErrors(t, func() error { _, err := apply(basePage(), Patch{Stats: &nine}, testMaxYear); return err }())["stats"]; got != "Must not contain more than 8 items." {
		t.Fatalf("got %q", got)
	}
}

func TestApplyStatsYear(t *testing.T) {
	noYear := basePage()
	noYear.StatsYear = nil
	noYear.Stats = []Stat{}

	cases := map[string]struct {
		current *AboutPage
		patch   Patch
		err     string
	}{
		"items without year":           {noYear, Patch{Stats: &[]Stat{{Value: "1", Label: "a"}}}, statsYearNeededMessage},
		"clearing year with items":     {basePage(), Patch{StatsYearSet: true}, statsYearNeededMessage},
		"year below range":             {basePage(), Patch{StatsYearSet: true, StatsYear: ptr(1989)}, "Year must be between 1990 and 2027."},
		"year above range":             {basePage(), Patch{StatsYearSet: true, StatsYear: ptr(2028)}, "Year must be between 1990 and 2027."},
		"year without items is stored": {noYear, Patch{StatsYearSet: true, StatsYear: ptr(2025)}, ""},
		"clearing items keeps year":    {basePage(), Patch{Stats: &[]Stat{}}, ""},
		"clearing both":                {basePage(), Patch{Stats: &[]Stat{}, StatsYearSet: true}, ""},
		"items and year together":      {noYear, Patch{Stats: &[]Stat{{Value: "1", Label: "a"}}, StatsYearSet: true, StatsYear: ptr(1990)}, ""},
		"next year":                    {basePage(), Patch{StatsYearSet: true, StatsYear: ptr(2027)}, ""},
		"omitted year is kept":         {basePage(), Patch{Stats: &[]Stat{{Value: "2", Label: "b"}}}, ""},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			next, err := apply(tc.current, tc.patch, testMaxYear)
			if tc.err == "" {
				if err != nil {
					t.Fatalf("unexpected %v", err)
				}
				if tc.patch.StatsYearSet && !equalYear(next.StatsYear, tc.patch.StatsYear) {
					t.Fatalf("year not applied: %v", next.StatsYear)
				}
				return
			}
			if got := fieldErrors(t, err)["stats_year"]; got != tc.err {
				t.Fatalf("got %q, want %q", got, tc.err)
			}
		})
	}
}

func TestApplyPhotoAlt(t *testing.T) {
	withPhoto := basePage()
	withPhoto.PhotoKey = ptr("pages/about/x")
	withPhoto.PhotoAlt = "Alt"

	if _, err := apply(withPhoto, Patch{PhotoAlt: ptr("   ")}, testMaxYear); fieldErrors(t, err)["photo_alt"] != photoAltRequiredMessage {
		t.Fatalf("clearing the alt of a photo must fail, got %v", err)
	}
	if _, err := apply(withPhoto, Patch{PhotoAlt: ptr(strings.Repeat("á", 301))}, testMaxYear); fieldErrors(t, err)["photo_alt"] != "Must not exceed 300 characters." {
		t.Fatalf("expected length error, got %v", err)
	}
	next, err := apply(basePage(), Patch{PhotoAlt: ptr("")}, testMaxYear)
	if err != nil || next.PhotoAlt != "" {
		t.Fatalf("an empty alt without photo must pass, got %v", err)
	}
	next, err = apply(withPhoto, Patch{PhotoAlt: ptr("  Nový popis  ")}, testMaxYear)
	if err != nil || next.PhotoAlt != "Nový popis" {
		t.Fatalf("expected trimmed alt, got %q, %v", next.PhotoAlt, err)
	}
}

func TestApplyReportsAllErrorsAtOnce(t *testing.T) {
	withPhoto := basePage()
	withPhoto.PhotoKey = ptr("k")
	_, err := apply(withPhoto, Patch{
		TextHTML:     ptr(""),
		StatsYearSet: true,
		StatsYear:    ptr(1800),
		Stats:        &[]Stat{{Value: "x", Label: ""}},
		PhotoAlt:     ptr(""),
	}, testMaxYear)
	got := fieldErrors(t, err)
	for _, field := range []string{"text_html", "stats_year", "stats[0].value", "stats[0].label", "photo_alt"} {
		if got[field] == "" {
			t.Errorf("missing error on %s", field)
		}
	}
}

func TestChangedFieldsNamesOnly(t *testing.T) {
	before := basePage()
	after := *before
	after.StatsYear = nil
	after.Stats = []Stat{{Value: "458", Label: "jiné"}}
	after.PhotoAlt = "x"
	if got := changedFields(before, &after); !slices.Equal(got, []string{"stats_year", "stats", "photo_alt"}) {
		t.Fatalf("got %v", got)
	}
	if got := changedFields(before, before); len(got) != 0 {
		t.Fatalf("expected no changes, got %v", got)
	}
}

func TestValidatePhotoAlt(t *testing.T) {
	stored := &AboutPage{PhotoAlt: "Uložený"}
	empty := &AboutPage{}
	cases := map[string]struct {
		page *AboutPage
		alt  *string
		ok   bool
	}{
		"stored alt":           {stored, nil, true},
		"sent alt":             {empty, ptr("Nový"), true},
		"none":                 {empty, nil, false},
		"blank sent overrides": {stored, ptr(""), false},
		"too long":             {stored, ptr(strings.Repeat("a", 301)), false},
		"working text":         {stored, ptr("[Pracovní text] Místnost"), false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			err := validatePhotoAlt(tc.page, tc.alt)
			if (err == nil) != tc.ok {
				t.Fatalf("got %v", err)
			}
			var ve *ValidationError
			if err != nil && (!errors.As(err, &ve) || ve.Errors[0].Field != "photo_alt") {
				t.Fatalf("expected photo_alt error, got %v", err)
			}
		})
	}
}

func TestApplyRejectsNullForNonNullableFields(t *testing.T) {
	_, err := apply(basePage(), Patch{
		Nulls:    []string{"text_html", "stats", "photo_alt"},
		Stats:    nil,
		PhotoAlt: nil,
	}, testMaxYear)
	got := fieldErrors(t, err)
	for _, field := range []string{"text_html", "stats", "photo_alt"} {
		if got[field] != nullMessage {
			t.Errorf("%s: got %q, want %q", field, got[field], nullMessage)
		}
	}
	if len(got) != 3 {
		t.Errorf("unexpected errors %v", got)
	}

	// A null is reported together with the other errors of the request.
	_, err = apply(basePage(), Patch{Nulls: []string{"photo_alt"}, StatsYearSet: true, StatsYear: ptr(1800)}, testMaxYear)
	got = fieldErrors(t, err)
	if got["photo_alt"] != nullMessage || got["stats_year"] == "" {
		t.Fatalf("expected both errors, got %v", got)
	}
}

func TestApplyNullYearClearsOnlyWithoutFigures(t *testing.T) {
	// Stored figures stay: clearing the year is rejected.
	if _, err := apply(basePage(), Patch{StatsYearSet: true}, testMaxYear); fieldErrors(t, err)["stats_year"] != statsYearNeededMessage {
		t.Fatalf("expected a stats_year error, got %v", err)
	}
	// Figures removed in the same request: the year is cleared.
	next, err := apply(basePage(), Patch{StatsYearSet: true, Stats: &[]Stat{}}, testMaxYear)
	if err != nil || next.StatsYear != nil || len(next.Stats) != 0 {
		t.Fatalf("got %+v, %v", next, err)
	}
	// No stored figures: the year is cleared.
	empty := basePage()
	empty.Stats = []Stat{}
	next, err = apply(empty, Patch{StatsYearSet: true}, testMaxYear)
	if err != nil || next.StatsYear != nil {
		t.Fatalf("got %+v, %v", next, err)
	}
}

// The page has no draft, so a working text would be public at once.
func TestApplyRefusesTheWorkingTextMarker(t *testing.T) {
	_, err := apply(basePage(), Patch{
		TextHTML: ptr("<p>[PRACOVNÍ <strong>TEXT</strong>] Text</p>"),
		Stats:    &[]Stat{{Value: "1", Label: "a"}, {Value: "2", Label: "[working draft] b"}},
		PhotoAlt: ptr("Místnost [PRACOVNÍ TEXT]"),
	}, testMaxYear)
	got := fieldErrors(t, err)
	if len(got) != 3 {
		t.Errorf("unexpected errors %v", got)
	}
	for _, field := range []string{"text_html", "stats[1].label", "photo_alt"} {
		if got[field] != translation.MsgWorkingText {
			t.Errorf("%s: got %q", field, got[field])
		}
	}
	// One error per field: the length comes first.
	_, err = apply(basePage(), Patch{PhotoAlt: ptr("[PRACOVNÍ TEXT]" + strings.Repeat("a", 300))}, testMaxYear)
	if got := fieldErrors(t, err)["photo_alt"]; got != "Must not exceed 300 characters." {
		t.Errorf("got %q", got)
	}
	if _, err := apply(basePage(), Patch{TextHTML: ptr("<p>Náš pracovní text</p>")}, testMaxYear); err != nil {
		t.Errorf("the words without brackets are allowed: %v", err)
	}
}

func TestTextThatCannotBeRepairedIsAFieldError(t *testing.T) {
	broken := strings.Repeat("<em>", 600) + "x"
	_, err := apply(basePage(), Patch{TextHTML: &broken}, testMaxYear)
	if got := fieldErrors(t, err); len(got) != 1 || got["text_html"] != richtext.MsgUnstableHTML {
		t.Errorf("Czech: got %v", got)
	}
	_, err = applyTranslation(basePage(), translated(false), TranslationInput{TextHTML: &broken, StatsLabels: &[]StatLabel{}, PhotoAlt: ptr("")})
	if got := fieldErrors(t, err); got["text_html"] != richtext.MsgUnstableHTML {
		t.Errorf("English: got %v", got)
	}
}
