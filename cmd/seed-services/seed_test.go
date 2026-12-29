package main

import (
	"reflect"
	"strings"
	"testing"

	"github.com/Juliemelich/persefona-api/internal/services"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

func TestSeedServicesAreValidWorkingTextsThatCannotBePublished(t *testing.T) {
	groups := map[services.Group]int{}
	for _, seed := range seedServices {
		groups[seed.group]++
		in, err := services.PrepareInput(services.Input{Group: seed.group, Content: seed.cs})
		if err != nil {
			t.Fatalf("%s: %v", seed.cs.Title, err)
		}
		en, err := services.PrepareTranslation(seed.en)
		if err != nil {
			t.Fatalf("%s: %v", seed.en.Title, err)
		}
		if !reflect.DeepEqual(in.Content, seed.cs) || !reflect.DeepEqual(en, seed.en) {
			t.Errorf("%s: the API would store different texts", seed.cs.Title)
		}
		if !strings.Contains(in.Description, translation.WorkingTextMarker) || !strings.Contains(en.Description, translation.WorkingDraftMarker) {
			t.Errorf("%s: both descriptions must carry their marker", seed.cs.Title)
		}
		if in.DetailHTML != "" || en.DetailHTML != "" {
			t.Errorf("%s: the seed must not make up any details", seed.cs.Title)
		}
		// Both languages have the same parts.
		if (in.Eyebrow == "") != (en.Eyebrow == "") || len(in.Tags) != len(en.Tags) {
			t.Errorf("%s: the translation has other parts than the Czech text", seed.cs.Title)
		}
		all := strings.ToLower(strings.Join(append([]string{in.Title, in.Eyebrow, in.Description, en.Title, en.Eyebrow, en.Description}, append(in.Tags, en.Tags...)...), " "))
		for _, word := range []string{"akreditac", "accredit", "oběť", "agresor", "pachatel", "victim", "abuser", "perpetrator", "aggress"} {
			if strings.Contains(all, word) {
				t.Errorf("%s: the text must not contain %q", seed.cs.Title, word)
			}
		}
	}
	if groups[services.GroupViolence] != 4 || groups[services.GroupAnger] != 2 {
		t.Errorf("unexpected groups %v", groups)
	}
}
