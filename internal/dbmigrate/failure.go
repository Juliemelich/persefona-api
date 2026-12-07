package dbmigrate

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"strings"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database"
	"github.com/lib/pq"
)

// Failure kinds, logged as kind=... .
const (
	kindInvalidConnectionString = "invalid_connection_string"
	kindConnectFailed           = "connect_failed"
	kindLockTimeout             = "lock_timeout"
	kindDirty                   = "dirty"
	kindUnknownVersion          = "unknown_version"
	kindMigrationFailed         = "migration_failed"
	kindDatabaseError           = "database_error"
	kindSourceError             = "source_error"
)

// Phases, logged as phase=... .
const (
	phaseConfig  = "config"
	phaseSource  = "source"
	phaseConnect = "connect"
	phaseMigrate = "migrate"
)

const recoveryHint = "manual recovery required; see README, Dirty database recovery"

// failure is the only error the package returns. Its message and log
// attributes are built from an allowlist (kind, phase, versions, SQLSTATE and
// Go error types) and never from error text, which can contain the DSN, host
// names, SQL or row values.
type failure struct {
	attrs []slog.Attr
}

func (f *failure) Error() string {
	parts := make([]string, 0, len(f.attrs))
	for _, a := range f.attrs {
		parts = append(parts, a.String())
	}
	return "database migration failed: " + strings.Join(parts, " ")
}

func newFailure(kind, phase string, attrs ...slog.Attr) *failure {
	return &failure{attrs: append([]slog.Attr{slog.String("kind", kind), slog.String("phase", phase)}, attrs...)}
}

// classify maps an error from opening the database (tracker == nil) or from
// migrate.Up to a safe failure.
func classify(phase string, err error, tracker *versionTracker) *failure {
	var dirty migrate.ErrDirty
	switch {
	case errors.Is(err, migrate.ErrLockTimeout):
		return newFailure(kindLockTimeout, phase)

	case errors.As(err, &dirty):
		return newFailure(kindDirty, phase, slog.Int("version", dirty.Version), slog.String("recovery", recoveryHint))

	case tracker != nil && tracker.dirtyMarked:
		// This run marked the version dirty and never committed the clean
		// mark: the SQL failed, or it ran and recording success failed.
		attrs := []slog.Attr{
			slog.Int("version", tracker.dirtyVersion),
			slog.Int("dirty_version", tracker.dirtyVersion),
		}
		attrs = append(attrs, errorDetails(err)...)
		attrs = append(attrs, slog.String("recovery", recoveryHint))
		return newFailure(kindMigrationFailed, phase, attrs...)

	case tracker != nil && tracker.versionKnown && tracker.current >= 0 && errors.Is(err, os.ErrNotExist):
		// The database is at a version this binary does not embed, e.g. an
		// older build deployed after a newer migration was applied.
		return newFailure(kindUnknownVersion, phase, slog.Int("version", tracker.current))
	}

	var attrs []slog.Attr
	if tracker != nil && tracker.attempting {
		attrs = append(attrs, slog.Int("version", tracker.attempted))
	}
	attrs = append(attrs, errorDetails(err)...)
	if phase == phaseConnect {
		return newFailure(kindConnectFailed, phase, attrs...)
	}
	return newFailure(kindDatabaseError, phase, attrs...)
}

// errorDetails returns PostgreSQL SQLSTATE diagnostics when the error carries
// a server error, and otherwise only Go error types. pq.Error messages,
// details and hints are omitted because they can contain identifiers and row
// values.
func errorDetails(err error) []slog.Attr {
	if pqErr, ok := findInChain[*pq.Error](err); ok {
		return []slog.Attr{
			slog.String("sqlstate", string(pqErr.Code)),
			slog.String("condition", pqErr.Code.Name()),
		}
	}
	attrs := []slog.Attr{slog.String("error_type", fmt.Sprintf("%T", innermost(err)))}
	if netErr, ok := findInChain[net.Error](err); ok && netErr.Timeout() {
		attrs = append(attrs, slog.Bool("timeout", true))
	}
	return attrs
}

// findInChain is errors.As that also descends into database.Error.OrigErr,
// because database.Error (returned by value and by pointer) has no Unwrap.
func findInChain[T error](err error) (T, bool) {
	var target T
	if err == nil {
		return target, false
	}
	if errors.As(err, &target) {
		return target, true
	}
	var dbErr database.Error
	if errors.As(err, &dbErr) {
		return findInChain[T](dbErr.OrigErr)
	}
	var dbErrPtr *database.Error
	if errors.As(err, &dbErrPtr) && dbErrPtr != nil {
		return findInChain[T](dbErrPtr.OrigErr)
	}
	return target, false
}

// innermost follows single-error Unwrap chains and database.Error.OrigErr to
// the root cause, so error_type names the cause rather than a wrapper.
func innermost(err error) error {
	for {
		var next error
		switch e := err.(type) {
		case database.Error:
			next = e.OrigErr
		case *database.Error:
			if e != nil {
				next = e.OrigErr
			}
		default:
			next = errors.Unwrap(err)
		}
		if next == nil {
			return err
		}
		err = next
	}
}
