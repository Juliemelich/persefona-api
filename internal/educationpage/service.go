package educationpage

import (
	"context"
	"database/sql"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/domain"
)

// Service serves the public page and the staff edits. Every mutation writes
// its audit event in the same transaction.
type Service struct {
	db       *sql.DB
	repo     *Repository
	auditSvc audit.Logger
	photos   PhotoStore
}

func NewService(db *sql.DB, auditSvc audit.Logger) *Service {
	return &Service{db: db, repo: NewRepository(), auditSvc: auditSvc}
}

// Get returns the page for staff. It always exists: the migration inserts
// its row.
func (s *Service) Get(ctx context.Context) (*EducationPage, error) {
	return s.repo.Get(ctx, s.db)
}

// GetPublic returns the published page, or an empty one while it is a draft.
func (s *Service) GetPublic(ctx context.Context) (*EducationPage, error) {
	p, err := s.repo.Get(ctx, s.db)
	if err != nil {
		return nil, err
	}
	if p.PublishedAt == nil {
		return &EducationPage{}, nil
	}
	return p, nil
}

// Update changes the sent fields and logs education_page_updated with the
// names of the changed ones. A patch that changes nothing writes and logs
// nothing.
func (s *Service) Update(ctx context.Context, actorID int, p Patch) (*EducationPage, error) {
	return s.inPageTx(ctx, func(ctx context.Context, tx *sql.Tx, current *EducationPage) error {
		next, err := apply(current, p)
		if err != nil {
			return err
		}
		changed := changedFields(current, next)
		if len(changed) == 0 {
			return nil
		}
		if err := s.repo.UpdateContent(ctx, tx, next); err != nil {
			return err
		}
		return s.logEvent(ctx, tx, actorID, audit.EducationPageUpdated, audit.EducationPage, audit.Metadata{"changed_fields": changed})
	})
}

// Publish makes a draft with some content and without the working text
// marker public.
func (s *Service) Publish(ctx context.Context, actorID int) (*EducationPage, error) {
	return s.inPageTx(ctx, func(ctx context.Context, tx *sql.Tx, current *EducationPage) error {
		if current.PublishedAt != nil {
			return ErrAlreadyPublished
		}
		if err := publishable(current, contentNeededMessage); err != nil {
			return err
		}
		if err := s.repo.SetPublished(ctx, tx, true); err != nil {
			return err
		}
		return s.logEvent(ctx, tx, actorID, audit.EducationPagePublished, audit.EducationPage, nil)
	})
}

// Unpublish turns the published page back into a draft.
func (s *Service) Unpublish(ctx context.Context, actorID int) (*EducationPage, error) {
	return s.inPageTx(ctx, func(ctx context.Context, tx *sql.Tx, current *EducationPage) error {
		if current.PublishedAt == nil {
			return ErrNotPublished
		}
		if err := s.repo.SetPublished(ctx, tx, false); err != nil {
			return err
		}
		return s.logEvent(ctx, tx, actorID, audit.EducationPageUnpublished, audit.EducationPage, nil)
	})
}

// inPageTx runs fn in a transaction that holds the lock of the page, and
// returns the page as fn left it.
func (s *Service) inPageTx(ctx context.Context, fn func(ctx context.Context, tx *sql.Tx, current *EducationPage) error) (*EducationPage, error) {
	return database.InTxResult(ctx, s.db, func(ctx context.Context, tx *sql.Tx) (*EducationPage, error) {
		current, err := s.repo.GetForUpdate(ctx, tx)
		if err != nil {
			return nil, err
		}
		if err := fn(ctx, tx, current); err != nil {
			return nil, err
		}
		return s.repo.Get(ctx, tx)
	})
}

// logEvent writes an event of the page (subject education_page, ID 1). The
// image entity has no ID.
func (s *Service) logEvent(ctx context.Context, q database.Querier, actorID int, action audit.Action, entity audit.Entity, metadata audit.Metadata) error {
	subjectID := ID
	log := audit.AuditLog{
		ActorType:   domain.ActorTypeStaff,
		ActorID:     &actorID,
		SubjectType: audit.SubjectEducationPage,
		SubjectID:   &subjectID,
		Action:      action,
		Entity:      entity,
		Metadata:    metadata,
	}
	if entity == audit.EducationPage {
		log.EntityID = &subjectID
	}
	_, err := s.auditSvc.LogEvent(ctx, q, log)
	return err
}
