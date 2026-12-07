package dbmigrate

import (
	"slices"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/golang-migrate/migrate/v4/database"
	"github.com/golang-migrate/migrate/v4/database/postgres"
	"github.com/lib/pq"
)

// These tests run the real migrate engine and the real postgres driver
// against sqlmock, asserting the exact statement order on the driver's single
// connection: the advisory lock wraps every version update and every
// migration, and the clean version is committed before it is logged.

var twoMigrations = map[string]string{
	"000001_a.up.sql":   "CREATE TABLE a (id int);",
	"000001_a.down.sql": "DROP TABLE a;",
	"000002_b.up.sql":   "CREATE TABLE b (id int);",
	"000002_b.down.sql": "DROP TABLE b;",
}

const (
	lockSQL     = `SELECT pg_advisory_lock($1)`
	unlockSQL   = `SELECT pg_advisory_unlock($1)`
	tableSQL    = `SELECT COUNT(1) FROM information_schema.tables WHERE table_schema = $1 AND table_name = $2 LIMIT 1`
	versionSQL  = `SELECT version, dirty FROM "public"."schema_migrations" LIMIT 1`
	truncateSQL = `TRUNCATE "public"."schema_migrations"`
	insertSQL   = `INSERT INTO "public"."schema_migrations" (version, dirty) VALUES ($1, $2)`
)

func newPostgresRun(t *testing.T) (*testRun, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatal(err)
	}

	// WithInstance checks/creates the metadata table under its own
	// lock/unlock, before migrate's own lock.
	id := lockID(t)
	mock.ExpectExec(lockSQL).WithArgs(id).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(tableSQL).WithArgs("public", "schema_migrations").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectExec(unlockSQL).WithArgs(id).WillReturnResult(sqlmock.NewResult(0, 0))

	tr := newTestRun(nil)
	tr.runner.newSource = mapSource(twoMigrations)
	tr.runner.openDatabase = func() (database.Driver, error) {
		return postgres.WithInstance(db, &postgres.Config{DatabaseName: "/persefona", SchemaName: "public"})
	}
	t.Cleanup(func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unmet sqlmock expectations: %v", err)
		}
	})
	return tr, mock
}

func expectSetVersion(mock sqlmock.Sqlmock, version int64, dirty bool) {
	mock.ExpectBegin()
	mock.ExpectExec(truncateSQL).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(insertSQL).WithArgs(version, dirty).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
}

// lockID mirrors postgres.Open, which passes the URL path ("/persefona") as
// the database name; the name is part of the advisory lock ID, so the API
// command and the migrate CLI serialize on the same lock.
func lockID(t *testing.T) string {
	t.Helper()
	id, err := database.GenerateAdvisoryLockId("/persefona", "public", "schema_migrations")
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestPostgresDriverAppliesMigrationsInsideAdvisoryLock(t *testing.T) {
	tr, mock := newPostgresRun(t)
	id := lockID(t)

	mock.ExpectExec(lockSQL).WithArgs(id).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(versionSQL).WillReturnRows(sqlmock.NewRows([]string{"version", "dirty"}))
	expectSetVersion(mock, 1, true)
	mock.ExpectExec(twoMigrations["000001_a.up.sql"]).WillReturnResult(sqlmock.NewResult(0, 0))
	expectSetVersion(mock, 1, false)
	expectSetVersion(mock, 2, true)
	mock.ExpectExec(twoMigrations["000002_b.up.sql"]).WillReturnResult(sqlmock.NewResult(0, 0))
	expectSetVersion(mock, 2, false)
	mock.ExpectExec(unlockSQL).WithArgs(id).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectClose()

	if err := tr.runner.run(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	logs := tr.logs.String()
	if got := appliedVersions(t, logs); !slices.Equal(got, []string{"1", "2"}) {
		t.Fatalf("applied versions = %v, want [1 2]; logs:\n%s", got, logs)
	}
	assertNoLeak(t, logs, "CREATE TABLE", "schema_migrations", "pg_advisory")
}

func TestPostgresDriverFailedMigrationUnlocksAndKeepsDirtyMark(t *testing.T) {
	tr, mock := newPostgresRun(t)
	id := lockID(t)

	mock.ExpectExec(lockSQL).WithArgs(id).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(versionSQL).WillReturnRows(sqlmock.NewRows([]string{"version", "dirty"}).AddRow(int64(1), false))
	expectSetVersion(mock, 2, true)
	mock.ExpectExec(twoMigrations["000002_b.up.sql"]).WillReturnError(&pq.Error{
		Code:     "42P07",
		Message:  `relation "b" already exists`,
		Position: "14",
	})
	mock.ExpectExec(unlockSQL).WithArgs(id).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectClose()

	if err := tr.runner.run(); err == nil {
		t.Fatal("expected migration failure")
	}
	logs := tr.logs.String()
	if got := appliedVersions(t, logs); len(got) != 0 {
		t.Fatalf("failed migration must not be logged as applied: %v", got)
	}
	failed := logLines(logs, "migration failed")
	if len(failed) != 1 {
		t.Fatalf("expected one failure line; logs:\n%s", logs)
	}
	for _, want := range []string{"kind=migration_failed", "version=2", "dirty_version=2", "sqlstate=42P07", "condition=duplicate_table"} {
		if !strings.Contains(failed[0], want) {
			t.Fatalf("failure line missing %q: %s", want, failed[0])
		}
	}
	assertNoLeak(t, logs, "CREATE TABLE", `relation \"b\"`, "already exists")
}

func TestPostgresDriverRefusesDirtyDatabase(t *testing.T) {
	tr, mock := newPostgresRun(t)
	id := lockID(t)

	mock.ExpectExec(lockSQL).WithArgs(id).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(versionSQL).WillReturnRows(sqlmock.NewRows([]string{"version", "dirty"}).AddRow(int64(2), true))
	mock.ExpectExec(unlockSQL).WithArgs(id).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectClose()

	if err := tr.runner.run(); err == nil {
		t.Fatal("expected dirty failure")
	}
	failed := logLines(tr.logs.String(), "migration failed")
	if len(failed) != 1 || !strings.Contains(failed[0], "kind=dirty") || !strings.Contains(failed[0], "version=2") {
		t.Fatalf("expected kind=dirty version=2; logs:\n%s", tr.logs.String())
	}
}
