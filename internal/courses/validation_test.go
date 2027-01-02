package courses

import (
	"errors"
	"strings"
	"testing"

	"github.com/Juliemelich/persefona-api/internal/translation"
)

// fieldsOf returns the comma-separated error fields of a validation error.
func fieldsOf(t *testing.T, err error) string {
	t.Helper()
	if err == nil {
		return ""
	}
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected a validation error, got %v", err)
	}
	fields := make([]string, 0, len(ve.Errors))
	for _, e := range ve.Errors {
		fields = append(fields, e.Field+"="+e.Message)
	}
	return strings.Join(fields, ",")
}

func TestSameTextIgnoresCaseAndWhitespace(t *testing.T) {
	cases := []struct {
		a, b string
		same bool
	}{
		{"Akreditace MPSV", "akreditace mpsv", true},
		{"Akreditace  MPSV", "Akreditace MPSV", true},
		{"Akreditace\tMPSV", "AKREDITACE MPSV", true},
		{"Akreditace MPSV", "Akreditace MPSV.", false},
		{"Policisté", "Policiste", false},
	}
	for _, tc := range cases {
		if got := sameText(tc.a, tc.b); got != tc.same {
			t.Errorf("sameText(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.same)
		}
	}
}

func TestPrepareContentRejectsDuplicateItems(t *testing.T) {
	_, err := prepareContent(Input{
		Title:   "Kurz",
		Meta:    []string{"Akreditace MPSV", "akreditace  mpsv"},
		ForWhom: []string{"A", "B", "a"},
		Outcome: []string{"X", "Y"},
		Program: []ProgramBlock{{No: "01", Title: "A"}, {No: "01", Title: "B"}},
	})
	want := "meta[1]=Duplicate item.,for_whom[2]=Duplicate item.,program[1].no=Duplicate item."
	if got := fieldsOf(t, err); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestPrepareContentBlankItemsAreNotDuplicates(t *testing.T) {
	_, err := prepareContent(Input{Title: "Kurz", Meta: []string{"", " "}})
	want := "meta[0]=Item must not be blank.,meta[1]=Item must not be blank."
	if got := fieldsOf(t, err); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestIsAllCaps(t *testing.T) {
	cases := map[string]bool{
		"":                             false,
		"PR":                           false,
		"PRA":                          false,
		"PR · HR":                      true, // four letters: no longer an abbreviation
		"PRÁVO":                        true,
		"PSYCHOLOGIE · PRÁCE S AGRESÍ": true,
		"Psychologie · práce s agresí": false,
		"Právo":                        false,
		"Práce s PR":                   false,
		"1234 · 56":                    false,
	}
	for v, want := range cases {
		if got := isAllCaps(v); got != want {
			t.Errorf("isAllCaps(%q) = %v, want %v", v, got, want)
		}
	}
}

func TestPrepareContentRejectsAllCapsField(t *testing.T) {
	_, err := prepareContent(Input{Title: "Kurz", Field: " ŽIVOT "})
	want := "field=Write the field in normal case; the website capitalises it."
	if got := fieldsOf(t, err); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestPrepareContentKeepsHoursOutOfMeta(t *testing.T) {
	_, err := prepareContent(Input{
		Title: "Kurz",
		Hours: "Jednodenní · 8 vyučovacích hodin",
		Meta:  []string{"Akreditace MPSV", "jednodenní ·  8 vyučovacích hodin"},
	})
	want := "meta[1]=Must not repeat hours."
	if got := fieldsOf(t, err); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}

	// Without hours, meta is not compared.
	if _, err := prepareContent(Input{Title: "Kurz", Meta: []string{"Jednodenní"}}); err != nil {
		t.Fatalf("unexpected error %v", err)
	}
}

func TestPrepareContentLimitsFollowTheWebsite(t *testing.T) {
	at := func(n int) string { return strings.Repeat("á", n) }
	// Exactly at every limit passes.
	ok := Input{
		Title: at(120), Field: at(60), Hours: at(60), Lead: at(300),
		Meta:    []string{strings.Repeat("b", 60), "2", "3", "4", "5", "6"},
		Program: []ProgramBlock{{No: "0001", Title: "T"}},
	}
	if _, err := prepareContent(ok); err != nil {
		t.Fatalf("values at the limits must pass: %v", err)
	}

	_, err := prepareContent(Input{
		Title: at(121), Field: at(61), Hours: at(61), Lead: at(301),
		Meta:    []string{strings.Repeat("b", 61)},
		Program: []ProgramBlock{{No: "00001", Title: "T"}},
	})
	want := "field=Must not exceed 60 characters.,title=Must not exceed 120 characters.,lead=Must not exceed 300 characters.,hours=Must not exceed 60 characters.," +
		"meta[0]=Must not exceed 60 characters.,program[0].no=Must not exceed 4 characters."
	if got := fieldsOf(t, err); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}

	_, err = prepareContent(Input{Title: "Kurz", Meta: []string{"1", "2", "3", "4", "5", "6", "7"}})
	if got := fieldsOf(t, err); got != "meta=Must not contain more than 6 items." {
		t.Fatalf("got %q", got)
	}
}

func TestWorkingTextCannotBePublished(t *testing.T) {
	cs, en := "[PRACOVNÍ TEXT] a", "b [working  draft]"
	c := &Course{
		CourseMinimal: CourseMinimal{Title: cs, Field: en, Lead: cs, Hours: en},
		Meta:          []string{"a", cs},
		DetailLead:    en,
		ForWhom:       []string{cs},
		Outcome:       []string{"a", en},
		Program:       []ProgramBlock{{No: "01", Title: "a", Text: "b"}, {No: "02", Title: cs, Text: en}},
		Lektor:        cs,
	}
	fields := []string{
		"title", "field", "lead", "hours", "meta[1]", "detail_lead", "for_whom[0]", "outcome[1]",
		"program[1].title", "program[1].text", "lektor",
	}
	want := strings.Join(fields, "="+translation.MsgWorkingText+",") + "=" + translation.MsgWorkingText
	if got := fieldsOf(t, validateForPublish(c)); got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}

	// A draft may hold the marker.
	if _, err := prepareContent(Input{Title: cs, Lead: cs}); err != nil {
		t.Errorf("unexpected error %v", err)
	}
}
