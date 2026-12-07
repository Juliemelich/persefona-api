package dbmigrate

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/golang-migrate/migrate/v4/database"
)

// fakeState is an in-memory schema_migrations row shared by fake drivers.
// Its lock channel stands in for the PostgreSQL session advisory lock so
// concurrent runs can be observed serializing; it is test-only.
type fakeState struct {
	mu      sync.Mutex
	version int
	dirty   bool
	events  []string
	lock    chan struct{}
}

func newFakeState(version int, dirty bool) *fakeState {
	return &fakeState{version: version, dirty: dirty, lock: make(chan struct{}, 1)}
}

func (s *fakeState) record(format string, args ...any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, fmt.Sprintf(format, args...))
}

func (s *fakeState) Events() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.events...)
}

// fakeDriver implements database.Driver against fakeState. Hooks inject
// failures or blocking for a single call.
type fakeDriver struct {
	state *fakeState
	name  string

	runErr        func(body string) error
	setVersionErr func(version int, dirty bool) error
	lockBlock     chan struct{} // when set, Lock waits on it instead of state.lock
	closeBlock    chan struct{} // when set, Close waits on it
}

var _ database.Driver = (*fakeDriver)(nil)

func (d *fakeDriver) prefix() string {
	if d.name == "" {
		return ""
	}
	return d.name + ":"
}

func (d *fakeDriver) Open(string) (database.Driver, error) {
	return nil, errors.New("fake driver cannot be opened by URL")
}

func (d *fakeDriver) Close() error {
	if d.closeBlock != nil {
		<-d.closeBlock
	}
	d.state.record("%sclose", d.prefix())
	return nil
}

func (d *fakeDriver) Lock() error {
	if d.lockBlock != nil {
		<-d.lockBlock
		return errors.New("lock released by test cleanup")
	}
	d.state.lock <- struct{}{}
	d.state.record("%slock", d.prefix())
	return nil
}

func (d *fakeDriver) Unlock() error {
	d.state.record("%sunlock", d.prefix())
	<-d.state.lock
	return nil
}

func (d *fakeDriver) Run(migration io.Reader) error {
	b, err := io.ReadAll(migration)
	if err != nil {
		return err
	}
	body := strings.TrimSpace(string(b))
	if d.runErr != nil {
		if err := d.runErr(body); err != nil {
			d.state.record("%srun-failed %s", d.prefix(), body)
			return err
		}
	}
	d.state.record("%srun %s", d.prefix(), body)
	return nil
}

func (d *fakeDriver) SetVersion(version int, dirty bool) error {
	if d.setVersionErr != nil {
		if err := d.setVersionErr(version, dirty); err != nil {
			d.state.record("%sset-version-failed %d %t", d.prefix(), version, dirty)
			return err
		}
	}
	d.state.mu.Lock()
	d.state.version, d.state.dirty = version, dirty
	d.state.mu.Unlock()
	d.state.record("%sset-version %d %t", d.prefix(), version, dirty)
	return nil
}

func (d *fakeDriver) Version() (int, bool, error) {
	d.state.mu.Lock()
	version, dirty := d.state.version, d.state.dirty
	d.state.mu.Unlock()
	d.state.record("%sversion %d %t", d.prefix(), version, dirty)
	return version, dirty, nil
}

func (d *fakeDriver) Drop() error {
	return errors.New("drop is never used by the migrate command")
}
