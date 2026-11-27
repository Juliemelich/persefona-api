package main

import (
	"database/sql"
	"errors"
	"strings"
	"testing"
)

const dsnSecret = "s3cr3t-pass"

func TestRequireLocalDSNAcceptsLoopback(t *testing.T) {
	cases := []string{
		"postgres://persefona:" + dsnSecret + "@localhost:5434/persefona?sslmode=disable",
		"postgres://persefona:" + dsnSecret + "@localhost/persefona",
		"postgresql://persefona:" + dsnSecret + "@LOCALHOST:5434/persefona",
		"postgres://persefona:" + dsnSecret + "@127.0.0.1:5434/persefona?sslmode=disable",
		"postgres://persefona:" + dsnSecret + "@[::1]:5434/persefona",
		"postgres://persefona:" + dsnSecret + "@[0:0:0:0:0:0:0:1]:5434/persefona",
		"postgres://persefona:" + dsnSecret + "@localhost:5434/persefona?host=127.0.0.1",
		"host=localhost port=5434 user=persefona password=" + dsnSecret + " dbname=persefona sslmode=disable",
		"host=127.0.0.1 port=5434 user=persefona password='" + dsnSecret + " x' dbname=persefona",
		"host=::1 port=5434 dbname=persefona",
		"host = localhost hostaddr=127.0.0.1 dbname=persefona",
		"host=localhost,127.0.0.1 dbname=persefona",
	}
	for _, dsn := range cases {
		if err := requireLocalDSN(dsn); err != nil {
			t.Errorf("expected loopback DSN to be accepted, got %v", err)
		}
	}
}

