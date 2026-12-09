package staff

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"

	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/domain"
)

const (
	updateEmailSQL = `UPDATE staff\s+SET email = \$1, updated_at = NOW\(\)\s+` +
		`WHERE id = \$2 AND deleted_at IS NULL AND email = \$3 AND password = \$4 AND session_version = \$5\s+` +
		`RETURNING id, full_name, email, password, session_version, created_at, updated_at, deleted_at`
	updatePasswordSQL = `UPDATE staff\s+SET password = \$1, session_version = session_version \+ 1, updated_at = NOW\(\)\s+` +
		`WHERE id = \$2 AND deleted_at IS NULL AND password = \$3 AND session_version = \$4\s+` +
		`RETURNING id, full_name, email, password, session_version, created_at, updated_at, deleted_at`
)

var auditColumns = []string{"id", "actor_type", "actor_id", "subject_type", "subject_id", "action", "entity", "entity_id", "metadata", "created_at"}

var snapshot = Credentials{ID: 3, Email: "admin@example.com", PasswordHash: "old-hash", SessionVersion: 4}

func newProfileMock(t *testing.T) (*Service, sqlmock.Sqlmock) {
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
	return NewService(db).WithAudit(audit.NewService(db)), mock
}

func expectStaffAudit(mock sqlmock.Sqlmock, action audit.Action) *sqlmock.ExpectedQuery {
	return mock.ExpectQuery(`INSERT INTO audit_logs`).
		WithArgs(domain.ActorTypeStaff, 3, audit.SubjectStaff, 3, action, audit.Staff, 3, []byte(`{}`), sqlmock.AnyArg())
}

func auditRow(action string) *sqlmock.Rows {
	return sqlmock.NewRows(auditColumns).AddRow(1, "staff", 3, "staff", 3, action, "staff", 3, []byte(`{}`), time.Now())
}

// The update is conditional on the exact credential snapshot that was
// verified, and the audit event (numeric IDs only) shares its transaction.
func TestChangeEmailUpdatesSnapshotAndAuditsInOneTransaction(t *testing.T) {
	svc, mock := newProfileMock(t)
	now := time.Now()

	mock.ExpectBegin()
	mock.ExpectQuery(updateEmailSQL).
		WithArgs("new@example.com", 3, "admin@example.com", "old-hash", int64(4)).
		WillReturnRows(sqlmock.NewRows(staffColumns).AddRow(3, "Admin", "new@example.com", "old-hash", 4, now, now, nil))
	expectStaffAudit(mock, audit.StaffEmailChanged).WillReturnRows(auditRow("staff_email_changed"))
	mock.ExpectCommit()

	s, err := svc.ChangeEmail(context.Background(), snapshot, " New@Example.com ")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if s.Email != "new@example.com" || s.SessionVersion != 4 {
		t.Fatalf("unexpected staff %+v", s)
	}
}

func TestChangeEmailMapsUniqueViolationToConflictWithoutLeakingSQL(t *testing.T) {
	svc, mock := newProfileMock(t)

	mock.ExpectBegin()
	mock.ExpectQuery(updateEmailSQL).WillReturnError(&pq.Error{
		Code: "23505", Message: "duplicate key value violates unique constraint", Detail: "Key (email)=(taken@example.com) already exists.",
	})
	mock.ExpectRollback()

	_, err := svc.ChangeEmail(context.Background(), snapshot, "taken@example.com")
	if !errors.Is(err, ErrEmailTaken) {
		t.Fatalf("expected ErrEmailTaken, got %v", err)
	}
	if strings.Contains(err.Error(), "taken@example.com") || strings.Contains(err.Error(), "Key (") {
		t.Fatalf("error leaked SQL detail: %q", err)
	}
}

func TestChangeEmailRejectsStaleSnapshotWithoutAudit(t *testing.T) {
	svc, mock := newProfileMock(t)

	mock.ExpectBegin()
	mock.ExpectQuery(updateEmailSQL).WillReturnRows(sqlmock.NewRows(staffColumns))
	mock.ExpectRollback()

	if _, err := svc.ChangeEmail(context.Background(), snapshot, "new@example.com"); !errors.Is(err, ErrCredentialsChanged) {
		t.Fatalf("expected ErrCredentialsChanged, got %v", err)
	}
}

