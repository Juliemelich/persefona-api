package main

import (
	"strings"
	"testing"
	"time"

	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/support"
)

// Every seed passes the API validation, so the seeded drafts can be edited
// and published in the admin.
func TestSeedDataPassesValidation(t *testing.T) {
	now := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	titles := map[string]bool{}
	for _, y := range seedYears {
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
