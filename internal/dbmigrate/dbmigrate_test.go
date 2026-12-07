package dbmigrate

import (
	"bytes"
	"errors"
	"log/slog"
	"net"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/golang-migrate/migrate/v4/database"
	"github.com/golang-migrate/migrate/v4/source"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/lib/pq"
)

// threeMigrations is a minimal source; the bodies double as markers in the
// fake driver's event log.
var threeMigrations = map[string]string{
	"000001_a.up.sql":   "SQL-1",
	"000001_a.down.sql": "DOWN-1",
	"000002_b.up.sql":   "SQL-2",
	"000002_b.down.sql": "DOWN-2",
	"000003_c.up.sql":   "SQL-3",
	"000003_c.down.sql": "DOWN-3",
}

func mapSource(files map[string]string) func() (source.Driver, error) {
	return func() (source.Driver, error) {
		fsys := fstest.MapFS{}
		for name, body := range files {
			fsys[name] = &fstest.MapFile{Data: []byte(body)}
		}
		return iofs.New(fsys, ".")
	}
}

type testRun struct {
	logs   *bytes.Buffer
	runner runner
}

func newTestRun(drv database.Driver) *testRun {
	logs := &bytes.Buffer{}
	return &testRun{
		logs: logs,
		runner: runner{
			logger:       slog.New(slog.NewTextHandler(logs, nil)),
			newSource:    mapSource(threeMigrations),
			openDatabase: func() (database.Driver, error) { return drv, nil },
			lockTimeout:  time.Second,
			closeTimeout: time.Second,
		},
	}
}

// logLines returns the text log lines containing msg.
func logLines(logs string, msg string) []string {
	var out []string
	for line := range strings.SplitSeq(logs, "\n") {
		if strings.Contains(line, `msg="`+msg+`"`) {
			out = append(out, line)
		}
	}
	return out
}

func appliedVersions(t *testing.T, logs string) []string {
	t.Helper()
	var versions []string
	for _, line := range logLines(logs, "applied migration") {
		_, after, ok := strings.Cut(line, " version=")
		if !ok {
			t.Fatalf("applied migration line without version: %q", line)
		}
		versions = append(versions, strings.Fields(after)[0])
	}
	return versions
}

func assertNoLeak(t *testing.T, text string, secrets ...string) {
	t.Helper()
	for _, s := range secrets {
		if strings.Contains(text, s) {
			t.Fatalf("output leaked %q:\n%s", s, text)
		}
	}
}

