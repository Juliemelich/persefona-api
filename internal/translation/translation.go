// Package translation holds what every translated record shares: the
// languages, the publication state, the hash that detects a changed Czech
// original and the marker that keeps working texts off the website. Czech
// stays in the main table of each domain; a translation is one row of its
// <entity>_translations table. Every domain keeps its own queries and field
// validation.
package translation

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"
)

// Language is a language code as used in ?lang=, in the admin paths and in
// the language column.
type Language string

const (
	// Czech is the original of every record and has no translation row.
	Czech   Language = "cs"
	English Language = "en"
)

// targets are the languages a record can be translated into. A new one also
// needs the CHECK of each <entity>_translations table extended.
var targets = []Language{English}

var (
	ErrUnsupportedLanguage = errors.New("unsupported language")
	// ErrNotAvailable means a public request for a missing or unpublished
	// translation. Czech is never served in its place.
	ErrNotAvailable     = errors.New("translation not available")
	ErrNotFound         = errors.New("translation not found")
	ErrAlreadyPublished = errors.New("translation is already published")
	ErrNotPublished     = errors.New("translation is not published")
)

// Response messages of the errors above. The admin translates each to Czech.
const (
	MsgUnsupportedLanguage = "Unsupported language."
	MsgNotAvailable        = "Translation not available."
	MsgNotFound            = "Translation not found."
	MsgAlreadyPublished    = "Translation is already published."
	MsgNotPublished        = "Translation is not published."
	// MsgWorkingText is a field error: the field still contains
	// WorkingDraftMarker or WorkingTextMarker.
	MsgWorkingText = "Remove the working text marker before publishing."
)

// FromQuery returns the language of ?lang=: Czech when the parameter is
// missing, ErrUnsupportedLanguage for any other value than a known language,
// including an empty one.
func FromQuery(q url.Values) (Language, error) {
	if !q.Has("lang") {
		return Czech, nil
	}
	lang := Language(q.Get("lang"))
	if lang == Czech {
		return Czech, nil
	}
	return ParseTarget(string(lang))
}

// ParseTarget returns the language of a translation. Czech is the original,
// so it is not one.
func ParseTarget(code string) (Language, error) {
	if lang := Language(code); slices.Contains(targets, lang) {
		return lang, nil
	}
	return "", ErrUnsupportedLanguage
}

// Status is the state of a translation shown to staff. Whether the Czech
// original has changed since is reported separately, see IsOutdated.
type Status string

const (
	StatusMissing   Status = "missing"
	StatusDraft     Status = "draft"
	StatusPublished Status = "published"
)

// StatusOf returns the state of a stored translation.
func StatusOf(publishedAt *time.Time) Status {
	if publishedAt != nil {
		return StatusPublished
	}
	return StatusDraft
}

// SourceHash returns the SHA-256 of the Czech texts to translate, in the
// order given. Texts whose order does not matter for the translation must be
// sorted by the caller. The JSON encoding keeps ("ab", "c") and ("a", "bc")
// apart.
func SourceHash(texts ...string) string {
	// Encoding a []string cannot fail.
	b, _ := json.Marshal(texts)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// IsOutdated reports whether the Czech original has changed since the
// translation was last saved.
func IsOutdated(storedHash, currentHash string) bool {
	return storedHash != currentHash
}

// WorkingDraftMarker marks a working translation nobody has approved yet. It
// blocks publishing and saving a published translation, so approving a text
// means removing the marker on purpose.
const WorkingDraftMarker = "[WORKING DRAFT]"

// WorkingTextMarker marks a Czech working text nobody has approved yet. A
// record with a draft refuses it on publishing; a page that is always public
// has no draft, so it refuses the marker on every save.
const WorkingTextMarker = "[PRACOVNÍ TEXT]"

// HasWorkingTextMarker is HasWorkingDraftMarker for WorkingTextMarker.
func HasWorkingTextMarker(text string) bool {
	return strings.Contains(squash(text), squash(WorkingTextMarker))
}

// HasWorkingDraftMarker reports whether plain text contains the marker,
// ignoring letter case and whitespace. HTML must be converted with
// richtext.PlainText first, so formatting inside the marker cannot hide it.
func HasWorkingDraftMarker(text string) bool {
	return strings.Contains(squash(text), squash(WorkingDraftMarker))
}

func squash(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return unicode.ToUpper(r)
	}, s)
}
