package support

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

func ptr[T any](v T) *T { return &v }

func set(v string) domain.NullableString { return domain.NullableString{Set: true, Value: &v} }
func null() domain.NullableString        { return domain.NullableString{Set: true} }
func fieldErrors(t *testing.T, err error) map[string]string {
	t.Helper()
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected a validation error, got %v", err)
	}
	out := map[string]string{}
	for _, e := range ve.Errors {
		out[e.Field] = e.Message
	}
	return out
}

func TestParseFunderRequest(t *testing.T) {
	in, err := ParseFunderRequest(domain.FunderRequest{Name: ptr("  Jihomoravský kraj "), LogoAlt: set("  ")}, nil, true)
	if err != nil || *in.Name != "Jihomoravský kraj" || !in.LogoAltSet || in.LogoAlt != nil {
		t.Fatalf("expected trimmed name and cleared alt, got %+v %v", in, err)
	}

	got := fieldErrors(t, func() error { _, err := ParseFunderRequest(domain.FunderRequest{}, nil, true); return err }())
	if got["name"] != msgNameRequired {
		t.Errorf("create without name: %v", got)
	}
	if _, err := ParseFunderRequest(domain.FunderRequest{}, nil, false); err != nil {
		t.Errorf("an empty PATCH is valid, got %v", err)
	}
	got = fieldErrors(t, func() error {
		_, err := ParseFunderRequest(domain.FunderRequest{Name: ptr(strings.Repeat("ž", 201)), LogoAlt: set(strings.Repeat("a", 301))}, nil, false)
		return err
	}())
	if got["name"] != "Must not exceed 200 characters." || got["logo_alt"] != "Must not exceed 300 characters." {
		t.Errorf("limits: %v", got)
	}
	if _, err := ParseFunderRequest(domain.FunderRequest{Name: ptr(strings.Repeat("ž", 200))}, nil, true); err != nil {
		t.Errorf("200 characters must pass, got %v", err)
	}
	got = fieldErrors(t, func() error { _, err := ParseFunderRequest(domain.FunderRequest{}, []string{"name"}, true); return err }())
	if len(got) != 1 || got["name"] != msgNull {
		t.Errorf("null name: %v", got)
	}
	in, err = ParseFunderRequest(domain.FunderRequest{LogoAlt: null()}, nil, false)
	if err != nil || !in.LogoAltSet || in.LogoAlt != nil {
		t.Errorf("null logo_alt clears it, got %+v %v", in, err)
	}
}

func TestParseProjectRequestOnCreate(t *testing.T) {
	in, err := ParseProjectRequest(domain.ProjectRequest{
		Title: ptr(" Projekt "), Perex: ptr(" Popis "), StartsOn: ptr("2026-01-01"),
		EndsOn: set("2026-12-31"), FunderID: set("3"),
	}, nil, true)
	if err != nil {
		t.Fatalf("unexpected error %v", err)
	}
	if *in.Title != "Projekt" || *in.Perex != "Popis" || formatDate(*in.StartsOn) != "2026-01-01" ||
		formatDate(*in.EndsOn) != "2026-12-31" || *in.FunderID != 3 {
		t.Errorf("unexpected input %+v", in)
	}

	got := fieldErrors(t, func() error { _, err := ParseProjectRequest(domain.ProjectRequest{}, nil, true); return err }())
	want := map[string]string{"title": msgTitleRequired, "perex": msgPerexRequired, "starts_on": msgStartsOnRequired}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("required fields: got %v, want %v", got, want)
	}

	got = fieldErrors(t, func() error {
		_, err := ParseProjectRequest(domain.ProjectRequest{Title: ptr(" "), Perex: ptr(" "), StartsOn: ptr(" ")}, nil, true)
		return err
	}())
	if !reflect.DeepEqual(got, want) {
		t.Errorf("blank fields: got %v, want %v", got, want)
	}
}

