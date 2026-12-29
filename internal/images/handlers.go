package images

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/render"

	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/storage"
)

// immutableCacheControl is safe because every upload gets a new base key, so
// the bytes behind a variant URL never change.
const immutableCacheControl = "public, max-age=31536000, immutable"

// ObjectReader reads stored objects; *storage.S3Store implements it.
type ObjectReader interface {
	Get(ctx context.Context, key string) (*storage.Object, error)
}

type Handlers struct {
	store ObjectReader
}

// NewHandlers returns the public image handlers. store is nil when object
// storage is not configured; images are then unavailable (503).
func NewHandlers(store ObjectReader) *Handlers {
	return &Handlers{store: store}
}

// Get streams a public image variant from object storage.
//
//	@Summary		Get image variant
//	@Description	Streams a generated image variant. The path is the variant key that cover_image_url, photo_url or funder_logo_url points to (PUBLIC_IMAGES_BASE_URL is this route's base, e.g. https://api.persefona.cz/images). Only generated article cover variants (articles/<id>/<uuid>/card|detail.jpg) and page photo variants of "Kdo jsme" and "Vzdělávání" (pages/about|education/<uuid>/md|lg.jpg), served as image/jpeg, and funder logos (funders/<id>/<uuid>/logo.png), served as image/png, are served; any other key is not found. Responses are immutable and cacheable for a year; a matching If-None-Match returns 304.
//	@Tags			images
//	@Produce		jpeg,png,json
//	@Param			key				path		string					true	"Variant key, e.g. articles/42/0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a/card.jpg"
//	@Param			If-None-Match	header		string					false	"ETag of a cached copy"
//	@Success		200				{string}	string					"JPEG or PNG image bytes"
//	@Success		304				"Not modified"
//	@Failure		404				{object}	domain.ErrorResponse	"Image not found"
//	@Failure		503				{object}	domain.ErrorResponse	"Image storage unavailable"
//	@Router			/images/{key} [get]
func (h *Handlers) Get(w http.ResponseWriter, r *http.Request) {
	key := chi.URLParam(r, "*")
	if !IsPublicVariantKey(key) {
		renderNotFound(w, r)
		return
	}
	if h.store == nil {
		renderUnavailable(w, r)
		return
	}

	obj, err := h.store.Get(r.Context(), key)
	if errors.Is(err, storage.ErrNotFound) {
		renderNotFound(w, r)
		return
	}
	if err != nil {
		// storage errors are generic and never contain keys or credentials.
		slog.With("service", "images").With("error", err).Error("failed to read image")
		renderUnavailable(w, r)
		return
	}
	defer obj.Body.Close()

	header := w.Header()
	// Only generated variants pass the key allowlist, so the stored content
	// type is not trusted: the type follows from the key.
	header.Set("Content-Type", ContentTypeOf(key))
	header.Set("Cache-Control", immutableCacheControl)
	header.Set("X-Content-Type-Options", "nosniff")
	etag := ""
	if obj.ETag != "" {
		etag = `"` + strings.Trim(obj.ETag, `"`) + `"`
		header.Set("ETag", etag)
	}

	if etag != "" && etagMatches(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	if obj.Size >= 0 {
		header.Set("Content-Length", strconv.FormatInt(obj.Size, 10))
	}
	w.WriteHeader(http.StatusOK)
	if _, err := io.Copy(w, obj.Body); err != nil {
		slog.With("service", "images").Warn("failed to stream image")
	}
}

// etagMatches implements the weak comparison of If-None-Match.
func etagMatches(ifNoneMatch, etag string) bool {
	for candidate := range strings.SplitSeq(ifNoneMatch, ",") {
		candidate = strings.TrimSpace(candidate)
		if candidate == "*" || strings.TrimPrefix(candidate, "W/") == etag {
			return true
		}
	}
	return false
}

func renderNotFound(w http.ResponseWriter, r *http.Request) {
	render.Status(r, http.StatusNotFound)
	render.JSON(w, r, domain.ErrorResponse{Message: "Image not found."})
}

func renderUnavailable(w http.ResponseWriter, r *http.Request) {
	render.Status(r, http.StatusServiceUnavailable)
	render.JSON(w, r, domain.ErrorResponse{Message: "Image is temporarily unavailable."})
}
