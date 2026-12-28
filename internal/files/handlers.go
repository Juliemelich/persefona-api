package files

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

// Response headers of served files. Every upload gets a new key, so the bytes
// behind a URL never change and may be cached as immutable.
const (
	immutableCacheControl = "public, max-age=31536000, immutable"
	// PrivateCacheControl is the Cache-Control of staff file previews.
	PrivateCacheControl = "no-store"
	// fileContentSecurityPolicy forbids the PDF to load anything or be
	// framed. sandbox is not used: built-in PDF viewers do not run under it
	// in every browser.
	fileContentSecurityPolicy = "default-src 'none'; frame-ancestors 'none'"
)

// ErrFileNotFound means no published, non-deleted record has the key as its
// current file.
var ErrFileNotFound = errors.New("file not found")

// ObjectReader reads stored objects; *storage.S3Store implements it.
type ObjectReader interface {
	Get(ctx context.Context, key string) (*storage.Object, error)
}

// FileInfo is what the record owning a file says about it.
type FileInfo struct {
	// DownloadName is the neutral file name offered to the browser, for
	// example vyrocni-zprava-2024.pdf. It must be plain ASCII without quotes.
	DownloadName string
	// SHA256 is the hex SHA-256 of the file, used as its ETag; it may be
	// empty.
	SHA256 string
}

// Lookup finds the published record that currently owns a file key. It
// returns ErrFileNotFound for keys of replaced files and of draft or deleted
// records.
type Lookup interface {
	LookupFile(ctx context.Context, key string) (*FileInfo, error)
}

// LookupByPrefix asks the owner of the first path segment of a key, such as
// "annual-reports" or "documents".
type LookupByPrefix map[string]Lookup

func (l LookupByPrefix) LookupFile(ctx context.Context, key string) (*FileInfo, error) {
	prefix, _, _ := strings.Cut(key, "/")
	lookup, ok := l[prefix]
	if !ok {
		return nil, ErrFileNotFound
	}
	return lookup.LookupFile(ctx, key)
}

type Handlers struct {
	store  ObjectReader
	lookup Lookup
}

// NewHandlers returns the public file handlers. store is nil when object
// storage is not configured; files are then unavailable (503).
func NewHandlers(store ObjectReader, lookup Lookup) *Handlers {
	return &Handlers{store: store, lookup: lookup}
}

// Get streams a stored PDF from object storage.
//
//	@Summary		Get file
//	@Description	Streams a stored PDF inline (opened in the browser, not saved as a download). The path is the key that file_url points to (PUBLIC_FILES_BASE_URL is this route's base, e.g. https://api.persefona.cz/files). Only current files of published, non-deleted annual reports (annual-reports/<id>/<uuid>.pdf) and documents (documents/<id>/<uuid>.pdf) are served; any other key, a replaced file and a draft or deleted record are not found (staff open drafts through GET /v1/admin/annual-reports/{id}/file and GET /v1/admin/documents/{id}/file). Responses carry Content-Disposition inline with a neutral file name (vyrocni-zprava-<year>.pdf, or the slug of the document title), X-Content-Type-Options nosniff, Content-Security-Policy default-src 'none'; frame-ancestors 'none', Cross-Origin-Resource-Policy same-site and are immutable and cacheable for a year; the ETag is the SHA-256 of the file and a matching If-None-Match returns 304.
//	@Tags			files
//	@Produce		application/pdf,json
//	@Param			key				path		string					true	"File key, e.g. annual-reports/7/0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a.pdf"
//	@Param			If-None-Match	header		string					false	"ETag of a cached copy"
//	@Success		200				{string}	string					"PDF bytes"
//	@Success		304				"Not modified"
//	@Failure		404				{object}	domain.ErrorResponse	"File not found"
//	@Failure		500				{object}	domain.ErrorResponse	"Internal server error"
//	@Failure		503				{object}	domain.ErrorResponse	"File storage unavailable"
//	@Router			/files/{key} [get]
func (h *Handlers) Get(w http.ResponseWriter, r *http.Request) {
	key := chi.URLParam(r, "*")
	if !IsPublicFileKey(key) || h.lookup == nil {
		renderMessage(w, r, http.StatusNotFound, "File not found.")
		return
	}
	if h.store == nil {
		renderMessage(w, r, http.StatusServiceUnavailable, "File is temporarily unavailable.")
		return
	}

	info, err := h.lookup.LookupFile(r.Context(), key)
	if errors.Is(err, ErrFileNotFound) {
		renderMessage(w, r, http.StatusNotFound, "File not found.")
		return
	}
	if err != nil {
		slog.With("service", "files").With("error", err).Error("failed to look up file")
		renderMessage(w, r, http.StatusInternalServerError, "Internal server error.")
		return
	}

	ServeFile(w, r, h.store, key, info, immutableCacheControl)
}

// ServeFile streams the stored PDF under key with the fixed file headers
// and the given Cache-Control: immutableCacheControl for public files,
// "no-store" for staff previews. store must not be nil; key must already be
// authorized by the caller.
func ServeFile(w http.ResponseWriter, r *http.Request, store ObjectReader, key string, info *FileInfo, cacheControl string) {
	header := w.Header()
	etag := ""
	if info.SHA256 != "" {
		etag = `"` + info.SHA256 + `"`
	}
	if etag != "" && etagMatches(r.Header.Get("If-None-Match"), etag) {
		setFileHeaders(header, info, etag, cacheControl)
		w.WriteHeader(http.StatusNotModified)
		return
	}

	obj, err := store.Get(r.Context(), key)
	if errors.Is(err, storage.ErrNotFound) {
		renderMessage(w, r, http.StatusNotFound, "File not found.")
		return
	}
	if err != nil {
		// storage errors are generic and never contain keys or credentials.
		slog.With("service", "files").With("error", err).Error("failed to read file")
		renderMessage(w, r, http.StatusServiceUnavailable, "File is temporarily unavailable.")
		return
	}
	defer obj.Body.Close()

	setFileHeaders(header, info, etag, cacheControl)
	if obj.Size >= 0 {
		header.Set("Content-Length", strconv.FormatInt(obj.Size, 10))
	}
	w.WriteHeader(http.StatusOK)
	if _, err := io.Copy(w, obj.Body); err != nil {
		slog.With("service", "files").Warn("failed to stream file")
	}
}

// setFileHeaders sets the fixed headers of a served PDF. The stored content
// type is not trusted: only PDF keys pass the allowlist.
func setFileHeaders(header http.Header, info *FileInfo, etag, cacheControl string) {
	header.Set("Content-Type", "application/pdf")
	header.Set("Content-Disposition", `inline; filename="`+info.DownloadName+`"`)
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Content-Security-Policy", fileContentSecurityPolicy)
	header.Set("Cross-Origin-Resource-Policy", "same-site")
	header.Set("Cache-Control", cacheControl)
	if etag != "" {
		header.Set("ETag", etag)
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

func renderMessage(w http.ResponseWriter, r *http.Request, status int, message string) {
	render.Status(r, status)
	render.JSON(w, r, domain.ErrorResponse{Message: message})
}
