package staff

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"

	"github.com/lib/pq"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/domain"
)

var (
	ErrUserNotFound         = errors.New("user not found")
	ErrInitialAccountExists = errors.New("initial staff account already exists")
	// ErrEmailTaken is returned when another account already uses the email.
	ErrEmailTaken = errors.New("email already in use")
	// ErrCredentialsChanged is returned when the account no longer matches
	// the credential snapshot a profile change was authorized against.
	ErrCredentialsChanged = errors.New("staff credentials changed concurrently")

	errNoAuditLogger = errors.New("staff profile changes require an audit logger")
)

const (
	pqUniqueViolation = "23505"

	// maxEmailLength is the longest address usable in SMTP (RFC 5321).
	maxEmailLength = 254
)

var emailRegex = regexp.MustCompile(`^[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,}$`)

type Service struct {
	db    *sql.DB
	repo  *Repository
	audit audit.Logger
}

func NewService(db *sql.DB) *Service {
	return &Service{db: db, repo: NewRepository(db)}
}

// WithAudit enables the profile mutations, which write their audit event in
// the same transaction. Without it they fail closed.
func (s *Service) WithAudit(logger audit.Logger) *Service {
	s.audit = logger
	return s
}

// NormalizeEmail is the canonical form used for lookups, storage and the
// login throttle key.
func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// IsValidEmail reports whether a normalized email is acceptable for an
// account. It uses the same pattern as the bootstrap command.
func IsValidEmail(email string) bool {
	return len(email) <= maxEmailLength && emailRegex.MatchString(email)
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

// ChangeEmail sets the normalized email of the account described by current,
// only while it still matches that verified snapshot, and writes the
// `staff_email_changed` audit event in the same transaction.
func (s *Service) ChangeEmail(ctx context.Context, current Credentials, email string) (*Staff, error) {
	return s.changeProfile(ctx, current, audit.StaffEmailChanged, func(ctx context.Context, tx *sql.Tx) (*Staff, error) {
		return s.repo.UpdateEmail(ctx, tx, current, NormalizeEmail(email))
	})
}

// ChangePassword stores a new password hash and increments the session
// version, only while the account still matches the verified snapshot, and
// writes the `staff_password_changed` audit event in the same transaction.
func (s *Service) ChangePassword(ctx context.Context, current Credentials, passwordHash string) (*Staff, error) {
	return s.changeProfile(ctx, current, audit.StaffPasswordChanged, func(ctx context.Context, tx *sql.Tx) (*Staff, error) {
		return s.repo.UpdatePassword(ctx, tx, current, passwordHash)
	})
}

// changeProfile runs update and its audit event (numeric IDs only) in one
// transaction. Database errors are reduced to their SQLSTATE so constraint
// details and values never reach logs or callers.
func (s *Service) changeProfile(ctx context.Context, current Credentials, action audit.Action, update func(ctx context.Context, tx *sql.Tx) (*Staff, error)) (*Staff, error) {
	if s.audit == nil {
		return nil, errNoAuditLogger
	}

	updated, err := database.InTxResult(ctx, s.db, func(ctx context.Context, tx *sql.Tx) (*Staff, error) {
		updated, err := update(ctx, tx)
		if err != nil {
			return nil, err
		}

		id := current.ID
		if _, err := s.audit.LogEvent(ctx, tx, audit.AuditLog{
			ActorType:   domain.ActorTypeStaff,
			ActorID:     &id,
			SubjectType: audit.SubjectStaff,
			SubjectID:   &id,
			Action:      action,
			Entity:      audit.Staff,
			EntityID:    &id,
		}); err != nil {
			return nil, err
		}
		return updated, nil
	})
	if err != nil {
		var pqErr *pq.Error
		switch {
		case errors.Is(err, sql.ErrNoRows):
			return nil, ErrCredentialsChanged
		case errors.As(err, &pqErr) && pqErr.Code == pqUniqueViolation:
			return nil, ErrEmailTaken
		case errors.As(err, &pqErr):
			return nil, fmt.Errorf("%s: database error (SQLSTATE %s)", action, pqErr.Code)
		}
		return nil, err
	}

	return updated, nil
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
