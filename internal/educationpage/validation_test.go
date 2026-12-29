package educationpage

import (
	"errors"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/Juliemelich/persefona-api/internal/translation"
)

func ptr[T any](v T) *T { return &v }

func checkErrors(t *testing.T, err error, want map[string]string) {
	t.Helper()
	got := map[string]string{}
	var validationErr *ValidationError
	if errors.As(err, &validationErr) {
		for _, e := range validationErr.Errors {
			got[e.Field] = e.Message
		}
	} else if err != nil {
		t.Fatalf("got %v", err)
	}
	if !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestApply(t *testing.T) {
	now := time.Now()
	draft := EducationPage{Steps: []Step{{"A", "a"}}}
	withPhoto := EducationPage{PhotoKey: ptr("pages/education/x"), PhotoAlt: "Alt"}
	published := draft
	published.PublishedAt = &now
	photoOnly := withPhoto
	photoOnly.PublishedAt = &now

	for name, tc := range map[string]struct {
		current EducationPage
		patch   Patch
		want    map[string]string
	}{
		"nulls":                    {draft, Patch{Nulls: []string{"steps"}}, map[string]string{"steps": nullMessage}},
		"too many":                 {draft, Patch{Steps: ptr(make([]Step, 9))}, map[string]string{"steps": "Must not contain more than 8 items."}},
		"blank":                    {draft, Patch{Steps: &[]Step{{" ", "\n"}}}, map[string]string{"steps[0].title": titleRequiredMessage, "steps[0].text": textRequiredMessage}},
		"too long":                 {draft, Patch{Steps: &[]Step{{strings.Repeat("ž", 61), strings.Repeat("ž", 401)}}}, map[string]string{"steps[0].title": "Must not exceed 60 characters.", "steps[0].text": "Must not exceed 400 characters."}},
		"at limit":                 {draft, Patch{Steps: &[]Step{{strings.Repeat("ž", 60), strings.Repeat("ž", 400)}}}, nil},
		"duplicate":                {draft, Patch{Steps: &[]Step{{"Kurz  je", "a"}, {"kurz JE", "b"}}}, map[string]string{"steps[1].title": duplicateTitleMessage}},
		"marker in a draft":        {draft, Patch{Steps: &[]Step{{"A", "[PRACOVNÍ TEXT] a"}}}, nil},
		"marker on the website":    {published, Patch{Steps: &[]Step{{"[pracovní text] A", "[PRACOVNÍ TEXT] a"}}}, map[string]string{"steps[0].title": translation.MsgWorkingText, "steps[0].text": translation.MsgWorkingText}},
		"empty draft":              {draft, Patch{Steps: &[]Step{}}, nil},
		"empty on the website":     {published, Patch{Steps: &[]Step{}}, map[string]string{"steps": contentPublishedMessage}},
		"photo alone is content":   {photoOnly, Patch{Steps: &[]Step{}}, nil},
		"alt without a photo":      {draft, Patch{PhotoAlt: ptr("Alt")}, map[string]string{"photo_alt": photoAltWithoutPhoto}},
		"no alt of no photo":       {draft, Patch{PhotoAlt: ptr(" ")}, nil},
		"photo without an alt":     {withPhoto, Patch{PhotoAlt: ptr(" ")}, map[string]string{"photo_alt": photoAltRequiredMessage}},
		"long alt":                 {withPhoto, Patch{PhotoAlt: ptr(strings.Repeat("a", 301))}, map[string]string{"photo_alt": "Must not exceed 300 characters."}},
		"marker in the public alt": {photoOnly, Patch{PhotoAlt: ptr("[PRACOVNÍ TEXT]")}, map[string]string{"photo_alt": translation.MsgWorkingText}},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := apply(&tc.current, tc.patch)
			checkErrors(t, err, tc.want)
		})
	}
}

func TestPublishNeedsContentWithoutTheMarker(t *testing.T) {
	checkErrors(t, publishable(&EducationPage{}, contentNeededMessage), map[string]string{"steps": contentNeededMessage})
	checkErrors(t, publishable(&EducationPage{Steps: []Step{{"A", "[PRACOVNÍ TEXT] a"}}}, contentNeededMessage), map[string]string{"steps[0].text": translation.MsgWorkingText})
	checkErrors(t, publishable(&EducationPage{Steps: []Step{{"A", "a"}}}, contentNeededMessage), nil)
}
