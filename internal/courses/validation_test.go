package courses

import (
	"errors"
	"strings"
	"testing"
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