func TestParseProjectRequestLimitsDatesAndFunder(t *testing.T) {
	cases := map[string]struct {
		req   domain.ProjectRequest
		field string
		msg   string
	}{
		"long title":        {domain.ProjectRequest{Title: ptr(strings.Repeat("a", 201))}, "title", "Must not exceed 200 characters."},
		"long perex":        {domain.ProjectRequest{Perex: ptr(strings.Repeat("ř", 601))}, "perex", "Must not exceed 600 characters."},
		"bad date":          {domain.ProjectRequest{StartsOn: ptr("1. 1. 2026")}, "starts_on", msgDateInvalid},
		"impossible date":   {domain.ProjectRequest{StartsOn: ptr("2026-02-30")}, "starts_on", msgDateInvalid},
		"date with time":    {domain.ProjectRequest{StartsOn: ptr("2026-01-01T00:00:00Z")}, "starts_on", msgDateInvalid},
		"too early":         {domain.ProjectRequest{StartsOn: ptr("1989-12-31")}, "starts_on", msgDateRange},
		"too late end":      {domain.ProjectRequest{EndsOn: set("2101-01-01")}, "ends_on", msgDateRange},
		"end before start":  {domain.ProjectRequest{StartsOn: ptr("2026-02-01"), EndsOn: set("2026-01-31")}, "ends_on", msgPeriod},
		"funder not number": {domain.ProjectRequest{FunderID: set("abc")}, "funder_id", msgFunderNotFound},
		"funder zero":       {domain.ProjectRequest{FunderID: set("0")}, "funder_id", msgFunderNotFound},
		"null title":        {domain.ProjectRequest{}, "title", msgNull},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			var nulls []string
			if tc.msg == msgNull {
				nulls = []string{tc.field}
			}
			got := fieldErrors(t, func() error { _, err := ParseProjectRequest(tc.req, nulls, false); return err }())
			if got[tc.field] != tc.msg {
				t.Errorf("expected %q on %s, got %v", tc.msg, tc.field, got)
			}
		})
	}

	in, err := ParseProjectRequest(domain.ProjectRequest{EndsOn: null(), FunderID: set("")}, nil, false)
	if err != nil || !in.EndsOnSet || in.EndsOn != nil || !in.FunderIDSet || in.FunderID != nil {
		t.Errorf("null end and empty funder clear them, got %+v %v", in, err)
	}
	in, err = ParseProjectRequest(domain.ProjectRequest{StartsOn: ptr("2026-01-01"), EndsOn: set("2026-01-01")}, nil, false)
	if err != nil || in.EndsOn == nil {
		t.Errorf("a one-day project is valid, got %v", err)
	}
}

func TestParseYearRequest(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	for _, year := range []int{2005, 2007, 2026, 2027} {
		if _, err := ParseYearRequest(domain.SupportYearRequest{Year: ptr(year)}, nil, true, now); err != nil {
			t.Errorf("%d: expected valid, got %v", year, err)
		}
	}
	for _, year := range []int{2004, 2028, 1990} {
		got := fieldErrors(t, func() error {
			_, err := ParseYearRequest(domain.SupportYearRequest{Year: ptr(year)}, nil, true, now)
			return err
		}())
		if got["year"] != msgYearRange {
			t.Errorf("%d: expected range error, got %v", year, got)
		}
	}
	got := fieldErrors(t, func() error { _, err := ParseYearRequest(domain.SupportYearRequest{}, nil, true, now); return err }())
	if got["year"] != msgYearRequired {
		t.Errorf("missing year: %v", got)
	}
	got = fieldErrors(t, func() error {
		_, err := ParseYearRequest(domain.SupportYearRequest{Intro: ptr(strings.Repeat("a", 1001))}, []string{"year"}, false, now)
		return err
	}())
	if got["intro"] != "Must not exceed 1000 characters." || got["year"] != msgNull {
		t.Errorf("intro limit and null year: %v", got)
	}
	in, err := ParseYearRequest(domain.SupportYearRequest{Intro: ptr("  Úvod  ")}, nil, false, now)
	if err != nil || *in.Intro != "Úvod" || in.Year != nil {
		t.Errorf("intro is trimmed, got %+v %v", in, err)
	}
}

