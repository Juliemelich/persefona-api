package pages

import (
	"slices"
	"strconv"

	"github.com/Juliemelich/persefona-api/internal/articles"
)

// fallbackSlug is used when a title contains no slug characters at all.
const fallbackSlug = "stranka"

// baseSlug follows the slug rules of articles.
func baseSlug(title string) string {
	if slug := articles.Slugify(title); slug != "" {
		return slug
	}
	return fallbackSlug
}

// nextFreeSlug returns base when it is not taken, otherwise the first of
// base-2, base-3, ... that is free.
func nextFreeSlug(base string, taken []string) string {
	candidate := base
	for n := 2; slices.Contains(taken, candidate); n++ {
		candidate = base + "-" + strconv.Itoa(n)
	}
	return candidate
}