func TestRunAppliesPendingMigrationsInsideTheLockAndLogsEachCleanVersion(t *testing.T) {
	state := newFakeState(database.NilVersion, false)
	tr := newTestRun(&fakeDriver{state: state})

	if err := tr.runner.run(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	logs := tr.logs.String()
	if got := appliedVersions(t, logs); !slices.Equal(got, []string{"1", "2", "3"}) {
		t.Fatalf("applied versions = %v, want [1 2 3]; logs:\n%s", got, logs)
	}
	done := logLines(logs, "migrations completed")
	if len(done) != 1 || !strings.Contains(done[0], "applied=3") || !strings.Contains(done[0], "version=3") {
		t.Fatalf("expected one completion line with applied=3 version=3; logs:\n%s", logs)
	}
	if len(logLines(logs, "no migrations to apply")) != 0 {
		t.Fatalf("completion must be distinct from no-change; logs:\n%s", logs)
	}
	assertNoLeak(t, logs, "SQL-1", "SQL-2", "SQL-3")

	want := []string{
		"lock",
		"version -1 false",
		"set-version 1 true", "run SQL-1", "set-version 1 false",
		"set-version 2 true", "run SQL-2", "set-version 2 false",
		"set-version 3 true", "run SQL-3", "set-version 3 false",
		"unlock",
		"close",
	}
	if got := state.Events(); !slices.Equal(got, want) {
		t.Fatalf("driver calls =\n%v\nwant\n%v", got, want)
	}
}

func TestRunReportsNoChangeDistinctly(t *testing.T) {
	state := newFakeState(3, false)
	tr := newTestRun(&fakeDriver{state: state})

	if err := tr.runner.run(); err != nil {
		t.Fatalf("no change must succeed, got %v", err)
	}

	logs := tr.logs.String()
	lines := logLines(logs, "no migrations to apply")
	if len(lines) != 1 || !strings.Contains(lines[0], "version=3") {
		t.Fatalf("expected one no-change line with version=3; logs:\n%s", logs)
	}
	if len(logLines(logs, "migrations completed")) != 0 || len(appliedVersions(t, logs)) != 0 {
		t.Fatalf("no-change must not log completion or applied versions; logs:\n%s", logs)
	}
	if got, want := state.Events(), []string{"lock", "version 3 false", "unlock", "close"}; !slices.Equal(got, want) {
		t.Fatalf("driver calls = %v, want %v", got, want)
	}
}

func TestRunFailedMigrationIsNotLoggedAsAppliedAndReportsSafeDiagnostics(t *testing.T) {
	state := newFakeState(database.NilVersion, false)
	drv := &fakeDriver{state: state, runErr: func(body string) error {
		if body != "SQL-2" {
			return nil
		}
		// Shaped like the postgres driver's runStatement error.
		return database.Error{
			OrigErr: &pq.Error{
				Code:    "42P07",
				Message: `relation "secret_table" already exists`,
				Detail:  "secret-detail",
			},
			Err:   `migration failed: relation "secret_table" already exists`,
			Query: []byte("CREATE TABLE secret_table (password text)"),
		}
	}}
	tr := newTestRun(drv)

	err := tr.runner.run()
	if err == nil {
		t.Fatal("expected migration failure")
	}

	logs := tr.logs.String()
	if got := appliedVersions(t, logs); !slices.Equal(got, []string{"1"}) {
		t.Fatalf("applied versions = %v, want [1]; logs:\n%s", got, logs)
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
	if len(logLines(logs, "migrations completed")) != 0 {
		t.Fatalf("failure must not log completion; logs:\n%s", logs)
	}
	assertNoLeak(t, logs+err.Error(), "secret_table", "secret-detail", "CREATE TABLE", "password", "SQL-2")

	if got := state.Events(); !slices.Contains(got, "unlock") || slices.Contains(got, "set-version 2 false") {
		t.Fatalf("expected unlock and no clean mark for version 2: %v", got)
	}
}

func TestRunDoesNotLogVersionWhoseCleanMarkFailed(t *testing.T) {
	state := newFakeState(database.NilVersion, false)
	drv := &fakeDriver{state: state, setVersionErr: func(version int, dirty bool) error {
		if version == 2 && !dirty {
			return &database.Error{OrigErr: errors.New("conn reset"), Err: "transaction commit failed"}
		}
		return nil
	}}
	tr := newTestRun(drv)

	if err := tr.runner.run(); err == nil {
		t.Fatal("expected failure")
	}

	logs := tr.logs.String()
	if got := appliedVersions(t, logs); !slices.Equal(got, []string{"1"}) {
		t.Fatalf("applied versions = %v, want [1]; logs:\n%s", got, logs)
	}
	failed := logLines(logs, "migration failed")
	if len(failed) != 1 || !strings.Contains(failed[0], "dirty_version=2") {
		t.Fatalf("expected failure with dirty_version=2; logs:\n%s", logs)
	}
	assertNoLeak(t, logs, "conn reset")
}

func TestRunRefusesDirtyDatabaseWithVersionAndRunsNoSQL(t *testing.T) {
	state := newFakeState(2, true)
	tr := newTestRun(&fakeDriver{state: state})

	if err := tr.runner.run(); err == nil {
		t.Fatal("expected dirty database to fail")
	}

	logs := tr.logs.String()
	failed := logLines(logs, "migration failed")
	if len(failed) != 1 || !strings.Contains(failed[0], "kind=dirty") || !strings.Contains(failed[0], "version=2") {
		t.Fatalf("expected kind=dirty version=2; logs:\n%s", logs)
	}
	if len(appliedVersions(t, logs)) != 0 {
		t.Fatalf("dirty database must not log applied versions; logs:\n%s", logs)
	}
	if got, want := state.Events(), []string{"lock", "version 2 true", "unlock", "close"}; !slices.Equal(got, want) {
		t.Fatalf("driver calls = %v, want %v", got, want)
	}
}

func TestRunReportsDatabaseVersionMissingFromBinary(t *testing.T) {
	state := newFakeState(9, false)
	tr := newTestRun(&fakeDriver{state: state})

	if err := tr.runner.run(); err == nil {
		t.Fatal("expected failure for unknown database version")
	}
	failed := logLines(tr.logs.String(), "migration failed")
	if len(failed) != 1 || !strings.Contains(failed[0], "kind=unknown_version") || !strings.Contains(failed[0], "version=9") {
		t.Fatalf("expected kind=unknown_version version=9; logs:\n%s", tr.logs.String())
	}
	if slices.ContainsFunc(state.Events(), func(e string) bool { return strings.HasPrefix(e, "set-version") }) {
		t.Fatalf("no version may be written: %v", state.Events())
	}
}

func TestRunLockTimeoutIsDistinctAndCloseIsBounded(t *testing.T) {
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })

	state := newFakeState(database.NilVersion, false)
	// Like postgres.Close on a *sql.Conn with a pending pg_advisory_lock,
	// Close blocks until the lock call returns.
	tr := newTestRun(&fakeDriver{state: state, lockBlock: release, closeBlock: release})
	tr.runner.lockTimeout = 20 * time.Millisecond
	tr.runner.closeTimeout = 20 * time.Millisecond

	done := make(chan error, 1)
	go func() { done <- tr.runner.run() }()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected lock timeout error")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("run did not return after the lock timeout")
	}

	logs := tr.logs.String()
	failed := logLines(logs, "migration failed")
	if len(failed) != 1 || !strings.Contains(failed[0], "kind=lock_timeout") {
		t.Fatalf("expected kind=lock_timeout; logs:\n%s", logs)
	}
	if len(logLines(logs, "timed out closing migration resources")) != 1 {
		t.Fatalf("expected bounded close warning; logs:\n%s", logs)
	}
	if len(state.Events()) != 0 {
		t.Fatalf("nothing may run without the lock: %v", state.Events())
	}
}

