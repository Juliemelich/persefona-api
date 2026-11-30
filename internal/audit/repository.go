package audit

import (
	"context"
	"database/sql"

	"github.com/Juliemelich/persefona-api/internal/database"
)

type Repository struct {
	db *sql.DB
}

func NewRepository(db *sql.DB) *Repository {
	return &Repository{db: db}
}

func (r *Repository) Create(ctx context.Context, q database.Querier, auditLog *AuditLog) (*AuditLog, error) {
	query := `
		INSERT INTO audit_logs (actor_type, actor_id, subject_type, subject_id, action, entity, entity_id, metadata, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING id, actor_type, actor_id, subject_type, subject_id, action, entity, entity_id, metadata, created_at
	`

	row := q.QueryRowContext(
		ctx,
		query,
		auditLog.ActorType,
		auditLog.ActorID,
		auditLog.SubjectType,
		auditLog.SubjectID,
		auditLog.Action,
		auditLog.Entity,
		auditLog.EntityID,
		auditLog.Metadata,
		auditLog.CreatedAt,
	)
	return scan(row)
}

// Exists reports whether an event with the given action was ever logged for
// the entity. Audit entries are never deleted, so this is a durable history
// check.
func (r *Repository) Exists(ctx context.Context, q database.Querier, entity Entity, entityID int, action Action) (bool, error) {
	query := `
		SELECT EXISTS (
			SELECT 1 FROM audit_logs
			WHERE entity = $1 AND entity_id = $2 AND action = $3
		)
	`

	var exists bool
	err := q.QueryRowContext(ctx, query, entity, entityID, action).Scan(&exists)
	return exists, err
}

func scan(row *sql.Row) (*AuditLog, error) {
	auditLog := &AuditLog{}
	err := row.Scan(
		&auditLog.ID,
		&auditLog.ActorType,
		&auditLog.ActorID,
		&auditLog.SubjectType,
		&auditLog.SubjectID,
		&auditLog.Action,
		&auditLog.Entity,
		&auditLog.EntityID,
		&auditLog.Metadata,
		&auditLog.CreatedAt,
	)
	return auditLog, err
}
