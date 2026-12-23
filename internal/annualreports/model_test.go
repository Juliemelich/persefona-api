package annualreports

import (
	"testing"
	"time"
)

func TestValidateYear(t *testing.T) {
	now := time.Date(2026, 12, 31, 23, 0, 0, 0, time.UTC)
	for _, y := range []int{1990, 2024, 2026} {
		if got, err := validateYear(ptr(y), now); err != nil || got != y {
			t.Errorf("%d: expected valid, got %d, %v", y, got, err)
		}
	}
	cases := map[string]*int{msgYearRequired: nil, msgYearRange: ptr(1989)}
	for want, year := range cases {
		if _, err := validateYear(year, now); validationMessage(err) != want {
			t.Errorf("expected %q, got %v", want, err)
		}
	}
	// A report on a future year cannot exist yet.
	for _, y := range []int{2027, 2101} {
		if _, err := validateYear(ptr(y), now); validationMessage(err) != msgYearRange {
			t.Errorf("%d: expected %q, got %v", y, msgYearRange, err)
		}
	}
	if _, err := validateYear(ptr(2027), now.AddDate(0, 0, 1)); err != nil {
		t.Errorf("2027 must be valid once 2027 starts, got %v", err)
	}
}

func TestTitleAndDownloadName(t *testing.T) {
	r := &AnnualReport{Year: 2024}
	if r.Title() != "Výroční zpráva 2024" || DownloadName(2024) != "vyrocni-zprava-2024.pdf" {
		t.Fatalf("unexpected %q, %q", r.Title(), DownloadName(2024))
	}
}

func validationMessage(err error) string {
	v, ok := err.(*ValidationError)
	if !ok || len(v.Errors) != 1 || v.Errors[0].Field != "year" {
		return ""
	}
	return v.Errors[0].Message
}