func TestRunConnectionFailureDoesNotLeakConnectionDetails(t *testing.T) {
	const dsn = "postgres://admin:hunter2@db.internal.example:5432/persefona"
	cases := map[string]error{
		"url parse": &url.Error{Op: "parse", URL: dsn, Err: errors.New("invalid port")},
		"dial": &net.OpError{Op: "dial", Net: "tcp", Addr: &net.TCPAddr{IP: net.ParseIP("10.1.2.3"), Port: 5432},
			Err: errors.New("connect: connection refused db.internal.example")},
		"auth": &pq.Error{Code: "28P01", Message: `password authentication failed for user "admin"`},
	}
	for name, openErr := range cases {
		t.Run(name, func(t *testing.T) {
			tr := newTestRun(nil)
			tr.runner.openDatabase = func() (database.Driver, error) { return nil, openErr }

			err := tr.runner.run()
			if err == nil {
				t.Fatal("expected failure")
			}
			logs := tr.logs.String()
			failed := logLines(logs, "migration failed")
			if len(failed) != 1 || !strings.Contains(failed[0], "phase=connect") {
				t.Fatalf("expected phase=connect failure; logs:\n%s", logs)
			}
			assertNoLeak(t, logs+err.Error(), "hunter2", "db.internal.example", "10.1.2.3", "admin", dsn)
		})
	}
}

func TestRunAuthFailureIncludesOnlySQLState(t *testing.T) {
	tr := newTestRun(nil)
	tr.runner.openDatabase = func() (database.Driver, error) {
		return nil, &pq.Error{Code: "28P01", Message: "password authentication failed"}
	}
	_ = tr.runner.run()
	failed := logLines(tr.logs.String(), "migration failed")
	if len(failed) != 1 || !strings.Contains(failed[0], "sqlstate=28P01") || !strings.Contains(failed[0], "condition=invalid_password") {
		t.Fatalf("expected SQLSTATE diagnostics; logs:\n%s", tr.logs.String())
	}
}

func TestConcurrentRunsSerializeThroughTheDriverLock(t *testing.T) {
	state := newFakeState(database.NilVersion, false)
	var wg sync.WaitGroup
	runs := []*testRun{
		newTestRun(&fakeDriver{state: state, name: "a"}),
		newTestRun(&fakeDriver{state: state, name: "b"}),
	}
	errs := make([]error, len(runs))
	for i, tr := range runs {
		wg.Go(func() { errs[i] = tr.runner.run() })
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("run %d: %v", i, err)
		}
	}

	events := state.Events()
	executed := 0
	holder := ""
	for _, e := range events {
		name, call, _ := strings.Cut(e, ":")
		switch call {
		case "lock":
			if holder != "" {
				t.Fatalf("%s acquired the lock while %s held it: %v", name, holder, events)
			}
			holder = name
		case "unlock":
			holder = ""
		case "close":
		default:
			if holder != name {
				t.Fatalf("%s called %q without holding the lock: %v", name, call, events)
			}
			if strings.HasPrefix(call, "run ") {
				executed++
			}
		}
	}
	if executed != 3 {
		t.Fatalf("each migration must run exactly once, ran %d: %v", executed, events)
	}

	var applied, noChange int
	for _, tr := range runs {
		applied += len(logLines(tr.logs.String(), "migrations completed"))
		noChange += len(logLines(tr.logs.String(), "no migrations to apply"))
	}
	if applied != 1 || noChange != 1 {
		t.Fatalf("expected one applying run and one no-change run, got %d and %d", applied, noChange)
	}
}

func TestRunRejectsUnusableConnectionStringsWithoutEchoingThem(t *testing.T) {
	for _, dsn := range []string{
		"",
		"   ",
		"host=localhost user=admin password=hunter2",
		"mysql://admin:hunter2@db.internal.example/persefona",
		"postgres://admin:hunter2@db.internal.example:bad-port/persefona",
	} {
		t.Run(dsn, func(t *testing.T) {
			logs := &bytes.Buffer{}
			err := Run(dsn, slog.New(slog.NewTextHandler(logs, nil)))
			if err == nil {
				t.Fatal("expected rejection")
			}
			if !strings.Contains(logs.String(), "kind=invalid_connection_string") {
				t.Fatalf("expected invalid_connection_string; logs:\n%s", logs)
			}
			assertNoLeak(t, logs.String()+err.Error(), "hunter2", "db.internal.example", "admin", "bad-port")
		})
	}
}
