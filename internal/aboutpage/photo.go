package aboutpage

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/images"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

// cleanupTimeout bounds best-effort object deletion, which runs detached from
// the request context so a disconnecting client cannot skip it.
const cleanupTimeout = 30 * time.Second

// PhotoStore is the object storage of the photo variants; *storage.S3Store
// implements it. Its errors must not contain secrets.
type PhotoStore interface {
	Put(ctx context.Context, key string, data []byte, contentType string) error
	Delete(ctx context.Context, key string) error
}

// WithPhotoStore enables photo uploads. Without a store, photo mutations fail
// with ErrStorageUnavailable and everything else works unchanged.
func (s *Service) WithPhotoStore(store PhotoStore) *Service {
	s.photos = store
	return s
}

// SetPhoto validates and converts src with the page_photo profile, uploads
// the variants under a fresh base key and then, in one transaction, points
// the page at the new key (storing alt when sent) and logs
// about_page_photo_uploaded with {replaced, alt_changed}. The photo needs a
// non-blank alt text: the one sent with it or the one stored before. The
// translated alt texts described the previous photo and are cleared in the
// same transaction.
//
// Consistency as for article covers: new objects are written before the
// transaction and deleted again if it fails; previous objects are deleted
// only after a confirmed commit, and nothing is deleted when the commit
// outcome is unknown.
func (s *Service) SetPhoto(ctx context.Context, actorID int, src []byte, alt *string) (*AboutPage, error) {
	if s.photos == nil {
		return nil, ErrStorageUnavailable
	}
	if alt != nil {
		trimmed := strings.TrimSpace(*alt)
		alt = &trimmed
	}

	// Cheap checks first, so invalid requests skip the image processing.
	current, err := s.repo.Get(ctx, s.db)
	if err != nil {
		return nil, err
	}
	if err := validatePhotoAlt(current, alt); err != nil {
		return nil, err
	}

	variants, err := images.ProcessPagePhotoContext(ctx, src)
	if err != nil {
		return nil, err
	}

	baseKey := images.NewPagePhotoBaseKey(images.PageAbout)
	uploaded := make([]string, 0, len(images.PagePhotoVariants))
	for _, v := range images.PagePhotoVariants {
		key, err := images.VariantKey(baseKey, v)
		if err != nil {
			s.deleteObjects(ctx, uploaded, "failed to remove partially uploaded photo")
			return nil, err
		}
		if err := s.photos.Put(ctx, key, variants[v], "image/jpeg"); err != nil {
			slog.With("service", "aboutpage").With("error", err).Error("failed to upload photo variant")
			s.deleteObjects(ctx, uploaded, "failed to remove partially uploaded photo")
			return nil, ErrStorageUnavailable
		}
		uploaded = append(uploaded, key)
	}

	var previous *string
	txDone := false
	p, err := database.InTxResult(ctx, s.db, func(ctx context.Context, tx *sql.Tx) (*AboutPage, error) {
		locked, err := s.repo.GetForUpdate(ctx, tx)
		if err != nil {
			return nil, err
		}
		if err := validatePhotoAlt(locked, alt); err != nil {
			return nil, err
		}
		previous = locked.PhotoKey

		if err := s.repo.SetPhoto(ctx, tx, &baseKey, alt); err != nil {
			return nil, err
		}
		if err := s.logEvent(ctx, tx, actorID, audit.AboutPagePhotoUploaded, audit.Image, audit.Metadata{
			"replaced":    previous != nil,
			"alt_changed": alt != nil && *alt != locked.PhotoAlt,
		}); err != nil {
			return nil, err
		}
		if err := s.clearTranslatedAlts(ctx, tx, actorID); err != nil {
			return nil, err
		}

		p, err := s.loadAdmin(ctx, tx)
		txDone = err == nil
		return p, err
	})
	if err != nil {
		if txDone {
			// Only COMMIT failed: the update may or may not be durable.
			slog.With("service", "aboutpage").Error("photo commit outcome unknown; keeping uploaded objects")
		} else {
			s.deleteObjects(ctx, uploaded, "failed to remove photo objects of a failed update")
		}
		return nil, err
	}

	s.deletePhoto(ctx, previous)
	return p, nil
}

// RemovePhoto clears the photo key and logs about_page_photo_removed in one
// transaction, then deletes the objects. The alt text stays stored. Removing
// a missing photo is a no-op.
func (s *Service) RemovePhoto(ctx context.Context, actorID int) (*AboutPage, error) {
	if s.photos == nil {
		return nil, ErrStorageUnavailable
	}

	var previous *string
	p, err := database.InTxResult(ctx, s.db, func(ctx context.Context, tx *sql.Tx) (*AboutPage, error) {
		locked, err := s.repo.GetForUpdate(ctx, tx)
		if err != nil {
			return nil, err
		}
		if locked.PhotoKey == nil {
			return s.withTranslations(ctx, tx, locked)
		}

		if err := s.repo.SetPhoto(ctx, tx, nil, nil); err != nil {
			return nil, err
		}
		if err := s.logEvent(ctx, tx, actorID, audit.AboutPagePhotoRemoved, audit.Image, nil); err != nil {
			return nil, err
		}

		p, err := s.loadAdmin(ctx, tx)
		if err == nil {
			previous = locked.PhotoKey
		}
		return p, err
	})
	if err != nil {
		return nil, err
	}

	s.deletePhoto(ctx, previous)
	return p, nil
}

// validatePhotoAlt requires a non-blank alt text of at most maxPhotoAltLength
// characters without the working text marker: the sent one, or the stored one when none was sent.
func validatePhotoAlt(current *AboutPage, alt *string) error {
	effective := current.PhotoAlt
	if alt != nil {
		if utf8.RuneCountInString(*alt) > maxPhotoAltLength {
			return &ValidationError{Errors: []domain.ValidationError{{
				Field: "photo_alt", Message: fmt.Sprintf("Must not exceed %d characters.", maxPhotoAltLength),
			}}}
		}
		effective = *alt
	}
	if strings.TrimSpace(effective) == "" {
		return &ValidationError{Errors: []domain.ValidationError{{Field: "photo_alt", Message: photoAltRequiredMessage}}}
	}
	if translation.HasWorkingTextMarker(effective) {
		return &ValidationError{Errors: []domain.ValidationError{{Field: "photo_alt", Message: translation.MsgWorkingText}}}
	}
	return nil
}

// deletePhoto best-effort deletes every variant stored under baseKey after
// its replacement or removal has been committed.
func (s *Service) deletePhoto(ctx context.Context, baseKey *string) {
	if baseKey == nil {
		return
	}
	keys := make([]string, 0, len(images.PagePhotoVariants))
	for _, v := range images.PagePhotoVariants {
		key, err := images.VariantKey(*baseKey, v)
		if err != nil {
			slog.With("service", "aboutpage").With("error", err).Error("previous photo key is invalid; objects not deleted")
			return
		}
		keys = append(keys, key)
	}
	s.deleteObjects(ctx, keys, "failed to delete previous photo objects")
}

// deleteObjects deletes keys, logging failures without failing the caller.
func (s *Service) deleteObjects(ctx context.Context, keys []string, logMessage string) {
	if len(keys) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()
	for _, key := range keys {
		if err := s.photos.Delete(ctx, key); err != nil {
			slog.With("service", "aboutpage").With("error", err).Warn(logMessage)
		}
	}
}
