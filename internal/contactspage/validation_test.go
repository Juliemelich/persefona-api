package contactspage

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Juliemelich/persefona-api/internal/richtext"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

func ptr[T any](v T) *T { return &v }

func basePage() *ContactsPage {
	return &ContactsPage{
		OfficeHours:    []OfficeHours{{1, "09:00", "17:00"}},
		OfficeNote:     "Zavřeno 24. 12.",
		NoteLanguage:   translation.Czech,
		DirectionsHTML: "<p>Cesta</p>",
		OutreachHTML:   "<ul><li>Oblast</li></ul>",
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

func checkErrors(t *testing.T, err error, want map[string]string) {
	t.Helper()
	got := fieldErrors(t, err)
	if len(got) != len(want) {
		t.Errorf("got errors %v, want %v", got, want)
	}
	for field, message := range want {
		if got[field] != message {
			t.Errorf("%s: got %q, want %q", field, got[field], message)
		}
	}
}

func TestApplyChangesOnlySentFields(t *testing.T) {
	page := basePage()
	next, err := apply(page, Patch{OfficeNote: ptr("  Nová \n")})
	if err != nil || next.OfficeNote != "Nová" || !slices.Equal(changedFields(page, next), []string{"office_note"}) {
		t.Fatalf("got %+v, %v", next, err)
	}
	if page.OfficeNote != "Zavřeno 24. 12." {
		t.Error("the locked page must not be modified")
	}
	if next, err := apply(page, Patch{}); err != nil || len(changedFields(page, next)) != 0 {
		t.Errorf("an empty patch changes nothing, got %+v, %v", next, err)
	}
}

func TestApplyClearsEveryPart(t *testing.T) {
	next, err := apply(basePage(), Patch{
		OfficeHours: &[]OfficeHours{}, OfficeNote: ptr(" "), DirectionsHTML: ptr("<p></p>"), OutreachHTML: ptr("<ul><li><p> </p></li></ul>"),
	})
	if err != nil || len(next.OfficeHours) != 0 || next.OfficeNote != "" || next.DirectionsHTML != "" || next.OutreachHTML != "" {
		t.Fatalf("got %+v, %v", next, err)
	}
	if got := changedFields(basePage(), next); !slices.Equal(got, []string{"office_hours", "office_note", "directions_html", "outreach_html"}) {
		t.Errorf("got %v", got)
	}
}

func TestApplySanitizesWithTheListProfile(t *testing.T) {
	in := `<h2>Vlak</h2><blockquote>x</blockquote><ul class="c"><li>tram <a href="https://e.cz" target="_blank">4</a></li></ul><script>x</script>`
	want := `Vlakx<ul><li>tram <a href="https://e.cz">4</a></li></ul>`
	next, err := apply(basePage(), Patch{DirectionsHTML: &in, OutreachHTML: &in})
	if err != nil || next.DirectionsHTML != want || next.OutreachHTML != want {
		t.Fatalf("got %+v, %v", next, err)
	}
}

func TestOfficeHoursAreStoredInOrder(t *testing.T) {
	next, err := apply(basePage(), Patch{OfficeHours: &[]OfficeHours{
		{5, "09:00", "12:00"}, {1, " 13:00", "17:00 "}, {7, "00:00", "23:59"}, {1, "09:00", "12:00"}, {1, "12:00", "13:00"},
	}})
	if err != nil {
		t.Fatalf("touching intervals are allowed: %v", err)
	}
	want := []OfficeHours{{1, "09:00", "12:00"}, {1, "12:00", "13:00"}, {1, "13:00", "17:00"}, {5, "09:00", "12:00"}, {7, "00:00", "23:59"}}
	if !slices.Equal(next.OfficeHours, want) {
		t.Errorf("got %v, want %v", next.OfficeHours, want)
	}
}

func TestOfficeHoursOverlaps(t *testing.T) {
	base := OfficeHours{2, "09:00", "12:00"}
	for name, tc := range map[string]struct {
		second  OfficeHours
		overlap bool
	}{
		"same":            {base, true},
		"inside":          {OfficeHours{2, "10:00", "11:00"}, true},
		"around":          {OfficeHours{2, "08:00", "13:00"}, true},
		"over the start":  {OfficeHours{2, "08:00", "09:01"}, true},
		"over the end":    {OfficeHours{2, "11:59", "13:00"}, true},
		"touching before": {OfficeHours{2, "08:00", "09:00"}, false},
		"touching after":  {OfficeHours{2, "12:00", "13:00"}, false},
		"another day":     {OfficeHours{3, "09:00", "12:00"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := apply(basePage(), Patch{OfficeHours: &[]OfficeHours{base, tc.second}})
			if !tc.overlap {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			checkErrors(t, err, map[string]string{"office_hours[1].opens_at": overlapMessage})
		})
	}
}

// Indexes are those of the request, all errors come at once and an invalid
// row does not cause further overlap errors.
func TestOfficeHoursErrors(t *testing.T) {
	_, err := apply(basePage(), Patch{OfficeHours: &[]OfficeHours{
		{0, "09:00", "10:00"},
		{8, "", "24:00"},
		{1, "9:00", "10:00:00"},
		{1, "12:00", "12:00"},
		{1, "13:00", "09:00"},
		{1, "10:00", "14:00"},
		{1, "13:00", "15:00"},
		{1, "12:60", "13:00"},
	}})
	checkErrors(t, err, map[string]string{
		"office_hours[0].day":       dayMessage,
		"office_hours[1].day":       dayMessage,
		"office_hours[1].opens_at":  timeFormatMessage,
		"office_hours[1].closes_at": timeFormatMessage,
		"office_hours[2].opens_at":  timeFormatMessage,
		"office_hours[2].closes_at": timeFormatMessage,
		"office_hours[3].closes_at": closesAfterMessage,
		"office_hours[4].closes_at": closesAfterMessage,
		"office_hours[6].opens_at":  overlapMessage,
		"office_hours[7].opens_at":  timeFormatMessage,
	})
}

func TestOfficeHoursLimit(t *testing.T) {
	hours := []OfficeHours{}
	for day := 1; day <= 7; day++ {
		hours = append(hours, OfficeHours{day, "09:00", "12:00"}, OfficeHours{day, "13:00", "17:00"})
	}
	if next, err := apply(basePage(), Patch{OfficeHours: &hours}); err != nil || len(next.OfficeHours) != maxOfficeHours {
		t.Fatalf("got %+v, %v", next, err)
	}
	hours = append(hours, OfficeHours{7, "18:00", "19:00"})
	_, err := apply(basePage(), Patch{OfficeHours: &hours})
	checkErrors(t, err, map[string]string{"office_hours": "Must not contain more than 14 items."})
}

func TestTextLimits(t *testing.T) {
	note := strings.Repeat("ž", maxOfficeNoteLength)
	text := "<p>" + strings.Repeat("ž", maxVisibleTextChars) + "</p>"
	if _, err := apply(basePage(), Patch{OfficeNote: &note, DirectionsHTML: &text, OutreachHTML: &text}); err != nil {
		t.Fatalf("the limits themselves are allowed: %v", err)
	}
	note += "x"
	text = "<p>x</p>" + text
	html := strings.Repeat("<p><strong>x</strong></p>", maxHTMLLength/25+1)
	_, err := apply(basePage(), Patch{OfficeNote: &note, DirectionsHTML: &text, OutreachHTML: &html})
	checkErrors(t, err, map[string]string{
		"office_note":     "Must not exceed 300 characters.",
		"directions_html": "Must not exceed 5000 characters.",
		"outreach_html":   "Must not exceed 20000 characters of HTML.",
	})
}

func TestApplyRejectsNulls(t *testing.T) {
	_, err := apply(basePage(), Patch{Nulls: []string{"office_hours", "outreach_html"}})
	checkErrors(t, err, map[string]string{"office_hours": nullMessage, "outreach_html": nullMessage})
}

// The page has no draft, so a working text would be public at once.
func TestApplyRefusesTheWorkingTextMarker(t *testing.T) {
	_, err := apply(basePage(), Patch{
		OfficeNote:     ptr("[pracovní text] Zavřeno"),
		DirectionsHTML: ptr("<p>[PRACOVNÍ <strong>TEXT</strong>] Cesta</p>"),
		OutreachHTML:   ptr("<ul><li>[WORKING DRAFT]</li></ul>"),
	})
	checkErrors(t, err, map[string]string{
		"office_note": translation.MsgWorkingText, "directions_html": translation.MsgWorkingText, "outreach_html": translation.MsgWorkingText,
	})
	_, err = apply(basePage(), Patch{OfficeNote: ptr("[PRACOVNÍ TEXT]" + strings.Repeat("a", maxOfficeNoteLength))})
	checkErrors(t, err, map[string]string{"office_note": "Must not exceed 300 characters."})
}

func TestTextsThatCannotBeRepairedAreFieldErrors(t *testing.T) {
	broken := strings.Repeat("<em>", 600) + "x"
	_, err := apply(basePage(), Patch{DirectionsHTML: &broken, OutreachHTML: &broken})
	if got := fieldErrors(t, err); len(got) != 2 || got["directions_html"] != richtext.MsgUnstableHTML || got["outreach_html"] != richtext.MsgUnstableHTML {
		t.Errorf("got %v", got)
	}
}
