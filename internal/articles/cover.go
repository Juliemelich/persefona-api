package articles

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"time"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/images"
)

// cleanupTimeout bounds best-effort object deletion, which runs detached from
// the request context so a disconnecting client cannot skip it.
const cleanupTimeout = 30 * time.Second

var ErrStorageUnavailable = errors.New("image storage is unavailable")

// coverVariants are the stored renditions of every cover, in upload order.
var coverVariants = []images.Variant{images.VariantCard, images.VariantDetail}

// CoverStore is the object storage of cover variants; *storage.S3Store
// implements it. Its errors must not contain secrets.
type CoverStore interface {
	Put(ctx context.Context, key string, data []byte, contentType string) error
	Delete(ctx context.Context, key string) error
}

// WithCoverStore enables cover uploads. Without a store, cover mutations fail
// with ErrStorageUnavailable and everything else works unchanged.
func (s *Service) WithCoverStore(store CoverStore) *Service {
	s.covers = store
	return s
}

// SetCover validates and converts src, uploads the variants under a fresh
// base key and then, in one transaction, points the article at the new key
// and logs article_cover_uploaded.
//
// Consistency: new objects are written before the transaction; if it fails
// they are deleted again. Previous objects are deleted only after a
// confirmed commit. When the commit outcome is unknown nothing is deleted,
// trading a possible orphan for never breaking a committed cover. Deleted
// articles are never locked, so their objects are never touched.
func (s *Service) SetCover(ctx context.Context, actorID, id int, src []byte) (*Article, error) {
	if s.covers == nil {
		return nil, ErrStorageUnavailable
	}

	// Cheap checks first, so invalid requests skip the image processing.
	current, err := s.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := validateCoverAllowed(current); err != nil {
		return nil, err
	}

	variants, err := images.ProcessCoverContext(ctx, src)
	if err != nil {
		return nil, err
	}

	baseKey := images.NewCoverBaseKey(id)
	uploaded := make([]string, 0, len(coverVariants))
	for _, v := range coverVariants {
		key, err := images.VariantKey(baseKey, v)
		if err != nil {
			s.deleteObjects(ctx, uploaded, "failed to remove partially uploaded cover")
			return nil, err
		}
		if err := s.covers.Put(ctx, key, variants[v], "image/jpeg"); err != nil {
			slog.With("service", "articles").With("article_id", id).With("error", err).Error("failed to upload cover variant")
			s.deleteObjects(ctx, uploaded, "failed to remove partially uploaded cover")
			return nil, ErrStorageUnavailable
		}
		uploaded = append(uploaded, key)
	}

	var previous *string
	txDone := false
	a, err := database.InTxResult(ctx, s.db, func(ctx context.Context, tx *sql.Tx) (*Article, error) {
		locked, err := s.lockArticle(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		if err := validateCoverAllowed(locked); err != nil {
			return nil, err
		}
		previous = locked.CoverImageKey

		if err := s.repo.SetCoverImageKey(ctx, tx, id, &baseKey); err != nil {
			return nil, err
		}
		if err := s.logEvent(ctx, tx, actorID, id, audit.ArticleCoverUploaded, audit.Metadata{
			"replaced": previous != nil,
		}); err != nil {
			return nil, err
		}

		a, err := s.repo.GetByID(ctx, tx, editableLanguage, id)
		txDone = err == nil
		return a, err
	})
	if err != nil {
		if txDone {
			// Only COMMIT failed: the update may or may not be durable.
			slog.With("service", "articles").With("article_id", id).Error("cover commit outcome unknown; keeping uploaded objects")
		} else {
			s.deleteObjects(ctx, uploaded, "failed to remove cover objects of a failed update")
		}
		return nil, err
	}

	s.deleteCover(ctx, previous)
	return a, nil
}

// RemoveCover clears the cover key and logs article_cover_removed in one
// transaction, then deletes the objects. Removing a missing cover is a no-op.
func (s *Service) RemoveCover(ctx context.Context, actorID, id int) (*Article, error) {
	if s.covers == nil {
		return nil, ErrStorageUnavailable
	}

	var previous *string
	a, err := database.InTxResult(ctx, s.db, func(ctx context.Context, tx *sql.Tx) (*Article, error) {
		locked, err := s.lockArticle(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		if locked.CoverImageKey == nil {
			return locked, nil
		}

		if err := s.repo.SetCoverImageKey(ctx, tx, id, nil); err != nil {
			return nil, err
		}
		if err := s.logEvent(ctx, tx, actorID, id, audit.ArticleCoverRemoved, nil); err != nil {
			return nil, err
		}

		a, err := s.repo.GetByID(ctx, tx, editableLanguage, id)
		if err == nil {
			previous = locked.CoverImageKey
		}
		return a, err
	})
	if err != nil {
		return nil, err
	}

	s.deleteCover(ctx, previous)
	return a, nil
}

// validateCoverAllowed keeps the publication invariant: a published article
// with a cover image has a non-blank Czech alt text.
func validateCoverAllowed(a *Article) error {
	if a.PublishedAt != nil && trimToNil(a.Translation.CoverImageAlt) == nil {
		return &ValidationError{Errors: []domain.ValidationError{{
			Field:   "cover_image_alt",
			Message: "Cover image alt text is required before adding a cover image to a published article.",
		}}}
	}
	return nil
}

// deleteCover best-effort deletes every variant of the cover stored under
// baseKey after its replacement or removal has been committed.
func (s *Service) deleteCover(ctx context.Context, baseKey *string) {
	if baseKey == nil {
		return
	}
	keys := make([]string, 0, len(coverVariants))
	for _, v := range coverVariants {
		key, err := images.VariantKey(*baseKey, v)
		if err != nil {
			slog.With("service", "articles").With("error", err).Error("previous cover key is invalid; objects not deleted")
			return
		}
		keys = append(keys, key)
	}
	s.deleteObjects(ctx, keys, "failed to delete previous cover objects")
}

// deleteObjects deletes keys, logging failures without failing the caller.
func (s *Service) deleteObjects(ctx context.Context, keys []string, logMessage string) {
	if len(keys) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()
	for _, key := range keys {
		if err := s.covers.Delete(ctx, key); err != nil {
			slog.With("service", "articles").With("error", err).Warn(logMessage)
		}
	}
}
