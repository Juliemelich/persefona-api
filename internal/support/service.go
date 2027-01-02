package support

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"time"

	"github.com/lib/pq"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/domain"
)

const (
	pqUniqueViolation    = "23505"
	funderNameUniqueIdx  = "uq_funders_name"
	supportYearUniqueIdx = "uq_support_years_year"

	// cleanupTimeout bounds best-effort object deletion, which runs detached
	// from the request context so a disconnecting client cannot skip it.
	cleanupTimeout = 30 * time.Second
)

// LogoStore is the object storage of funder logos; *storage.S3Store
// implements it. Its errors must not contain secrets.
type LogoStore interface {
	Put(ctx context.Context, key string, data []byte, contentType string) error
	Delete(ctx context.Context, key string) error
}

// txRunner runs fn in a transaction: commit on nil, rollback on error.
type txRunner func(ctx context.Context, fn func(ctx context.Context, tx *sql.Tx) error) error

// Service manages funders, projects and support years. Every mutation writes
// its audit event in the same transaction.
type Service struct {
	q        database.Querier
	runTx    txRunner
	repo     *Repository
	auditSvc audit.Logger
	logos    LogoStore
	// now gives the year limit of support years.
	now func() time.Time
}

func NewService(db *sql.DB, auditSvc audit.Logger) *Service {
	return &Service{
		q: db,
		runTx: func(ctx context.Context, fn func(ctx context.Context, tx *sql.Tx) error) error {
			return database.InTx(ctx, db, fn)
		},
		repo:     NewRepository(),
		auditSvc: auditSvc,
		now:      time.Now,
	}
}

// WithLogoStore enables logo uploads and the cleanup of stored logos.
// Without a store, logo mutations fail with ErrStorageUnavailable and
// everything else works.
func (s *Service) WithLogoStore(store LogoStore) *Service {
	s.logos = store
	return s
}

// inTx is database.InTxResult over the service's transaction runner.
func inTx[T any](ctx context.Context, s *Service, fn func(ctx context.Context, tx *sql.Tx) (T, error)) (T, error) {
	var out T
	err := s.runTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var err error
		out, err = fn(ctx, tx)
		return err
	})
	return out, err
}

// ---------------------------------------------------------------- funders

func (s *Service) ListFunders(ctx context.Context) ([]*Funder, error) {
	return s.repo.ListFunders(ctx, s.q)
}

func (s *Service) GetFunder(ctx context.Context, id int) (*Funder, error) {
	f, err := s.repo.GetFunder(ctx, s.q, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrFunderNotFound
	}
	return f, err
}

// CreateFunder stores a funder with a free name and logs funder_created.
func (s *Service) CreateFunder(ctx context.Context, actorID int, in FunderInput) (*Funder, error) {
	f, err := inTx(ctx, s, func(ctx context.Context, tx *sql.Tx) (*Funder, error) {
		if err := s.requireFreeName(ctx, tx, *in.Name, 0); err != nil {
			return nil, err
		}
		id, err := s.repo.CreateFunder(ctx, tx, *in.Name, in.LogoAlt)
		if err != nil {
			return nil, err
		}
		if err := s.logFunder(ctx, tx, actorID, id, audit.FunderCreated, audit.Funder, nil); err != nil {
			return nil, err
		}
		return s.repo.GetFunder(ctx, tx, id)
	})
	return f, mapUniqueConflict(err)
}

