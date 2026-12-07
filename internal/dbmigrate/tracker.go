package dbmigrate

import (
	"log/slog"

	"github.com/golang-migrate/migrate/v4/database"
)

// versionTracker decorates the postgres driver to observe migration progress
// without changing it. For each migration, migrate (v4.20.1) calls, under the
// advisory lock: SetVersion(v, true), Run(sql), SetVersion(v, false). Only a
// successful clean SetVersion means version v is applied and recorded, so it
// is the only place an applied version is logged. Dirty marks, SQL and SQL
// failures are never logged here.
//
// migrate calls Version and SetVersion from the goroutine running Up, and the
// tracker is read only after Up returns, so no locking is needed.
type versionTracker struct {
	database.Driver
	logger *slog.Logger

	// current is the clean version last read or written; NilVersion if none.
	current      int
	versionKnown bool

	// attempted is the version of the most recent dirty-mark attempt.
	attempted    int
	attempting   bool
	dirtyVersion int
	dirtyMarked  bool

	applied int
}

func newVersionTracker(drv database.Driver, logger *slog.Logger) *versionTracker {
	return &versionTracker{Driver: drv, logger: logger, current: database.NilVersion}
}

func (t *versionTracker) Version() (int, bool, error) {
	version, dirty, err := t.Driver.Version()
	if err == nil {
		t.current, t.versionKnown = version, true
	}
	return version, dirty, err
}

func (t *versionTracker) SetVersion(version int, dirty bool) error {
	if dirty {
		t.attempted, t.attempting = version, true
	}
	if err := t.Driver.SetVersion(version, dirty); err != nil {
		return err
	}
	if dirty {
		t.dirtyVersion, t.dirtyMarked = version, true
		return nil
	}

	t.dirtyMarked, t.attempting = false, false
	t.current = version
	t.applied++
	t.logger.Info("applied migration", slog.Int("version", version))
	return nil
}
