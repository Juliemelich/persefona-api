// Package dbmigrate applies the embedded SQL migrations for the production
// "api migrate" pre-deploy command, using golang-migrate's postgres driver
// and its native session advisory lock.
package dbmigrate

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database"
	_ "github.com/golang-migrate/migrate/v4/database/postgres" // registers postgres:// and postgresql://
	"github.com/golang-migrate/migrate/v4/source"
	"github.com/golang-migrate/migrate/v4/source/iofs"

	"github.com/Juliemelich/persefona-api/migrations"
)

// closeTimeout bounds Close. After a lock timeout, migrate's Lock goroutine
// is still blocked in pg_advisory_lock on the driver's connection, and
// sql.Conn.Close waits for in-flight calls; exiting the process closes the
// socket and PostgreSQL releases session advisory locks with the session.
const closeTimeout = 5 * time.Second

type runner struct {
	logger       *slog.Logger
	newSource    func() (source.Driver, error)
	openDatabase func() (database.Driver, error)
	lockTimeout  time.Duration
	closeTimeout time.Duration
}

// Run applies every pending up migration embedded in the binary to the
// database at dsn and logs the outcome. The returned error never contains
// the DSN, SQL or server messages; it has already been logged.
//
// Lock behavior (golang-migrate v4.20.1 postgres driver): opening the driver
// takes the advisory lock separately to check/create schema_migrations and
// waits for it without a timeout. Up then takes the same lock, bounded by
// migrate.DefaultLockTimeout, and holds it for the whole run.
func Run(dsn string, logger *slog.Logger) error {
	r := runner{
		logger:    logger,
		newSource: func() (source.Driver, error) { return iofs.New(migrations.FS, ".") },
		// database.Open is what the migrate CLI uses: the same URL options and
		// the same advisory lock ID (derived from the URL path), so this
		// command and local "migrate up" runs serialize on one lock.
		openDatabase: func() (database.Driver, error) { return database.Open(dsn) },
		lockTimeout:  migrate.DefaultLockTimeout,
		closeTimeout: closeTimeout,
	}
	if !isPostgresURL(dsn) {
		return r.fail(newFailure(kindInvalidConnectionString, phaseConfig))
	}
	return r.run()
}

// isPostgresURL accepts only URLs the registered postgres driver can open.
// The libpq key=value form is not supported by golang-migrate.
func isPostgresURL(dsn string) bool {
	if strings.TrimSpace(dsn) == "" {
		return false
	}
	u, err := url.Parse(dsn)
	if err != nil || u.Opaque != "" {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	return scheme == "postgres" || scheme == "postgresql"
}

func (r runner) run() error {
	src, err := r.newSource()
	if err != nil {
		return r.fail(newFailure(kindSourceError, phaseSource))
	}

	drv, err := r.openDatabase()
	if err != nil {
		_ = src.Close()
		return r.fail(classify(phaseConnect, err, nil))
	}

	tracker := newVersionTracker(drv, r.logger)
	m, err := migrate.NewWithInstance("iofs", src, "postgres", tracker)
	if err != nil {
		_ = src.Close()
		_ = drv.Close()
		return r.fail(classify(phaseConnect, err, nil))
	}
	m.LockTimeout = r.lockTimeout
	// m.Log stays nil: migrate's log lines include buffering and read steps,
	// not only completed migrations, and its errors carry SQL text.

	err = m.Up()
	r.close(m)

	switch err {
	case nil:
		r.logger.Info("migrations completed", slog.Int("applied", tracker.applied), slog.Int("version", tracker.current))
		return nil
	// Compared directly: a failed unlock is joined to ErrNoChange and must
	// not be reported as success.
	case migrate.ErrNoChange:
		r.logger.Info("no migrations to apply", slog.Int("version", tracker.current))
		return nil
	default:
		return r.fail(classify(phaseMigrate, err, tracker))
	}
}

func (r runner) fail(f *failure) error {
	r.logger.LogAttrs(context.Background(), slog.LevelError, "migration failed", f.attrs...)
	return f
}

// close closes the source and the driver (connection and pool), waiting at
// most closeTimeout.
func (r runner) close(m *migrate.Migrate) {
	done := make(chan error, 1)
	go func() {
		srcErr, dbErr := m.Close()
		done <- errors.Join(srcErr, dbErr)
	}()

	select {
	case err := <-done:
		if err != nil {
			r.logger.Warn("could not close migration resources cleanly")
		}
	case <-time.After(r.closeTimeout):
		r.logger.Warn("timed out closing migration resources", "detail", "exiting closes the database connection")
	}
}