func TestRequireLocalDSNRejectsNonLoopback(t *testing.T) {
	cases := map[string]string{
		"remote url host":            "postgres://persefona:" + dsnSecret + "@db.example.com:5432/persefona",
		"remote ip":                  "postgres://persefona:" + dsnSecret + "@10.0.0.5:5432/persefona",
		"other 127/8 address":        "postgres://persefona:" + dsnSecret + "@127.0.0.2:5432/persefona",
		"ipv4-mapped ipv6":           "postgres://persefona:" + dsnSecret + "@[::ffff:127.0.0.1]:5432/persefona",
		"localhost lookalike":        "postgres://persefona:" + dsnSecret + "@localhost.example.com:5432/persefona",
		"userinfo trick":             "postgres://localhost:" + dsnSecret + "@db.example.com:5432/persefona",
		"missing url host":           "postgres://persefona:" + dsnSecret + "@/persefona",
		"query host override":        "postgres://persefona:" + dsnSecret + "@localhost:5434/persefona?host=db.example.com",
		"query hostaddr override":    "postgres://persefona:" + dsnSecret + "@localhost:5434/persefona?hostaddr=10.0.0.5",
		"query unix socket":          "postgres://persefona:" + dsnSecret + "@localhost:5434/persefona?host=/var/run/postgresql",
		"query service":              "postgres://persefona:" + dsnSecret + "@localhost:5434/persefona?service=prod",
		"multi host url":             "postgres://persefona:" + dsnSecret + "@localhost:5434,db.example.com:5432/persefona",
		"unsupported scheme":         "mysql://persefona:" + dsnSecret + "@localhost:5434/persefona",
		"remote key value":           "host=db.example.com port=5432 user=persefona password=" + dsnSecret,
		"key value hostaddr":         "host=localhost hostaddr=10.0.0.5 password=" + dsnSecret,
		"key value later host wins":  "host=localhost password=" + dsnSecret + " host=db.example.com",
		"key value multi host":       "host=localhost,db.example.com password=" + dsnSecret,
		"key value missing host":     "port=5434 user=persefona password=" + dsnSecret + " dbname=persefona",
		"key value empty host":       "host='' password=" + dsnSecret,
		"key value unix socket":      "host=/tmp password=" + dsnSecret,
		"key value service":          "host=localhost service=prod password=" + dsnSecret,
		"key value quoted remote":    "host='db.example.com' password=" + dsnSecret,
		"key value unterminated":     "host=localhost password='" + dsnSecret,
		"key value missing equals":   "host localhost password=" + dsnSecret,
		"key value dangling escape":  "host=localhost password=" + dsnSecret + `\`,
		"empty":                      "",
		"malformed url":              "postgres://persefona:" + dsnSecret + "@local host:5434/persefona",
		"remote ipv6":                "postgres://persefona:" + dsnSecret + "@[2001:db8::1]:5432/persefona",
		"key value localhost suffix": "host=localhost. password=" + dsnSecret,
	}
	for name, dsn := range cases {
		t.Run(name, func(t *testing.T) {
			err := requireLocalDSN(dsn)
			if !errors.Is(err, errNonLocalDSN) {
				t.Fatalf("expected errNonLocalDSN, got %v", err)
			}
			for _, leak := range []string{dsnSecret, "db.example.com", "10.0.0.5", "persefona", "/tmp", "prod"} {
				if strings.Contains(err.Error(), leak) {
					t.Fatalf("error must not include DSN contents, got %q", err.Error())
				}
			}
		})
	}
}

// fakeEnv returns a lookup that sees only vars, so tests are unaffected by
// the inherited process environment.
func fakeEnv(vars map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) {
		v, ok := vars[key]
		return v, ok
	}
}

func TestRequireLocalEnvAccepts(t *testing.T) {
	cases := map[string]map[string]string{
		"nothing set":         {},
		"empty hostaddr":      {"PGHOSTADDR": ""},
		"empty service":       {"PGSERVICE": ""},
		"loopback ipv4":       {"PGHOSTADDR": "127.0.0.1"},
		"loopback ipv6":       {"PGHOSTADDR": "::1"},
		"loopback list":       {"PGHOSTADDR": "127.0.0.1,::1"},
		"unrelated variables": {"PGHOST": "db.example.com", "PGPASSWORD": dsnSecret},
	}
	for name, vars := range cases {
		t.Run(name, func(t *testing.T) {
			if err := requireLocalEnv(fakeEnv(vars)); err != nil {
				t.Fatalf("expected environment to be accepted, got %v", err)
			}
		})
	}
}

func TestRequireLocalEnvRejects(t *testing.T) {
	cases := map[string]map[string]string{
		"remote hostaddr":        {"PGHOSTADDR": "10.0.0.5"},
		"other 127/8 hostaddr":   {"PGHOSTADDR": "127.0.0.2"},
		"ipv4-mapped hostaddr":   {"PGHOSTADDR": "::ffff:127.0.0.1"},
		"hostname as hostaddr":   {"PGHOSTADDR": "db.example.com"},
		"localhost as hostaddr":  {"PGHOSTADDR": "localhost"},
		"mixed hostaddr list":    {"PGHOSTADDR": "127.0.0.1,10.0.0.5"},
		"empty hostaddr element": {"PGHOSTADDR": "127.0.0.1,"},
		"padded hostaddr":        {"PGHOSTADDR": " 127.0.0.1"},
		"service":                {"PGSERVICE": "prod"},
		"whitespace service":     {"PGSERVICE": " "},
	}
	for name, vars := range cases {
		t.Run(name, func(t *testing.T) {
			err := requireLocalEnv(fakeEnv(vars))
			if !errors.Is(err, errNonLocalEnv) {
				t.Fatalf("expected errNonLocalEnv, got %v", err)
			}
			for _, leak := range []string{"10.0.0.5", "127.0.0.2", "db.example.com", "prod"} {
				if strings.Contains(err.Error(), leak) {
					t.Fatalf("error must not include environment values, got %q", err.Error())
				}
			}
		})
	}
}

func TestOpenLocalDBRejectsBeforeConnecting(t *testing.T) {
	localDSN := "postgres://persefona:" + dsnSecret + "@localhost:5434/persefona"
	cases := map[string]struct {
		dsn  string
		env  map[string]string
		want error
	}{
		"remote dsn":       {"postgres://persefona:" + dsnSecret + "@db.example.com:5432/persefona", nil, errNonLocalDSN},
		"remote hostaddr":  {localDSN, map[string]string{"PGHOSTADDR": "10.0.0.5"}, errNonLocalEnv},
		"service from env": {localDSN, map[string]string{"PGSERVICE": "prod"}, errNonLocalEnv},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			called := false
			connect := func(string) *sql.DB {
				called = true
				return nil
			}

			_, err := openLocalDB(tc.dsn, fakeEnv(tc.env), connect)
			if !errors.Is(err, tc.want) {
				t.Fatalf("expected %v, got %v", tc.want, err)
			}
			if called {
				t.Fatal("database.Connect must not be called for a non-local target")
			}
		})
	}
}

func TestOpenLocalDBConnectsToLoopback(t *testing.T) {
	want := &sql.DB{}
	var gotDSN string
	connect := func(dsn string) *sql.DB {
		gotDSN = dsn
		return want
	}

	dsn := "postgres://persefona:" + dsnSecret + "@localhost:5434/persefona"
	db, err := openLocalDB(dsn, fakeEnv(map[string]string{"PGHOSTADDR": "127.0.0.1"}), connect)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if db != want || gotDSN != dsn {
		t.Fatal("expected connect to be called with the original DSN")
	}
}