func TestParseProjectIDs(t *testing.T) {
	ids, err := ParseProjectIDs([]string{"12", " 7 ", "3"})
	if err != nil || !reflect.DeepEqual(ids, []int{12, 7, 3}) {
		t.Fatalf("got %v %v", ids, err)
	}
	if ids, err := ParseProjectIDs([]string{}); err != nil || len(ids) != 0 {
		t.Errorf("an empty list is valid, got %v %v", ids, err)
	}
	got := fieldErrors(t, func() error { _, err := ParseProjectIDs(nil); return err }())
	if got["project_ids"] != msgProjectIDsRequired {
		t.Errorf("missing list: %v", got)
	}
	got = fieldErrors(t, func() error { _, err := ParseProjectIDs([]string{"1", "x", "1", "-2", "2", "2"}); return err }())
	want := map[string]string{
		"project_ids[1]": msgProjectNotFound,
		"project_ids[2]": msgDuplicate,
		"project_ids[3]": msgProjectNotFound,
		"project_ids[5]": msgDuplicate,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	many := make([]string, 51)
	for i := range many {
		many[i] = "1"
	}
	got = fieldErrors(t, func() error { _, err := ParseProjectIDs(many); return err }())
	if got["project_ids"] != "Must not contain more than 50 items." {
		t.Errorf("too many: %v", got)
	}
}

func TestDiffProjects(t *testing.T) {
	cases := map[string]struct {
		before, after   []int
		added, removed  []int
		reordered, some bool
	}{
		"unchanged":       {[]int{1, 2, 3}, []int{1, 2, 3}, []int{}, []int{}, false, false},
		"empty to empty":  {[]int{}, []int{}, []int{}, []int{}, false, false},
		"swap":            {[]int{1, 2, 3}, []int{2, 1, 3}, []int{}, []int{}, true, true},
		"append":          {[]int{1, 2}, []int{1, 2, 3}, []int{3}, []int{}, false, true},
		"insert first":    {[]int{1, 2}, []int{3, 1, 2}, []int{3}, []int{}, false, true},
		"remove":          {[]int{1, 2, 3}, []int{1, 3}, []int{}, []int{2}, false, true},
		"remove all":      {[]int{1, 2}, []int{}, []int{}, []int{1, 2}, false, true},
		"replace + order": {[]int{1, 2, 3}, []int{3, 4, 1}, []int{4}, []int{2}, true, true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			c := diffProjects(tc.before, tc.after)
			if !reflect.DeepEqual(c.added, tc.added) || !reflect.DeepEqual(c.removed, tc.removed) ||
				c.reordered != tc.reordered || c.any() != tc.some {
				t.Errorf("got %+v any=%v", c, c.any())
			}
		})
	}
}

func TestYearWorkingText(t *testing.T) {
	y := &SupportYear{Intro: "[pracovní text]", Projects: []YearProject{
		{Title: "A", Perex: "a"},
		{Title: "[WORKING DRAFT] B", Perex: "[PRACOVNÍ TEXT] b", FunderName: ptr("[PRACOVNÍ TEXT]"), FunderLogoAlt: ptr("[working draft]")},
	}}
	want := map[string]string{}
	for _, field := range []string{"intro", "projects[1].title", "projects[1].perex", "projects[1].funder_name", "projects[1].funder_logo_alt"} {
		want[field] = translation.MsgWorkingText
	}
	if got := fieldErrors(t, yearWorkingText(y)); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if err := yearWorkingText(&SupportYear{Projects: y.Projects[:1]}); err != nil {
		t.Errorf("unexpected error %v", err)
	}
}
