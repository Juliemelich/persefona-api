package support

import (
	"context"
	"database/sql"
	"log/slog"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/images"
)

// CheckLogoUpload fails fast, before the upload body is read, when the
// funder does not exist or logos cannot be stored.
func (s *Service) CheckLogoUpload(ctx context.Context, id int) error {
	if s.logos == nil {
		return ErrStorageUnavailable
	}
	_, err := s.GetFunder(ctx, id)
	return err
}

// SetLogo converts src with the logo profile (PNG with transparency, no
// crop, never enlarged), uploads it under a fresh base key and then, in one
// transaction, points the funder at it and logs funder_logo_uploaded with
// {replaced}.
//
// Consistency as for article covers: the new object is written before the
// transaction and deleted again if it fails; the previous object is deleted
// only after a confirmed commit, and nothing is deleted when the commit
// outcome is unknown.
func (s *Service) SetLogo(ctx context.Context, actorID, id int, src []byte) (*Funder, error) {
	if s.logos == nil {
		return nil, ErrStorageUnavailable
	}
	if _, err := s.GetFunder(ctx, id); err != nil {
		return nil, err
	}

	logo, err := images.ProcessLogoContext(ctx, src)
	if err != nil {
		return nil, err
	}
	baseKey := images.NewFunderLogoBaseKey(id)
	key, err := images.VariantKey(baseKey, images.VariantLogo)
	if err != nil {
		return nil, err
	}
	if err := s.logos.Put(ctx, key, logo, "image/png"); err != nil {
		slog.With("service", "support").With("error", err).Error("failed to upload funder logo")
		return nil, ErrStorageUnavailable
	}

	var previous *string
	txDone := false
	f, err := inTx(ctx, s, func(ctx context.Context, tx *sql.Tx) (*Funder, error) {
		locked, err := s.lockFunder(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		previous = locked.LogoKey
		if err := s.repo.SetFunderLogo(ctx, tx, id, &baseKey); err != nil {
			return nil, err
		}
		if err := s.logFunder(ctx, tx, actorID, id, audit.FunderLogoUploaded, audit.Image, audit.Metadata{
			"replaced": previous != nil,
		}); err != nil {
			return nil, err
		}
		f, err := s.repo.GetFunder(ctx, tx, id)
		txDone = err == nil
		return f, err
	})
	if err != nil {
		if txDone {
			// Only COMMIT failed: the update may or may not be durable.
			slog.With("service", "support").Error("logo commit outcome unknown; keeping the uploaded object")
		} else {
			s.deleteObjects(ctx, []string{key}, "failed to remove the logo of a failed upload")
		}
		return nil, err
	}
	s.deleteLogo(ctx, previous)
	return f, nil
}

// RemoveLogo clears the logo and logs funder_logo_removed in one
// transaction, then deletes the object. logo_alt stays stored. Removing a
// missing logo is a no-op.
func (s *Service) RemoveLogo(ctx context.Context, actorID, id int) (*Funder, error) {
	if s.logos == nil {
		return nil, ErrStorageUnavailable
	}
	var previous *string
	f, err := inTx(ctx, s, func(ctx context.Context, tx *sql.Tx) (*Funder, error) {
		locked, err := s.lockFunder(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		if locked.LogoKey == nil {
			return locked, nil
		}
		if err := s.repo.SetFunderLogo(ctx, tx, id, nil); err != nil {
			return nil, err
		}
		if err := s.logFunder(ctx, tx, actorID, id, audit.FunderLogoRemoved, audit.Image, nil); err != nil {
			return nil, err
		}
		f, err := s.repo.GetFunder(ctx, tx, id)
		if err == nil {
			previous = locked.LogoKey
		}
		return f, err
	})
	if err != nil {
		return nil, err
	}
	s.deleteLogo(ctx, previous)
	return f, nil
}

// deleteLogo best-effort deletes the logo stored under baseKey after its
// replacement or removal has been committed.
func (s *Service) deleteLogo(ctx context.Context, baseKey *string) {
	if baseKey == nil {
		return
	}
	key, err := images.VariantKey(*baseKey, images.VariantLogo)
	if err != nil {
		slog.With("service", "support").With("error", err).Error("previous logo key is invalid; object not deleted")
		return
	}
	s.deleteObjects(ctx, []string{key}, "failed to delete a previous funder logo")
}
