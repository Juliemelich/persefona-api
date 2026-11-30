package articles

import (
	"strconv"
	"strings"
)

const (
	// maxSlugLength caps the slug derived from a title; collision suffixes
	// ("-2", "-3", ...) may extend it slightly.
	maxSlugLength = 80
	// fallbackSlug is used when a title contains no slug characters at all.
	fallbackSlug = "clanek"
)

// transliterations maps the non-ASCII letters expected in Czech (and common
// Western European) titles to ASCII. Letters not listed here, and every other
// non-alphanumeric character, become a separator.
var transliterations = map[rune]string{
	'á': "a", 'ä': "a", 'à': "a", 'â': "a", 'å': "a", 'ą': "a",
	'č': "c", 'ç': "c", 'ć': "c",
	'ď': "d",
	'é': "e", 'ě': "e", 'ë': "e", 'è': "e", 'ê': "e", 'ę': "e",
	'í': "i", 'ï': "i", 'ì': "i", 'î': "i",
	'ľ': "l", 'ĺ': "l", 'ł': "l",
	'ň': "n", 'ñ': "n", 'ń': "n",
	'ó': "o", 'ö': "o", 'ò': "o", 'ô': "o", 'ő': "o", 'ø': "o",
	'ř': "r", 'ŕ': "r",
	'š': "s", 'ś': "s", 'ß': "ss",
	'ť': "t",
	'ú': "u", 'ů': "u", 'ü': "u", 'ù': "u", 'û': "u", 'ű': "u",
	'ý': "y", 'ÿ': "y",
	'ž': "z", 'ź': "z", 'ż': "z",
}

// Slugify converts a title into a lowercase ASCII slug of [a-z0-9] runs joined
// by single dashes. It returns "" when the title has no slug characters.
func Slugify(title string) string {
	var b strings.Builder
	pendingDash := false
	for _, r := range strings.ToLower(title) {
		var part string
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			part = string(r)
		default:
			part = transliterations[r]
		}
		if part == "" {
			pendingDash = b.Len() > 0
			continue
		}
		if pendingDash {
			b.WriteByte('-')
			pendingDash = false
		}
		b.WriteString(part)
	}

	slug := b.String()
	if len(slug) > maxSlugLength {
		slug = slug[:maxSlugLength]
		if i := strings.LastIndexByte(slug, '-'); i > 0 {
			slug = slug[:i]
		}
	}
	return strings.Trim(slug, "-")
}

// baseSlug is the collision-free candidate for a title before suffixing.
func baseSlug(title string) string {
	if slug := Slugify(title); slug != "" {
		return slug
	}
	return fallbackSlug
}

// nextFreeSlug returns base when it is not taken, otherwise the first of
// base-2, base-3, ... that is not taken.
func nextFreeSlug(base string, taken []string) string {
	used := make(map[string]struct{}, len(taken))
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
