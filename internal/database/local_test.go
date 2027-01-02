package database

import (
	"database/sql"
	"errors"
	"strings"
	"testing"
)

func localTestEnv(values map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) {
		value, ok := values[key]
		return value, ok
	}
}

func TestOpenLocalDBRejectsRemoteTargetsBeforeConnecting(t *testing.T) {
	localDSN := "postgres://user:secret@localhost:5434/persefona?sslmode=disable"
	cases := map[string]struct {
		dsn string
		env map[string]string
	}{
		"remote DSN host":     {"postgres://user:secret@db.example.com:5432/persefona", nil},
		"query host override": {localDSN + "&host=db.example.com", nil},
		"query hostaddr":      {localDSN + "&hostaddr=10.0.0.5", nil},
		"service query":       {localDSN + "&service=prod", nil},
		"PGHOSTADDR override": {localDSN, map[string]string{"PGHOSTADDR": "10.0.0.5"}},
		"PGSERVICE override":  {localDSN, map[string]string{"PGSERVICE": "prod"}},
		"non-URL DSN":         {"host=localhost port=5434 dbname=persefona", nil},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			connected := false
			connect := func(string) (*sql.DB, error) {
				connected = true
				return nil, nil
			}
			_, err := openLocalDB(tc.dsn, localTestEnv(tc.env), connect)
			if err == nil {
				t.Fatal("expected non-local target to be rejected")
			}
			if connected {
				t.Fatal("connector was called for a rejected target")
			}
			for _, secret := range []string{"secret", "db.example.com", "10.0.0.5", "prod"} {
				if strings.Contains(err.Error(), secret) {
					t.Fatalf("error leaked connection details: %q", err)
				}
			}
		})
	}
}

func TestOpenLocalDBConnectsOnlyAfterLocalTargetValidation(t *testing.T) {
	want := &sql.DB{}
	var gotDSN string
	connected := false
	connect := func(dsn string) (*sql.DB, error) {
		connected = true
		gotDSN = dsn
		return want, nil
	}

	dsn := "postgres://user:secret@[::1]:5434/persefona?sslmode=disable"
	got, err := openLocalDB(dsn, localTestEnv(map[string]string{"PGHOSTADDR": "127.0.0.1"}), connect)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !connected || got != want || gotDSN != dsn {
		t.Fatal("expected connector to receive the validated local DSN")
	}
}

func TestOpenLocalDBUsesGenericRefusalError(t *testing.T) {
	_, err := openLocalDB("postgres://user:secret@db.example.com:5432/persefona", localTestEnv(nil), func(string) (*sql.DB, error) {
		t.Fatal("connector must not run")
		return nil, nil
	})
	if !errors.Is(err, ErrNonLocalDatabase) {
		t.Fatalf("expected ErrNonLocalDatabase, got %v", err)
	}
}

func TestOpenSeedDBAllowsRemoteTargetsOnlyInStaging(t *testing.T) {
	// The driver refuses the sslmode before it connects, so nothing is reached.
	remote := "postgres://user:secret@db.example.com:5432/persefona?sslmode=unsupported"
	if _, err := OpenSeedDB(remote, false, localTestEnv(nil)); !errors.Is(err, ErrNonLocalDatabase) {
		t.Fatalf("expected ErrNonLocalDatabase outside staging, got %v", err)
	}
	_, err := OpenSeedDB(remote, true, localTestEnv(nil))
	if err == nil || errors.Is(err, ErrNonLocalDatabase) {
		t.Fatalf("expected only the connection to fail in staging, got %v", err)
	}
	if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "db.example.com") {
		t.Fatalf("error leaked connection details: %q", err)
	}
}
