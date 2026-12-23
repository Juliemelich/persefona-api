package courses

import "testing"

func TestNextFreeSlug(t *testing.T) {
	cases := []struct {
		base  string
		taken []string
		want  string
	}{
		{"pravo", nil, "pravo"},
		{"pravo", []string{"pravo"}, "pravo-2"},
		{"pravo", []string{"pravo", "pravo-2", "pravo-4"}, "pravo-3"},
		// Reserved for the future course feedback endpoint.
		{"feedbacks", nil, "feedbacks-2"},
		{"feedbacks", []string{"feedbacks-2"}, "feedbacks-3"},
		{"feedbacks-kurz", nil, "feedbacks-kurz"},
	}
	for _, tc := range cases {
		if got := nextFreeSlug(tc.base, tc.taken); got != tc.want {
			t.Errorf("nextFreeSlug(%q, %v) = %q, want %q", tc.base, tc.taken, got, tc.want)
		}
	}
}

func TestBaseSlugOfFeedbacksTitle(t *testing.T) {
	if got := nextFreeSlug(baseSlug("Feedbacks"), nil); got != "feedbacks-2" {
		t.Fatalf("a course titled Feedbacks must not get the reserved slug, got %q", got)
	}
}
