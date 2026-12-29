package coursefeedbacks

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/domain"
)

type Service struct {
	db       *sql.DB
	repo     *Repository
	auditSvc audit.Logger
	now      func() time.Time
}

func NewService(db *sql.DB, auditSvc audit.Logger) *Service {
	return &Service{db: db, repo: NewRepository(), auditSvc: auditSvc, now: time.Now}
}

// List returns the drafts and published quotes for staff.
func (s *Service) List(ctx context.Context) ([]*Feedback, error) {
	return s.repo.List(ctx, s.db)
}

// ListPublic returns the quotes the website shows.
func (s *Service) ListPublic(ctx context.Context) ([]*Feedback, error) {
	return s.repo.ListPublic(ctx, s.db)
}

// GetByID returns ErrNotFound for a missing quote.
func (s *Service) GetByID(ctx context.Context, id int) (*Feedback, error) {
	return found(s.repo.GetByID(ctx, s.db, id))
}

// Create stores a new draft at the end.
func (s *Service) Create(ctx context.Context, actorID int, raw RawInput) (*Feedback, error) {
	in, err := PrepareInput(raw, s.now())
	if err != nil {
		return nil, err
	}
	return database.InTxResult(ctx, s.db, func(ctx context.Context, tx *sql.Tx) (*Feedback, error) {
		id, err := s.repo.Create(ctx, tx, actorID, in)
		if err != nil {
			return nil, err
		}
		if err := s.logEvent(ctx, tx, actorID, &id, audit.CourseFeedbackCreated, nil); err != nil {
			return nil, err
		}
		return s.repo.GetByID(ctx, tx, id)
	})
}

// Update replaces the texts and the consent. The confirmation in raw is
// about the texts in raw, so a draft saved without it loses an earlier one
// and a published quote is refused without it. Saving what is already stored
// writes and logs nothing.
func (s *Service) Update(ctx context.Context, actorID, id int, raw RawInput) (*Feedback, error) {
	in, err := PrepareInput(raw, s.now())
	if err != nil {
		return nil, err
	}
	return s.inFeedbackTx(ctx, id, func(ctx context.Context, tx *sql.Tx, current *Feedback) error {
		if current.PublishedAt != nil {
			if err := publishable(in.Texts, in.ConsentConfirmed); err != nil {
				return err
			}
		}
		changed := changedFields(current, in)
		if len(changed) == 0 {
			return nil
		}
		if err := s.repo.Update(ctx, tx, id, in); err != nil {
			return err
		}
		return s.logEvent(ctx, tx, actorID, &id, audit.CourseFeedbackUpdated, audit.Metadata{"changed_fields": changed})
	})
}

// Publish makes a complete quote with a confirmed consent public.
func (s *Service) Publish(ctx context.Context, actorID, id int) (*Feedback, error) {
	return s.inFeedbackTx(ctx, id, func(ctx context.Context, tx *sql.Tx, current *Feedback) error {
		if current.PublishedAt != nil {
			return ErrAlreadyPublished
		}
		if err := publishable(current.Texts, current.ConsentConfirmedAt != nil); err != nil {
			return err
		}
		if err := s.repo.SetPublished(ctx, tx, id, true); err != nil {
			return err
		}
		return s.logEvent(ctx, tx, actorID, &id, audit.CourseFeedbackPublished, nil)
	})
}

// Unpublish hides a quote but keeps it stored. It is not how a consent is
// withdrawn; that is Delete.
func (s *Service) Unpublish(ctx context.Context, actorID, id int) (*Feedback, error) {
	return s.inFeedbackTx(ctx, id, func(ctx context.Context, tx *sql.Tx, current *Feedback) error {
		if current.PublishedAt == nil {
			return ErrNotPublished
		}
		if err := s.repo.SetPublished(ctx, tx, id, false); err != nil {
			return err
		}
		return s.logEvent(ctx, tx, actorID, &id, audit.CourseFeedbackUnpublished, nil)
	})
}

// Delete removes a draft or published quote for good, texts and consent
// included. It is the one step staff take when a participant withdraws the
// consent; only the event without any of the texts stays.
func (s *Service) Delete(ctx context.Context, actorID, id int) error {
	return database.InTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		current, err := found(s.repo.GetByIDForUpdate(ctx, tx, id))
		if err != nil {
			return err
		}
		if err := s.repo.Delete(ctx, tx, id); err != nil {
			return err
		}
		return s.logEvent(ctx, tx, actorID, &id, audit.CourseFeedbackDeleted, audit.Metadata{"was_published": current.PublishedAt != nil})
	})
}

// Reorder sets the order to rawIDs, which must list every quote exactly once.
// A malformed list is a field error; a well-formed one that does not match
// the stored quotes is ErrOrderChanged. It returns the list in the new order.
func (s *Service) Reorder(ctx context.Context, actorID int, rawIDs []string) ([]*Feedback, error) {
	ids, err := parseOrder(rawIDs)
	if err != nil {
		return nil, err
	}
	return database.InTxResult(ctx, s.db, func(ctx context.Context, tx *sql.Tx) ([]*Feedback, error) {
		stored, err := s.repo.LockIDs(ctx, tx)
		if err != nil {
			return nil, err
		}
		if len(ids) != len(stored) {
			return nil, ErrOrderChanged
		}
		for _, id := range ids {
			if !stored[id] {
				return nil, ErrOrderChanged
			}
		}
		if err := s.repo.SetOrder(ctx, tx, ids); err != nil {
			return nil, err
		}
		if err := s.logEvent(ctx, tx, actorID, nil, audit.CourseFeedbacksReordered, audit.Metadata{"count": len(ids), "ids": ids}); err != nil {
			return nil, err
		}
		return s.repo.List(ctx, tx)
	})
}

// inFeedbackTx runs fn in a transaction that holds the lock of the quote, and
// returns the quote as fn left it.
func (s *Service) inFeedbackTx(ctx context.Context, id int, fn func(ctx context.Context, tx *sql.Tx, current *Feedback) error) (*Feedback, error) {
	return database.InTxResult(ctx, s.db, func(ctx context.Context, tx *sql.Tx) (*Feedback, error) {
		current, err := found(s.repo.GetByIDForUpdate(ctx, tx, id))
		if err != nil {
			return nil, err
		}
		if err := fn(ctx, tx, current); err != nil {
			return nil, err
		}
		return s.repo.GetByID(ctx, tx, id)
	})
}

func found(f *Feedback, err error) (*Feedback, error) {
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return f, err
}

// logEvent writes an event; a change of the order has no ID. See the package
// comment for what metadata must never hold.
func (s *Service) logEvent(ctx context.Context, q database.Querier, actorID int, id *int, action audit.Action, metadata audit.Metadata) error {
	_, err := s.auditSvc.LogEvent(ctx, q, audit.AuditLog{
		ActorType:   domain.ActorTypeStaff,
		ActorID:     &actorID,
		SubjectType: audit.SubjectCourseFeedback,
		SubjectID:   id,
		Action:      action,
		Entity:      audit.CourseFeedback,
		EntityID:    id,
		Metadata:    metadata,
	})
	return err
}
