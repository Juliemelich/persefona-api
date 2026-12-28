package contactspage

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
}

func NewService(db *sql.DB, auditSvc audit.Logger) *Service {
	return &Service{db: db, repo: NewRepository(), auditSvc: auditSvc}
}

// GetAdmin returns the page with its translations. The page always exists:
// the migration inserts its row.
func (s *Service) GetAdmin(ctx context.Context) (*ContactsPage, error) {
	return s.loadAdmin(ctx, s.db)
}

func (s *Service) loadAdmin(ctx context.Context, q database.Querier) (*ContactsPage, error) {
	p, err := s.repo.Get(ctx, q)
	if err != nil {
		return nil, err
	}
	return s.withTranslations(ctx, q, p)
}

// withTranslations adds the stored translations to p.
func (s *Service) withTranslations(ctx context.Context, q database.Querier, p *ContactsPage) (*ContactsPage, error) {
	translations, err := s.repo.ListTranslations(ctx, q)
	if err != nil {
		return nil, err
	}
	p.Translations = translations
	return p, nil
}

// Update changes the sent fields under a row lock and logs
// contacts_page_updated with the names of the changed fields. A patch that
// changes nothing writes nothing, logs nothing and returns the page as it is.
func (s *Service) Update(ctx context.Context, actorID int, p Patch) (*ContactsPage, error) {
	return database.InTxResult(ctx, s.db, func(ctx context.Context, tx *sql.Tx) (*ContactsPage, error) {
		current, err := s.repo.GetForUpdate(ctx, tx)
		if err != nil {
			return nil, err
		}
		next, err := apply(current, p)
		if err != nil {
			return nil, err
		}
		changed := changedFields(current, next)
		if len(changed) == 0 {
			return s.withTranslations(ctx, tx, current)
		}

		if err := s.repo.Update(ctx, tx, next); err != nil {
			return nil, err
		}
		if err := s.logEvent(ctx, tx, actorID, audit.ContactsPageUpdated, audit.ContactsPage, audit.Metadata{
			"changed_fields": changed,
		}); err != nil {
			return nil, err
		}
		return s.loadAdmin(ctx, tx)
	})
}

// logEvent writes an event of the page (subject contacts_page, ID 1). The
// page entity carries ID 1; the translation entity has no ID.
func (s *Service) logEvent(ctx context.Context, q database.Querier, actorID int, action audit.Action, entity audit.Entity, metadata audit.Metadata) error {
	subjectID := ID
	var entityID *int
	if entity == audit.ContactsPage {
		entityID = &subjectID
	}
	_, err := s.auditSvc.LogEvent(ctx, q, audit.AuditLog{
		ActorType:   domain.ActorTypeStaff,
		ActorID:     &actorID,
		SubjectType: audit.SubjectContactsPage,
		SubjectID:   &subjectID,
		Action:      action,
		Entity:      entity,
		EntityID:    entityID,
		Metadata:    metadata,
	})
	return err
}
