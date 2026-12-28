package services

import (
	"context"
	"database/sql"
	"errors"

	"github.com/lib/pq"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/translation"
)

const (
	pqUniqueViolation = "23505"
	titleUniqueIndex  = "uq_services_group_title"
)

type Service struct {
	db       *sql.DB
	repo     *Repository
	auditSvc audit.Logger
}

func NewService(db *sql.DB, auditSvc audit.Logger) *Service {
	return &Service{db: db, repo: NewRepository(), auditSvc: auditSvc}
}

// List returns the drafts and published services of both groups for staff.
func (s *Service) List(ctx context.Context) ([]*HelpService, error) {
	list, err := s.repo.List(ctx, s.db)
	if err != nil {
		return nil, err
	}
	return list, s.repo.LoadTranslations(ctx, s.db, list)
}

// GetByID returns ErrNotFound for missing and deleted services.
func (s *Service) GetByID(ctx context.Context, id int) (*HelpService, error) {
	return s.get(ctx, s.db, id)
}

// Create stores a new draft at the end of its group.
func (s *Service) Create(ctx context.Context, actorID int, in Input) (*HelpService, error) {
	in, err := PrepareInput(in)
	if err != nil {
		return nil, err
	}
	return database.InTxResult(ctx, s.db, func(ctx context.Context, tx *sql.Tx) (*HelpService, error) {
		id, err := s.repo.Create(ctx, tx, actorID, in)
		if err != nil {
			return nil, titleError(err)
		}
		if err := s.logEvent(ctx, tx, actorID, id, audit.ServiceCreated, audit.HelpService, audit.Metadata{"group": string(in.Group)}); err != nil {
			return nil, err
		}
		return s.get(ctx, tx, id)
	})
}

// Update replaces the texts and the group of a draft or published service. A
// published one must stay publishable. Saving what is already stored writes
// and logs nothing.
func (s *Service) Update(ctx context.Context, actorID, id int, in Input) (*HelpService, error) {
	in, err := PrepareInput(in)
	if err != nil {
		return nil, err
	}
	return s.inServiceTx(ctx, id, func(ctx context.Context, tx *sql.Tx, current *HelpService) error {
		if current.PublishedAt != nil {
			if err := publishable(in.Content, translation.HasWorkingTextMarker); err != nil {
				return err
			}
		}
		changed := changedFields(current.Content, in.Content)
		if current.Group != in.Group {
			changed = append([]string{"group"}, changed...)
		}
		if len(changed) == 0 {
			return nil
		}
		if err := s.repo.Update(ctx, tx, id, in); err != nil {
			return titleError(err)
		}
		return s.logEvent(ctx, tx, actorID, id, audit.ServiceUpdated, audit.HelpService,
			audit.Metadata{"group": string(in.Group), "changed_fields": changed})
	})
}

// Publish makes a draft with a title and a description and without the
// working text marker public.
func (s *Service) Publish(ctx context.Context, actorID, id int) (*HelpService, error) {
	return s.inServiceTx(ctx, id, func(ctx context.Context, tx *sql.Tx, current *HelpService) error {
		if current.PublishedAt != nil {
			return ErrAlreadyPublished
		}
		if err := publishable(current.Content, translation.HasWorkingTextMarker); err != nil {
			return err
		}
		if err := s.repo.SetPublished(ctx, tx, id, true); err != nil {
			return err
		}
		return s.logEvent(ctx, tx, actorID, id, audit.ServicePublished, audit.HelpService, audit.Metadata{"group": string(current.Group)})
	})
}

// Unpublish turns a published service back into a draft. It disappears in
// every language; the translations keep their own state.
func (s *Service) Unpublish(ctx context.Context, actorID, id int) (*HelpService, error) {
	return s.inServiceTx(ctx, id, func(ctx context.Context, tx *sql.Tx, current *HelpService) error {
		if current.PublishedAt == nil {
			return ErrNotPublished
		}
		if err := s.repo.SetPublished(ctx, tx, id, false); err != nil {
			return err
		}
		return s.logEvent(ctx, tx, actorID, id, audit.ServiceUnpublished, audit.HelpService, audit.Metadata{"group": string(current.Group)})
	})
}

