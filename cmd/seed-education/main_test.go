package main

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Juliemelich/persefona-api/internal/translation"
)

func TestSeedStepsAreMarkedAndFitTheLimits(t *testing.T) {
	if len(seedSteps) != 4 {
		t.Fatalf("got %d items", len(seedSteps))
	}
	for _, s := range seedSteps {
		if !translation.HasWorkingTextMarker(s.Text) {
			t.Errorf("%s: the marker must keep it from being published", s.Title)
		}
		if utf8.RuneCountInString(s.Title) > 60 || utf8.RuneCountInString(s.Text) > 400 || strings.TrimSpace(s.Text) != s.Text {
			t.Errorf("%s: the API would not store it as it is", s.Title)
		}
	}
}
