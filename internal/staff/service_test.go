package staff

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/domain"
)

var staffColumns = []string{"id", "full_name", "email", "password", "session_version", "created_at", "updated_at", "deleted_at"}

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
		WillReturnRows(sqlmock.NewRows(staffColumns).AddRow(1, "Admin", "admin@example.com", "hash", 0, now, now, nil))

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
		WillReturnRows(sqlmock.NewRows(staffColumns).AddRow(1, "Admin", "admin@example.com", "hash", 0, now, now, nil))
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
		WillReturnRows(sqlmock.NewRows(staffColumns).AddRow(1, "Admin", "admin@example.com", "hash", 0, now, now, nil))
	mock.ExpectCommit().WillReturnError(commitErr)

	s, err := svc.CreateInitial(context.Background(), "Admin", "admin@example.com", "hash")
	if !errors.Is(err, commitErr) {
		t.Fatalf("expected commit error, got %v", err)
	}
	if s != nil {
		t.Fatal("no staff must be returned when the commit fails")
	}
}

const insertAuditSQL = `INSERT INTO audit_logs`

func newBootstrapMock(t *testing.T) (*Service, *audit.Service, sqlmock.Sqlmock) {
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
	mock.MatchExpectationsInOrder(true)
	return NewService(db), audit.NewService(db), mock
}

// The bootstrap audit event carries only the numeric staff ID; the email,
// name and password hash must never reach audit_logs.
func TestBootstrapInitialWritesSystemAuditEventInSameTransaction(t *testing.T) {
	svc, auditSvc, mock := newBootstrapMock(t)
	now := time.Now()

	mock.ExpectBegin()
	mock.ExpectExec(lockStaffSQL).WithoutArgs().WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(insertInitialSQL).
		WithArgs("Admin", "admin@example.com", "hash").
		WillReturnRows(sqlmock.NewRows(staffColumns).AddRow(5, "Admin", "admin@example.com", "hash", 0, now, now, nil))
	mock.ExpectQuery(insertAuditSQL).
		WithArgs(domain.ActorTypeSystem, nil, audit.SubjectStaff, 5, audit.StaffBootstrapped, audit.Staff, 5, []byte(`{}`), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"id", "actor_type", "actor_id", "subject_type", "subject_id", "action", "entity", "entity_id", "metadata", "created_at"}).
			AddRow(1, "system", nil, "staff", 5, "staff_bootstrapped", "staff", 5, []byte(`{}`), now))
	mock.ExpectCommit()

	s, err := svc.BootstrapInitial(context.Background(), auditSvc, " Admin ", "Admin@Example.com", "hash")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if s.ID != 5 || s.Email != "admin@example.com" {
		t.Fatalf("unexpected staff %+v", s)
	}
}

func TestBootstrapInitialRollsBackWhenAuditFails(t *testing.T) {
	svc, auditSvc, mock := newBootstrapMock(t)
	now := time.Now()
	auditErr := errors.New("audit insert failed")

	mock.ExpectBegin()
	mock.ExpectExec(lockStaffSQL).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(insertInitialSQL).
		WillReturnRows(sqlmock.NewRows(staffColumns).AddRow(5, "Admin", "admin@example.com", "hash", 0, now, now, nil))
	mock.ExpectQuery(insertAuditSQL).WillReturnError(auditErr)
	mock.ExpectRollback()

	s, err := svc.BootstrapInitial(context.Background(), auditSvc, "Admin", "admin@example.com", "hash")
	if !errors.Is(err, auditErr) {
		t.Fatalf("expected audit error, got %v", err)
	}
	if errors.Is(err, ErrInitialAccountExists) || s != nil {
		t.Fatalf("an audit failure must roll back without a staff result, got %+v, %v", s, err)
	}
}

func TestBootstrapInitialWritesNoAuditWhenAccountExists(t *testing.T) {
	svc, auditSvc, mock := newBootstrapMock(t)

	mock.ExpectBegin()
	mock.ExpectExec(lockStaffSQL).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(insertInitialSQL).WillReturnRows(sqlmock.NewRows(staffColumns))
	mock.ExpectRollback()

	if _, err := svc.BootstrapInitial(context.Background(), auditSvc, "Admin", "admin@example.com", "hash"); !errors.Is(err, ErrInitialAccountExists) {
		t.Fatalf("expected ErrInitialAccountExists, got %v", err)
	}
}

func TestBootstrapInitialMapsUniqueViolationToExistingAccount(t *testing.T) {
	svc, auditSvc, mock := newBootstrapMock(t)

	mock.ExpectBegin()
	mock.ExpectExec(lockStaffSQL).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(insertInitialSQL).WillReturnError(&pq.Error{Code: "23505"})
	mock.ExpectRollback()

	if _, err := svc.BootstrapInitial(context.Background(), auditSvc, "Admin", "admin@example.com", "hash"); !errors.Is(err, ErrInitialAccountExists) {
		t.Fatalf("expected ErrInitialAccountExists, got %v", err)
	}
}

func TestNormalizeEmail(t *testing.T) {
	if got := NormalizeEmail("  Admin@Example.COM\t"); got != "admin@example.com" {
		t.Fatalf("unexpected normalized email %q", got)
	}
}