// Delete soft-deletes a draft or published service.
func (s *Service) Delete(ctx context.Context, actorID, id int) error {
	return database.InTx(ctx, s.db, func(ctx context.Context, tx *sql.Tx) error {
		current, err := s.lock(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := s.repo.SoftDelete(ctx, tx, id); err != nil {
			return err
		}
		return s.logEvent(ctx, tx, actorID, id, audit.ServiceDeleted, audit.HelpService,
			audit.Metadata{"group": string(current.Group), "was_published": current.PublishedAt != nil})
	})
}

// Reorder sets the order of one group to rawIDs, which must list each of its
// non-deleted services exactly once. A malformed list or an ID that never
// existed is a field error; a well-formed list that no longer matches the
// group is ErrOrderChanged. It returns the group in the new order.
func (s *Service) Reorder(ctx context.Context, actorID int, group Group, rawIDs []string) ([]*HelpService, error) {
	if !group.valid() {
		return nil, fieldError("group", groupMessage)
	}
	ids, err := parseOrder(rawIDs)
	if err != nil {
		return nil, err
	}
	return database.InTxResult(ctx, s.db, func(ctx context.Context, tx *sql.Tx) ([]*HelpService, error) {
		current, known, err := s.repo.LockOrder(ctx, tx, group, ids)
		if err != nil {
			return nil, err
		}
		matches := len(ids) == len(current)
		for _, id := range ids {
			if !known[id] {
				return nil, fieldError("ids", orderMessage)
			}
			matches = matches && current[id]
		}
		if !matches {
			return nil, ErrOrderChanged
		}
		if err := s.repo.SetOrder(ctx, tx, ids); err != nil {
			return nil, err
		}
		if _, err := s.auditSvc.LogEvent(ctx, tx, audit.AuditLog{
			ActorType:   domain.ActorTypeStaff,
			ActorID:     &actorID,
			SubjectType: audit.SubjectService,
			Action:      audit.ServicesReordered,
			Entity:      audit.HelpService,
			Metadata:    audit.Metadata{"group": string(group), "count": len(ids), "ids": ids},
		}); err != nil {
			return nil, err
		}
		list, err := s.repo.ListGroup(ctx, tx, group)
		if err != nil {
			return nil, err
		}
		return list, s.repo.LoadTranslations(ctx, tx, list)
	})
}

func (s *Service) get(ctx context.Context, q database.Querier, id int) (*HelpService, error) {
	record, err := s.repo.GetByID(ctx, q, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return record, s.repo.LoadTranslations(ctx, q, []*HelpService{record})
}

func (s *Service) lock(ctx context.Context, tx *sql.Tx, id int) (*HelpService, error) {
	record, err := s.repo.GetByIDForUpdate(ctx, tx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return record, err
}

// inServiceTx runs fn in a transaction that holds the lock of the service,
// and returns the service for staff as fn left it.
func (s *Service) inServiceTx(ctx context.Context, id int, fn func(ctx context.Context, tx *sql.Tx, current *HelpService) error) (*HelpService, error) {
	return database.InTxResult(ctx, s.db, func(ctx context.Context, tx *sql.Tx) (*HelpService, error) {
		current, err := s.lock(ctx, tx, id)
		if err != nil {
			return nil, err
		}
		if err := fn(ctx, tx, current); err != nil {
			return nil, err
		}
		return s.get(ctx, tx, id)
	})
}

// titleError turns the violation of the unique title into a field error, so
// two editors saving the same title at once get the same answer as one.
func titleError(err error) error {
	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == pqUniqueViolation && pqErr.Constraint == titleUniqueIndex {
		return fieldError("title", titleTakenMessage)
	}
	return err
}

// logEvent writes an event of a service. A translation has no ID of its own.
func (s *Service) logEvent(ctx context.Context, q database.Querier, actorID, serviceID int, action audit.Action, entity audit.Entity, metadata audit.Metadata) error {
	log := audit.AuditLog{
		ActorType:   domain.ActorTypeStaff,
		ActorID:     &actorID,
		SubjectType: audit.SubjectService,
		SubjectID:   &serviceID,
		Action:      action,
		Entity:      entity,
		Metadata:    metadata,
	}
	if entity == audit.HelpService {
		log.EntityID = &serviceID
	}
	_, err := s.auditSvc.LogEvent(ctx, q, log)
	return err
}
