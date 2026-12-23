package courses

import (
	"strconv"

	"github.com/Juliemelich/persefona-api/internal/articles"
)

// fallbackSlug is used when a title contains no slug characters at all.
const fallbackSlug = "kurz"

// baseSlug is the collision-free candidate for a title before suffixing. It
// uses the article slug rules (lowercase ASCII, Czech transliteration, single
// dashes, at most 80 characters) so both domains generate slugs alike.
func baseSlug(title string) string {
	if slug := articles.Slugify(title); slug != "" {
		return slug
	}
	return fallbackSlug
}

// reservedSlugs are paths under /v1/courses/ kept for future endpoints
// (course feedback), so no course can claim them. They count as taken.
var reservedSlugs = []string{"feedbacks"}

// nextFreeSlug returns base when it is neither taken nor reserved, otherwise
// the first of base-2, base-3, ... that is free.
func nextFreeSlug(base string, taken []string) string {
	used := make(map[string]struct{}, len(taken)+len(reservedSlugs))
	for _, s := range reservedSlugs {
		used[s] = struct{}{}
	}
	for _, s := range taken {
		used[s] = struct{}{}
	}
	if _, ok := used[base]; !ok {
		return base
	}
	for n := 2; ; n++ {
		candidate := base + "-" + strconv.Itoa(n)
		if _, ok := used[candidate]; !ok {
			return candidate
		}
	}
}
