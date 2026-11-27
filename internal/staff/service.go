package staff

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"strings"

	"github.com/lib/pq"

	"github.com/Juliemelich/persefona-api/internal/database"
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
	staff, err := database.InTxResult(ctx, s.db, func(ctx context.Context, tx *sql.Tx) (*Staff, error) {
		return s.repo.CreateInitial(ctx, tx, strings.TrimSpace(fullName), NormalizeEmail(email), passwordHash)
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
