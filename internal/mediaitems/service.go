package mediaitems

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/lib/pq"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/domain"
)

const (
	pqUniqueViolation = "23505"
	urlUniqueIndex    = "uq_media_items_url"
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

// List returns the drafts and published items for staff.
func (s *Service) List(ctx context.Context) ([]*Item, error) {
	return s.repo.List(ctx, s.db)
}

// ListPublished returns the items the website shows.
func (s *Service) ListPublished(ctx context.Context) ([]*Item, error) {
	return s.repo.ListPublished(ctx, s.db)
}

// GetByID returns ErrNotFound for missing and deleted items.
func (s *Service) GetByID(ctx context.Context, id int) (*Item, error) {
	return found(s.repo.GetByID(ctx, s.db, id))
}

// Create stores a new draft.
func (s *Service) Create(ctx context.Context, actorID int, raw Content) (*Item, error) {
	c, err := Prepare(raw, s.now())
	if err != nil {
		return nil, err
	}
	return database.InTxResult(ctx, s.db, func(ctx context.Context, tx *sql.Tx) (*Item, error) {
		id, err := s.repo.Create(ctx, tx, actorID, c)
		if err != nil {
			return nil, urlError(err)
		}
		if err := s.logEvent(ctx, tx, actorID, id, audit.MediaItemCreated, nil); err != nil {
			return nil, err
		}
		return s.repo.GetByID(ctx, tx, id)
	})
}

// Update replaces the content of a draft or published item. A published one
// must stay without the working text marker. Saving what is already stored
// writes and logs nothing.
func (s *Service) Update(ctx context.Context, actorID, id int, raw Content) (*Item, error) {
	c, err := Prepare(raw, s.now())
	if err != nil {
		return nil, err
	}
	return s.inItemTx(ctx, id, func(ctx context.Context, tx *sql.Tx, current *Item) error {
		if current.PublishedAt != nil {
			if err := publishable(c); err != nil {
				return err
			}
		}
		changed := changedFields(current.Content, c)
		if len(changed) == 0 {
			return nil
		}
		if err := s.repo.Update(ctx, tx, id, c); err != nil {
			return urlError(err)
		}
		return s.logEvent(ctx, tx, actorID, id, audit.MediaItemUpdated, audit.Metadata{"changed_fields": changed})
	})
}

// Publish makes a draft without the working text marker public.
func (s *Service) Publish(ctx context.Context, actorID, id int) (*Item, error) {
	return s.inItemTx(ctx, id, func(ctx context.Context, tx *sql.Tx, current *Item) error {
		if current.PublishedAt != nil {
			return ErrAlreadyPublished
		}
		if err := publishable(current.Content); err != nil {
			return err
		}
		if err := s.repo.SetPublished(ctx, tx, id, true); err != nil {
			return err
		}
		return s.logEvent(ctx, tx, actorID, id, audit.MediaItemPublished, nil)
	})
}

// Unpublish turns a published item back into a draft.
func (s *Service) Unpublish(ctx context.Context, actorID, id int) (*Item, error) {
	return s.inItemTx(ctx, id, func(ctx context.Context, tx *sql.Tx, current *Item) error {
		if current.PublishedAt == nil {
			return ErrNotPublished
		}
		if err := s.repo.SetPublished(ctx, tx, id, false); err != nil {
			return err
		}
		return s.logEvent(ctx, tx, actorID, id, audit.MediaItemUnpublished, nil)
	})
}

// Delete soft-deletes a draft or published item.
func (s *Service) Delete(ctx context.Context, actorID, id int) error {
	return database.InTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		current, err := found(s.repo.GetByIDForUpdate(ctx, tx, id))
		if err != nil {
			return err
		}
		if err := s.repo.SoftDelete(ctx, tx, id); err != nil {
			return err
		}
		return s.logEvent(ctx, tx, actorID, id, audit.MediaItemDeleted, audit.Metadata{"was_published": current.PublishedAt != nil})
	})
}

// inItemTx runs fn in a transaction that holds the lock of the item, and
// returns the item as fn left it.
func (s *Service) inItemTx(ctx context.Context, id int, fn func(ctx context.Context, tx *sql.Tx, current *Item) error) (*Item, error) {
	return database.InTxResult(ctx, s.db, func(ctx context.Context, tx *sql.Tx) (*Item, error) {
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

func found(i *Item, err error) (*Item, error) {
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return i, err
}

// urlError turns the violation of the unique address into a field error.
func urlError(err error) error {
	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == pqUniqueViolation && pqErr.Constraint == urlUniqueIndex {
		return &ValidationError{Errors: []domain.ValidationError{{Field: "url", Message: urlTakenMessage}}}
	}
	return err
}

func (s *Service) logEvent(ctx context.Context, q database.Querier, actorID, id int, action audit.Action, metadata audit.Metadata) error {
	_, err := s.auditSvc.LogEvent(ctx, q, audit.AuditLog{
		ActorType:   domain.ActorTypeStaff,
		ActorID:     &actorID,
		SubjectType: audit.SubjectMediaItem,
		SubjectID:   &id,
		Action:      action,
		Entity:      audit.MediaItem,
		EntityID:    &id,
		Metadata:    metadata,
	})
	return err
}
