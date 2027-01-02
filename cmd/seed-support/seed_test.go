package main

import (
	"strings"
	"testing"
	"time"

	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/support"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

// Every seed passes the API validation, so the seeded drafts can be edited
// and published in the admin. The same holds for a test deployment.
func TestSeedDataPassesValidation(t *testing.T) {
	now := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	checkYears(t, seedYears, now)
	checkYears(t, stagingDrafts(seedYears), now)
}

func checkYears(t *testing.T, years []yearSeed, now time.Time) {
	t.Helper()
	titles := map[string]bool{}
	for _, y := range years {
		year := y.Year
		if _, err := support.ParseYearRequest(domain.SupportYearRequest{Year: &year, Intro: &y.Intro}, nil, true, now); err != nil {
			t.Errorf("year %d: %v", y.Year, err)
		}
		for _, p := range y.Projects {
			req := domain.ProjectRequest{Title: &p.Title, Perex: &p.Perex, StartsOn: &p.StartsOn}
			if p.EndsOn != "" {
				req.EndsOn = domain.NullableString{Set: true, Value: &p.EndsOn}
			}
			if _, err := support.ParseProjectRequest(req, nil, true); err != nil {
				t.Errorf("%q: %v", p.Title, err)
			}
			if !strings.HasPrefix(p.Title, "Ukázkový projekt") || (p.Funder != "" && !strings.HasPrefix(p.Funder, "Ukázkový poskytovatel")) {
				t.Errorf("%q: seed texts must be obvious placeholders", p.Title)
			}
			if titles[p.Title] {
				t.Errorf("%q: duplicate seed project", p.Title)
			}
			titles[p.Title] = true
		}
	}
}

func TestStagingYearsCarryTheMarker(t *testing.T) {
	for i, y := range stagingDrafts(seedYears) {
		if !strings.HasPrefix(y.Intro, translation.WorkingTextMarker+" ") || strings.Contains(seedYears[i].Intro, translation.WorkingTextMarker) {
			t.Errorf("year %d: unexpected intro %q", y.Year, y.Intro)
		}
		for j, p := range y.Projects {
			if !strings.HasPrefix(p.Perex, translation.WorkingTextMarker+" ") || strings.Contains(seedYears[i].Projects[j].Perex, translation.WorkingTextMarker) {
				t.Errorf("year %d: unexpected project perex %q", y.Year, p.Perex)
			}
		}
	}
}
