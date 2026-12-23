package articles

import (
	"strings"

	"github.com/Juliemelich/persefona-api/internal/richtext"
)

// wordsPerMinute is the reading speed used for the default reading time.
const wordsPerMinute = 200

// DefaultReadingMinutes estimates the reading time as
// ceil(words / wordsPerMinute), with a minimum of one minute. Words are
// counted in the text with HTML tags removed.
func DefaultReadingMinutes(s string) int {
	words := len(strings.Fields(richtext.PlainText(s)))
	minutes := (words + wordsPerMinute - 1) / wordsPerMinute
	return max(minutes, 1)
}