// UpdateFunder changes the sent fields under a row lock and logs
// funder_updated with the names of the changed fields; a change of nothing
// logs nothing. A funder shown in a published year must not contain a working
// text marker.
func (s *Service) UpdateFunder(ctx context.Context, actorID, id int, in FunderInput) (*Funder, error) {
	f, err := inTx(ctx, s, func(ctx context.Context, tx *sql.Tx) (*Funder, error) {
		current, err := s.lockFunder(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		name, alt := current.Name, current.LogoAlt
		changed := []string{}
		if in.Name != nil && *in.Name != current.Name {
			if err := s.requireFreeName(ctx, tx, *in.Name, id); err != nil {
				return nil, err
			}
			name = *in.Name
			changed = append(changed, "name")
		}
		if in.LogoAltSet && !equalStrings(in.LogoAlt, current.LogoAlt) {
			alt = in.LogoAlt
			changed = append(changed, "logo_alt")
		}
		if len(changed) == 0 {
			return current, nil
		}
		public, err := s.repo.FunderIsPublic(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		if public {
			l := &errorList{}
			l.checkWorkingText("name", name)
			l.checkWorkingText("logo_alt", deref(alt))
			if err := l.err(); err != nil {
				return nil, err
			}
		}
		if err := s.repo.UpdateFunder(ctx, tx, id, name, alt); err != nil {
			return nil, err
		}
		if err := s.logFunder(ctx, tx, actorID, id, audit.FunderUpdated, audit.Funder, audit.Metadata{"changed_fields": changed}); err != nil {
			return nil, err
		}
		return s.repo.GetFunder(ctx, tx, id)
	})
	return f, mapUniqueConflict(err)
}

// DeleteFunder soft-deletes a funder without non-deleted projects
// (otherwise ErrFunderInUse) and, after the commit, deletes its logo.
func (s *Service) DeleteFunder(ctx context.Context, actorID, id int) error {
	var logoKey *string
	err := s.runTx(ctx, func(ctx context.Context, tx *sql.Tx) error {
		f, err := s.lockFunder(ctx, tx, id)
		if err != nil {
			return err
		}
		// Projects take a share lock on their funder, so the count cannot
		// change until this transaction ends.
		count, err := s.repo.CountFunderProjects(ctx, tx, id)
		if err != nil {
			return err
		}
		if count > 0 {
			return ErrFunderInUse
		}
		if err := s.repo.SoftDeleteFunder(ctx, tx, id); err != nil {
			return err
		}
		if err := s.logFunder(ctx, tx, actorID, id, audit.FunderDeleted, audit.Funder, audit.Metadata{
			"had_logo": f.LogoKey != nil,
		}); err != nil {
			return err
		}
		logoKey = f.LogoKey
		return nil
	})
	if err != nil {
		return err
	}
	s.deleteLogo(ctx, logoKey)
	return nil
}

func (s *Service) lockFunder(ctx context.Context, tx *sql.Tx, id int) (*Funder, error) {
	f, err := s.repo.LockFunder(ctx, tx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrFunderNotFound
	}
	return f, err
}

func (s *Service) requireFreeName(ctx context.Context, tx *sql.Tx, name string, excludeID int) error {
	taken, err := s.repo.FunderNameTaken(ctx, tx, name, excludeID)
	if err != nil {
		return err
	}
	if taken {
		return fieldError("name", msgNameDuplicate)
	}
	return nil
}

func (s *Service) logFunder(ctx context.Context, q database.Querier, actorID, funderID int, action audit.Action, entity audit.Entity, metadata audit.Metadata) error {
	log := audit.AuditLog{
		ActorType:   domain.ActorTypeStaff,
		ActorID:     &actorID,
		SubjectType: audit.SubjectFunder,
		SubjectID:   &funderID,
		Action:      action,
		Entity:      entity,
		Metadata:    metadata,
	}
	if entity == audit.Funder {
		log.EntityID = &funderID
	}
	_, err := s.auditSvc.LogEvent(ctx, q, log)
	return err
}

// mapUniqueConflict turns a concurrent duplicate funder name or year,
// rejected by the unique indexes, into the same validation error as the
// checks before the write.
func mapUniqueConflict(err error) error {
	var pqErr *pq.Error
	if !errors.As(err, &pqErr) || pqErr.Code != pqUniqueViolation {
		return err
	}
	switch pqErr.Constraint {
	case funderNameUniqueIdx:
		return fieldError("name", msgNameDuplicate)
	case supportYearUniqueIdx:
		return fieldError("year", msgYearDuplicate)
	}
	return err
}

func equalStrings(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// deleteObjects best-effort deletes keys, logging failures without failing
// the caller.
func (s *Service) deleteObjects(ctx context.Context, keys []string, logMessage string) {
	if len(keys) == 0 || s.logos == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()
	for _, key := range keys {
		if err := s.logos.Delete(ctx, key); err != nil {
			slog.With("service", "support").With("error", err).Warn(logMessage)
		}
	}
}
