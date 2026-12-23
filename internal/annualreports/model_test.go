package annualreports

import "testing"

func TestValidateYear(t *testing.T) {
	for _, y := range []int{1990, 2024, 2100} {
		if got, err := validateYear(ptr(y)); err != nil || got != y {
			t.Errorf("%d: expected valid, got %d, %v", y, got, err)
		}
	}
	cases := map[string]*int{msgYearRequired: nil, msgYearRange: ptr(1989)}
	for want, year := range cases {
		if _, err := validateYear(year); validationMessage(err) != want {
			t.Errorf("expected %q, got %v", want, err)
		}
	}
	if _, err := validateYear(ptr(2101)); validationMessage(err) != msgYearRange {
		t.Errorf("2101: expected %q, got %v", msgYearRange, err)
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
