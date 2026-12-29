package educationpage

import (
	"context"
	"database/sql"
	"log/slog"
	"strings"
	"time"

	"github.com/Juliemelich/persefona-api/internal/audit"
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

// SetPhoto converts src with the page_photo profile, which re-encodes it and
// so drops all source metadata (GPS included), uploads the variants under a
// fresh base key and then points the page at them in one transaction with
// education_page_photo_uploaded. The alt text always comes with the photo: a
// stored one would describe the previous photo.
//
// Consistency as for the about page: new objects are written before the
// transaction and deleted again if it fails; previous objects are deleted
// only after a confirmed commit, and nothing is deleted when the commit
// outcome is unknown.
func (s *Service) SetPhoto(ctx context.Context, actorID int, src []byte, alt string) (*EducationPage, error) {
	if s.photos == nil {
		return nil, ErrStorageUnavailable
	}
	alt = strings.TrimSpace(alt)

	// Cheap checks first, so invalid requests skip the image processing.
	var errs fieldErrors
	checkPhotoAlt(alt, &errs)
	if err := errs.err(); err != nil {
		return nil, err
	}
	current, err := s.repo.Get(ctx, s.db)
	if err != nil {
		return nil, err
	}
	if err := checkPublicAlt(current, alt); err != nil {
		return nil, err
	}

	variants, err := images.ProcessPagePhotoContext(ctx, src)
	if err != nil {
		return nil, err
	}
	baseKey := images.NewPagePhotoBaseKey(images.PageEducation)
	uploaded := make([]string, 0, len(images.PagePhotoVariants))
	for _, v := range images.PagePhotoVariants {
		key, err := images.VariantKey(baseKey, v)
		if err != nil {
			s.deleteObjects(ctx, uploaded, "failed to remove partially uploaded photo")
			return nil, err
		}
		if err := s.photos.Put(ctx, key, variants[v], "image/jpeg"); err != nil {
			slog.With("service", "educationpage").With("error", err).Error("failed to upload photo variant")
			s.deleteObjects(ctx, uploaded, "failed to remove partially uploaded photo")
			return nil, ErrStorageUnavailable
		}
		uploaded = append(uploaded, key)
	}

	var previous *string
	written := false
	p, err := s.inPageTx(ctx, func(ctx context.Context, tx *sql.Tx, locked *EducationPage) error {
		if err := checkPublicAlt(locked, alt); err != nil {
			return err
		}
		previous = locked.PhotoKey
		if err := s.repo.SetPhoto(ctx, tx, &baseKey, alt); err != nil {
			return err
		}
		err := s.logEvent(ctx, tx, actorID, audit.EducationPagePhotoUploaded, audit.Image, audit.Metadata{
			"replaced":    previous != nil,
			"alt_changed": alt != locked.PhotoAlt,
		})
		written = err == nil
		return err
	})
	if err != nil {
		if written {
			// Failed after the last write, most likely in COMMIT: the update may
			// or may not be durable.
			slog.With("service", "educationpage").Error("photo commit outcome unknown; keeping uploaded objects")
		} else {
			s.deleteObjects(ctx, uploaded, "failed to remove photo objects of a failed update")
		}
		return nil, err
	}
	s.deletePhoto(ctx, previous)
	return p, nil
}

// RemovePhoto clears the photo with its alt text and logs
// education_page_photo_removed in one transaction, then deletes the objects.
// It is never refused, also when a published page is left without content: a
// photo of people must be removable at any time. Removing a missing photo is
// a no-op.
func (s *Service) RemovePhoto(ctx context.Context, actorID int) (*EducationPage, error) {
	if s.photos == nil {
		return nil, ErrStorageUnavailable
	}
	var previous *string
	p, err := s.inPageTx(ctx, func(ctx context.Context, tx *sql.Tx, locked *EducationPage) error {
		if locked.PhotoKey == nil {
			return nil
		}
		previous = locked.PhotoKey
		if err := s.repo.SetPhoto(ctx, tx, nil, ""); err != nil {
			return err
		}
		return s.logEvent(ctx, tx, actorID, audit.EducationPagePhotoRemoved, audit.Image, nil)
	})
	if err != nil {
		return nil, err
	}
	s.deletePhoto(ctx, previous)
	return p, nil
}

// checkPublicAlt refuses the working text marker while the page is
// published: the photo is public at once.
func checkPublicAlt(p *EducationPage, alt string) error {
	var errs fieldErrors
	if p.PublishedAt != nil && translation.HasWorkingTextMarker(alt) {
		errs.add("photo_alt", translation.MsgWorkingText)
	}
	return errs.err()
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
			slog.With("service", "educationpage").With("error", err).Error("previous photo key is invalid; objects not deleted")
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
			slog.With("service", "educationpage").With("error", err).Warn(logMessage)
		}
	}
}
