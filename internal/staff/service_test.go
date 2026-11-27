package staff

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
)

var staffColumns = []string{"id", "full_name", "email", "password", "created_at", "updated_at", "deleted_at"}

func newMock(t *testing.T) (*Service, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	t.Cleanup(func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unmet expectations: %v", err)
		}
		_ = db.Close()
	})
	return NewService(db), mock
}

func TestGetByEmailNormalizesAndReturnsActiveStaff(t *testing.T) {
	svc, mock := newMock(t)
	now := time.Now()

	mock.ExpectQuery(`FROM staff\s+WHERE email = \$1 AND deleted_at IS NULL`).
		WithArgs("admin@example.com").
		WillReturnRows(sqlmock.NewRows(staffColumns).AddRow(1, "Admin", "admin@example.com", "hash", now, now, nil))

	s, err := svc.GetByEmail(context.Background(), "  Admin@Example.com ")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if s.ID != 1 || s.Email != "admin@example.com" {
		t.Fatalf("unexpected staff %+v", s)
	}
}

func TestGetByEmailNotFound(t *testing.T) {
	svc, mock := newMock(t)
	mock.ExpectQuery(`FROM staff`).WithArgs("nobody@example.com").WillReturnError(sql.ErrNoRows)

	if _, err := svc.GetByEmail(context.Background(), "nobody@example.com"); !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("expected ErrUserNotFound, got %v", err)
	}
}

func TestGetByIDNotFound(t *testing.T) {
	svc, mock := newMock(t)
	mock.ExpectQuery(`FROM staff\s+WHERE id = \$1 AND deleted_at IS NULL`).WithArgs(7).WillReturnError(sql.ErrNoRows)

	if _, err := svc.GetByID(context.Background(), 7); !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("expected ErrUserNotFound, got %v", err)
	}
}

const (
	lockStaffSQL     = `^\s*LOCK TABLE staff IN EXCLUSIVE MODE\s*$`
	insertInitialSQL = `INSERT INTO staff \(full_name, email, password\)\s+SELECT \$1, \$2, \$3\s+WHERE NOT EXISTS \(SELECT 1 FROM staff\)`
)

// The emptiness check and insert must run in one transaction that first takes
// an EXCLUSIVE lock on staff, so concurrent seeders serialize instead of both
// observing an empty table.
func TestCreateInitialLocksTableAndInsertsInOneTransaction(t *testing.T) {
	svc, mock := newMock(t)
	mock.MatchExpectationsInOrder(true)
	now := time.Now()

	mock.ExpectBegin()
	mock.ExpectExec(lockStaffSQL).WithoutArgs().WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(insertInitialSQL).
		WithArgs("Admin", "admin@example.com", "hash").
		WillReturnRows(sqlmock.NewRows(staffColumns).AddRow(1, "Admin", "admin@example.com", "hash", now, now, nil))
	mock.ExpectCommit()

	s, err := svc.CreateInitial(context.Background(), " Admin ", "Admin@Example.com", "hash")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if s.ID != 1 {
		t.Fatalf("unexpected staff %+v", s)
	}
}

func TestCreateInitialRollsBackWhenAccountExists(t *testing.T) {
	svc, mock := newMock(t)
	mock.MatchExpectationsInOrder(true)

	mock.ExpectBegin()
	mock.ExpectExec(lockStaffSQL).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(insertInitialSQL).WillReturnRows(sqlmock.NewRows(staffColumns))
	mock.ExpectRollback()

	if _, err := svc.CreateInitial(context.Background(), "Admin", "admin@example.com", "hash"); !errors.Is(err, ErrInitialAccountExists) {
		t.Fatalf("expected ErrInitialAccountExists, got %v", err)
	}
}

func TestCreateInitialRollsBackOnUniqueViolation(t *testing.T) {
	svc, mock := newMock(t)
	mock.MatchExpectationsInOrder(true)

	mock.ExpectBegin()
	mock.ExpectExec(lockStaffSQL).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(insertInitialSQL).WillReturnError(&pq.Error{Code: "23505"})
	mock.ExpectRollback()

	if _, err := svc.CreateInitial(context.Background(), "Admin", "admin@example.com", "hash"); !errors.Is(err, ErrInitialAccountExists) {
		t.Fatalf("expected ErrInitialAccountExists, got %v", err)
	}
}

func TestCreateInitialRollsBackWithoutInsertWhenLockFails(t *testing.T) {
	svc, mock := newMock(t)
	mock.MatchExpectationsInOrder(true)
	lockErr := errors.New("lock timeout")

	mock.ExpectBegin()
	mock.ExpectExec(lockStaffSQL).WillReturnError(lockErr)
	mock.ExpectRollback()

	_, err := svc.CreateInitial(context.Background(), "Admin", "admin@example.com", "hash")
	if !errors.Is(err, lockErr) {
		t.Fatalf("expected lock error, got %v", err)
	}
	if errors.Is(err, ErrInitialAccountExists) {
		t.Fatal("a lock failure must not be reported as an existing account")
	}
}

func TestCreateInitialFailsWhenBeginFails(t *testing.T) {
	svc, mock := newMock(t)
	beginErr := errors.New("connection refused")
	mock.ExpectBegin().WillReturnError(beginErr)

	if _, err := svc.CreateInitial(context.Background(), "Admin", "admin@example.com", "hash"); !errors.Is(err, beginErr) {
		t.Fatalf("expected begin error, got %v", err)
	}
}

func TestCreateInitialReturnsCommitError(t *testing.T) {
	svc, mock := newMock(t)
	mock.MatchExpectationsInOrder(true)
	now := time.Now()
	commitErr := errors.New("commit failed")

	mock.ExpectBegin()
	mock.ExpectExec(lockStaffSQL).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(insertInitialSQL).
		WillReturnRows(sqlmock.NewRows(staffColumns).AddRow(1, "Admin", "admin@example.com", "hash", now, now, nil))
	mock.ExpectCommit().WillReturnError(commitErr)

	s, err := svc.CreateInitial(context.Background(), "Admin", "admin@example.com", "hash")
	if !errors.Is(err, commitErr) {
		t.Fatalf("expected commit error, got %v", err)
	}
	if s != nil {
		t.Fatal("no staff must be returned when the commit fails")
	}
}

func TestNormalizeEmail(t *testing.T) {
	if got := NormalizeEmail("  Admin@Example.COM\t"); got != "admin@example.com" {
		t.Fatalf("unexpected normalized email %q", got)
	}
}
