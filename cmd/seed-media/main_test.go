package main

import (
	"strings"
	"testing"
	"time"

	"github.com/Juliemelich/persefona-api/internal/mediaitems"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

func TestSeedItemsAreMarkedTestData(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	for _, item := range seedItems {
		if !translation.HasWorkingTextMarker(item.Title) {
			t.Errorf("%s: the marker must keep it from being published", item.URL)
		}
		if !strings.HasPrefix(item.Outlet, "Testovací ") || !strings.HasPrefix(item.URL, "https://example.com/testovaci-") {
			t.Errorf("%s: must be recognisable as test data", item.URL)
		}
		if got, err := mediaitems.Prepare(item, now); err != nil || got != item {
			t.Errorf("%s: the API would not store it as it is: %+v, %v", item.URL, got, err)
		}
	}
}
