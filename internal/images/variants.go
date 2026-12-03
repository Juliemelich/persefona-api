// Package images derives object keys and public URLs of stored image
// variants. It is the single place that knows the variant naming scheme.
//
// An image is stored under an internal base key (for example
// articles/42/<uuid>). The base key itself is never an object and is never
// returned to clients. Each variant is a JPEG stored at
//
//	<base key>/<variant>.jpg
//
// so the card and detail variants of articles/42/<uuid> are
// articles/42/<uuid>/card.jpg and articles/42/<uuid>/detail.jpg. Public URLs
// are PUBLIC_IMAGES_BASE_URL + "/" + variant key.
package images

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"github.com/Juliemelich/persefona-api/internal/config"
)

// Variant is a stored rendition of an image.
type Variant string

const (
	// VariantCard is the small rendition used in article lists.
	VariantCard Variant = "card"
	// VariantDetail is the large rendition used on article detail views.
	VariantDetail Variant = "detail"
)

const variantExtension = ".jpg"

var (
	ErrBaseURLNotConfigured = errors.New("public images base URL is not configured")
	ErrInvalidKey           = errors.New("invalid image key")
	ErrUnknownVariant       = errors.New("unknown image variant")
)

// keySegment is one "/"-separated segment of a base key.
var keySegment = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// publicVariantKey matches exactly the variant keys generated for article
// covers (articles/<id>/<lowercase UUID>/<variant>.jpg). It is the allowlist
// of the public image route, so no other bucket object is ever served.
var publicVariantKey = regexp.MustCompile(
	`\Aarticles/[1-9][0-9]{0,9}/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}/(card|detail)\.jpg\z`,
)

// NewCoverBaseKey returns a fresh base key for a cover upload of an article.
// Every upload gets a new random UUID, so a replaced cover has new URLs and
// cached copies of the old image are never served for the new one.
func NewCoverBaseKey(articleID int) string {
	return fmt.Sprintf("articles/%d/%s", articleID, uuid.NewString())
}

// IsPublicVariantKey reports whether key is a cover variant key that the
// public image route may serve.
func IsPublicVariantKey(key string) bool {
	return publicVariantKey.MatchString(key)
}

// VariantKey returns the object key of variant v of the image stored under
// baseKey.
func VariantKey(baseKey string, v Variant) (string, error) {
	switch v {
	case VariantCard, VariantDetail:
	default:
		return "", fmt.Errorf("%w: %q", ErrUnknownVariant, v)
	}
	if err := validateKey(baseKey); err != nil {
		return "", err
	}
	return baseKey + "/" + string(v) + variantExtension, nil
}

// validateKey accepts relative keys of non-empty segments of URL-safe
// characters, excluding "." and "..", so a key can never escape the base URL
// or need escaping. Error messages never include the key.
func validateKey(key string) error {
	if key == "" {
		return ErrInvalidKey
	}
	for segment := range strings.SplitSeq(key, "/") {
		if segment == "." || segment == ".." || !keySegment.MatchString(segment) {
			return ErrInvalidKey
		}
	}
	return nil
}

// URLBuilder builds absolute public URLs of image variants.
type URLBuilder struct {
	baseURL string
	err     error
}

// NewURLBuilder returns a builder for baseURL (PUBLIC_IMAGES_BASE_URL). An
// empty or invalid baseURL is accepted here so the API can start without
// images, but every URL request then fails instead of returning a relative
// URL or pretending the image is absent.
func NewURLBuilder(baseURL string) *URLBuilder {
	if strings.TrimSpace(baseURL) == "" {
		return &URLBuilder{err: ErrBaseURLNotConfigured}
	}
	base, err := config.ParsePublicImagesBaseURL(baseURL)
	if err != nil {
		return &URLBuilder{err: err}
	}
	return &URLBuilder{baseURL: base}
}

// VariantURL returns the absolute URL of variant v of the image stored under
// baseKey.
func (b *URLBuilder) VariantURL(baseKey string, v Variant) (string, error) {
	if b == nil {
		return "", ErrBaseURLNotConfigured
	}
	if b.err != nil {
		return "", b.err
	}
	key, err := VariantKey(baseKey, v)
	if err != nil {
		return "", err
	}
	return b.baseURL + "/" + key, nil
}
