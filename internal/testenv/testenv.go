// Package testenv connects integration tests to the services set aside for
// them, so that no test can read or write development data. Only tests import
// it. See "Integration tests" in README.md.
package testenv

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	vk "github.com/valkey-io/valkey-go"

	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/dbmigrate"
)

const (
	postgresEnv = "TEST_DB_CONNECTION_STRING"
	valkeyEnv   = "TEST_VALKEY_ADDRESS"

	// valkeyDB is the Valkey logical database of the tests. The API always
	// uses the default one, 0.
	valkeyDB = 1

	// lockKey is an arbitrary advisory lock ID, scoped to the test database.
	lockKey     = 7_016_002
	lockTimeout = 3 * time.Minute
)

var (
	errNotTestDatabase = errors.New("integration tests refuse a database whose name does not end with _test")
	errNotLocalValkey  = errors.New("integration tests refuse a Valkey that is not local")

	migrateOnce sync.Once
	errMigrate  error
)

// Postgres opens the migrated test database. go test runs packages in
// parallel and some tests commit, so each test holds the database exclusively
// until it ends; call Postgres at most once per test.
func Postgres(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv(postgresEnv)
	if dsn == "" {
		t.Fatalf("%s is not set, run make test-integration", postgresEnv)
	}
	if err := requireTestDSN(dsn); err != nil {
		t.Fatal(err)
	}
	db, err := database.OpenLocalDB(dsn, os.LookupEnv)
	if err != nil {
		t.Fatalf("open the test database (create it with make test-db): %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	ctx, cancel := context.WithTimeout(context.Background(), lockTimeout)
	defer cancel()

	// The connection string was checked above; the server has the last word.
	var name string
	if err := db.QueryRowContext(ctx, `SELECT current_database()`).Scan(&name); err != nil {
		t.Fatalf("read the database name: %v", err)
	}
	if err := requireTestName(name); err != nil {
		t.Fatal(err)
	}

	lock, err := db.Conn(ctx)
	if err != nil {
		t.Fatalf("open the lock connection: %v", err)
	}
	// Runs before db.Close, which then ends the session and frees the lock.
	t.Cleanup(func() { _ = lock.Close() })
	if _, err := lock.ExecContext(ctx, `SELECT pg_advisory_lock($1)`, lockKey); err != nil {
		t.Fatalf("lock the test database: %v", err)
	}

	migrateOnce.Do(func() { errMigrate = dbmigrate.Run(dsn, slog.New(slog.DiscardHandler)) })
	if errMigrate != nil {
		t.Fatalf("migrate the test database: %v", errMigrate)
	}
	return db
}

// Valkey connects to the logical database of the tests on the local Valkey.
func Valkey(t *testing.T) vk.Client {
	t.Helper()
	addr := os.Getenv(valkeyEnv)
	if addr == "" {
		t.Fatalf("%s is not set, run make test-integration", valkeyEnv)
	}
	if err := requireLocalValkey(addr); err != nil {
		t.Fatal(err)
	}
	client, err := vk.NewClient(vk.ClientOption{InitAddress: []string{addr}, SelectDB: valkeyDB})
	if err != nil {
		t.Fatalf("valkey: %v", err)
	}
	t.Cleanup(client.Close)
	return client
}

// requireTestDSN checks the database name before anything connects. lib/pq
// lets a dbname parameter override the path, so both must name a test database.
func requireTestDSN(dsn string) error {
	u, err := url.Parse(dsn)
	if err != nil {
		return errNotTestDatabase // the parse error would contain the DSN
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return errNotTestDatabase
	}
	for _, name := range append(query["dbname"], strings.TrimPrefix(u.Path, "/")) {
		if err := requireTestName(name); err != nil {
			return err
		}
	}
	return nil
}

func requireTestName(name string) error {
	if !strings.HasSuffix(name, "_test") {
		return errNotTestDatabase
	}
	return nil
}

func requireLocalValkey(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return errNotLocalValkey
	}
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return errNotLocalValkey
	}
	return nil
}
