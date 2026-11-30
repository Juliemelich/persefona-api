package audit

import (
	"context"
	"database/sql"
	"time"

	"github.com/Juliemelich/persefona-api/internal/database"
)

// Logger is the contract services depend on. LogEvent must be called with the
// business change's transaction so the event commits or rolls back with it;
// callers must not swallow its error.
type Logger interface {
	LogEvent(ctx context.Context, q database.Querier, log AuditLog) (*AuditLog, error)
}

var _ Logger = (*Service)(nil)

type Service struct {
	db   *sql.DB
	repo *Repository
}

func NewService(db *sql.DB) *Service {
	return &Service{db: db, repo: NewRepository(db)}
}

// LogEvent validates the event, redacts secret-looking metadata and writes it
// using q, so it shares the caller's transaction.
func (s *Service) LogEvent(ctx context.Context, q database.Querier, log AuditLog) (*AuditLog, error) {
	if err := log.Validate(); err != nil {
		return nil, err
	}
	log.Metadata = SanitizeMetadata(log.Metadata)
	log.CreatedAt = time.Now()
	return s.repo.Create(ctx, q, &log)
}

// HasEvent reports whether action was ever logged for the entity.
func (s *Service) HasEvent(ctx context.Context, q database.Querier, entity Entity, entityID int, action Action) (bool, error) {
	return s.repo.Exists(ctx, q, entity, entityID, action)
}
