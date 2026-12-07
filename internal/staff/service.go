package staff

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"strings"

	"github.com/lib/pq"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/domain"
)

var (
	ErrUserNotFound         = errors.New("user not found")
	ErrInitialAccountExists = errors.New("initial staff account already exists")
)

const pqUniqueViolation = "23505"

type Service struct {
	db   *sql.DB
	repo *Repository
}

func NewService(db *sql.DB) *Service {
	return &Service{db: db, repo: NewRepository(db)}
}

// NormalizeEmail is the canonical form used for lookups, storage and the
// login throttle key.
func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func (s *Service) GetByEmail(ctx context.Context, email string) (*Staff, error) {
	staff, err := s.repo.GetByEmail(ctx, s.db, NormalizeEmail(email))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrUserNotFound
		}

		slog.With("service", "staff").With("error", err).Error("failed to get staff by email")
		return nil, err
	}

	return staff, nil
}

func (s *Service) GetByID(ctx context.Context, id int) (*Staff, error) {
	staff, err := s.repo.GetByID(ctx, s.db, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrUserNotFound
		}

		slog.With("service", "staff").With("id", id).With("error", err).Error("failed to get staff by id")
		return nil, err
	}

	return staff, nil
}

// CreateInitial provisions the first staff account. It refuses to run once
// any staff account exists, so it cannot be used to add further accounts.
func (s *Service) CreateInitial(ctx context.Context, fullName, email, passwordHash string) (*Staff, error) {
	return s.createInitial(ctx, fullName, email, passwordHash, nil)
}

// BootstrapInitial is CreateInitial for production provisioning: it also
// writes the system `staff_bootstrapped` audit event in the same transaction,
// so an audit failure rolls the account back. The event carries only the
// numeric staff ID, never the email, name or password hash.
func (s *Service) BootstrapInitial(ctx context.Context, auditLogger audit.Logger, fullName, email, passwordHash string) (*Staff, error) {
	return s.createInitial(ctx, fullName, email, passwordHash, func(ctx context.Context, tx *sql.Tx, created *Staff) error {
		id := created.ID
		_, err := auditLogger.LogEvent(ctx, tx, audit.AuditLog{
			ActorType:   domain.ActorTypeSystem,
			SubjectType: audit.SubjectStaff,
			SubjectID:   &id,
			Action:      audit.StaffBootstrapped,
			Entity:      audit.Staff,
			EntityID:    &id,
		})
		return err
	})
}

// createInitial runs Repository.CreateInitial, whose EXCLUSIVE lock is the
// transaction's first statement, so the emptiness check is serialized at any
// isolation level. afterInsert, when set, runs in the same transaction.
func (s *Service) createInitial(ctx context.Context, fullName, email, passwordHash string, afterInsert func(ctx context.Context, tx *sql.Tx, created *Staff) error) (*Staff, error) {
	staff, err := database.InTxResult(ctx, s.db, func(ctx context.Context, tx *sql.Tx) (*Staff, error) {
		created, err := s.repo.CreateInitial(ctx, tx, strings.TrimSpace(fullName), NormalizeEmail(email), passwordHash)
		if err != nil {
			return nil, err
		}
		if afterInsert != nil {
			if err := afterInsert(ctx, tx, created); err != nil {
				return nil, err
			}
		}
		return created, nil
	})
	if err != nil {
		var pqErr *pq.Error
		if errors.Is(err, sql.ErrNoRows) || (errors.As(err, &pqErr) && pqErr.Code == pqUniqueViolation) {
			return nil, ErrInitialAccountExists
		}
		return nil, err
	}

	return staff, nil
}