func TestChangeEmailRollsBackWhenAuditFails(t *testing.T) {
	svc, mock := newProfileMock(t)
	now := time.Now()
	auditErr := errors.New("audit insert failed")

	mock.ExpectBegin()
	mock.ExpectQuery(updateEmailSQL).
		WillReturnRows(sqlmock.NewRows(staffColumns).AddRow(3, "Admin", "new@example.com", "old-hash", 4, now, now, nil))
	expectStaffAudit(mock, audit.StaffEmailChanged).WillReturnError(auditErr)
	mock.ExpectRollback()

	s, err := svc.ChangeEmail(context.Background(), snapshot, "new@example.com")
	if !errors.Is(err, auditErr) || s != nil {
		t.Fatalf("expected the audit error and no staff, got %+v, %v", s, err)
	}
}

func TestProfileChangesFailClosedWithoutAuditLogger(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	svc := NewService(db)

	if _, err := svc.ChangeEmail(context.Background(), snapshot, "new@example.com"); err == nil {
		t.Fatal("expected an error without an audit logger")
	}
	if _, err := svc.ChangePassword(context.Background(), snapshot, "new-hash"); err == nil {
		t.Fatal("expected an error without an audit logger")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("no SQL may run without an audit logger: %v", err)
	}
}

func TestChangePasswordBumpsSessionVersionAndAuditsInOneTransaction(t *testing.T) {
	svc, mock := newProfileMock(t)
	now := time.Now()

	mock.ExpectBegin()
	mock.ExpectQuery(updatePasswordSQL).
		WithArgs("new-hash", 3, "old-hash", int64(4)).
		WillReturnRows(sqlmock.NewRows(staffColumns).AddRow(3, "Admin", "admin@example.com", "new-hash", 5, now, now, nil))
	expectStaffAudit(mock, audit.StaffPasswordChanged).WillReturnRows(auditRow("staff_password_changed"))
	mock.ExpectCommit()

	s, err := svc.ChangePassword(context.Background(), snapshot, "new-hash")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if s.SessionVersion != 5 || s.Password != "new-hash" {
		t.Fatalf("unexpected staff %+v", s)
	}
}

func TestChangePasswordRejectsStaleSnapshot(t *testing.T) {
	svc, mock := newProfileMock(t)

	mock.ExpectBegin()
	mock.ExpectQuery(updatePasswordSQL).WillReturnRows(sqlmock.NewRows(staffColumns))
	mock.ExpectRollback()

	if _, err := svc.ChangePassword(context.Background(), snapshot, "new-hash"); !errors.Is(err, ErrCredentialsChanged) {
		t.Fatalf("expected ErrCredentialsChanged, got %v", err)
	}
}

func TestChangePasswordRollsBackWhenAuditFails(t *testing.T) {
	svc, mock := newProfileMock(t)
	now := time.Now()
	auditErr := errors.New("audit insert failed")

	mock.ExpectBegin()
	mock.ExpectQuery(updatePasswordSQL).
		WillReturnRows(sqlmock.NewRows(staffColumns).AddRow(3, "Admin", "admin@example.com", "new-hash", 5, now, now, nil))
	expectStaffAudit(mock, audit.StaffPasswordChanged).WillReturnError(auditErr)
	mock.ExpectRollback()

	s, err := svc.ChangePassword(context.Background(), snapshot, "new-hash")
	if !errors.Is(err, auditErr) || s != nil {
		t.Fatalf("expected the audit error and no staff, got %+v, %v", s, err)
	}
}

func TestChangePasswordHidesDatabaseErrorDetail(t *testing.T) {
	svc, mock := newProfileMock(t)

	mock.ExpectBegin()
	mock.ExpectQuery(updatePasswordSQL).WillReturnError(&pq.Error{Code: "22001", Message: `value too long: "new-hash"`})
	mock.ExpectRollback()

	_, err := svc.ChangePassword(context.Background(), snapshot, "new-hash")
	if err == nil || strings.Contains(err.Error(), "new-hash") {
		t.Fatalf("expected a sanitized error, got %v", err)
	}
	if !strings.Contains(err.Error(), "22001") {
		t.Fatalf("expected the SQLSTATE to remain for diagnosis, got %v", err)
	}
}

func TestIsValidEmail(t *testing.T) {
	for _, ok := range []string{"admin@example.com", "first.last+tag@sub.example.cz"} {
		if !IsValidEmail(ok) {
			t.Errorf("expected %q to be valid", ok)
		}
	}
	for _, bad := range []string{"", "admin", "admin@", "@example.com", "a b@example.com", "admin@example", strings.Repeat("a", 250) + "@example.com"} {
		if IsValidEmail(bad) {
			t.Errorf("expected %q to be invalid", bad)
		}
	}
}
