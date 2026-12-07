package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// runMainEnv makes the test binary act as the api binary: TestMain calls
// main() with the remaining process arguments instead of running tests.
const runMainEnv = "PERSEFONA_API_TEST_RUN_MAIN"

func TestMain(m *testing.M) {
	if os.Getenv(runMainEnv) == "1" {
		os.Args = append([]string{"api"}, os.Args[1:]...)
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// runAPI executes main() in a subprocess with only the given environment and
// dir as the working directory, so no developer .env or shell variable leaks
// in. None of the cases reach a database connection.
func runAPI(t *testing.T, dir string, env []string, args ...string) (int, string) {
	t.Helper()
	cmd := exec.Command(os.Args[0], args...)
	cmd.Dir = dir
	cmd.Env = append([]string{runMainEnv + "=1"}, env...)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out

	err := cmd.Run()
	var exitErr *exec.ExitError
	switch {
	case err == nil:
		return 0, out.String()
	case errors.As(err, &exitErr):
		return exitErr.ExitCode(), out.String()
	default:
		t.Fatalf("run api: %v", err)
		return 0, ""
	}
}

func TestMigrateWithoutDSNFailsBeforeServerConfiguration(t *testing.T) {
	// The sentinel uses a scheme no migration driver is registered for, so
	// even a regression that loaded .env could not open a network connection.
	const sentinel = "dotenv-sentinel-must-not-be-loaded://unused"

	cases := map[string]func(t *testing.T, dir string){
		"no .env file": func(*testing.T, string) {},
		".env file is ignored": func(t *testing.T, dir string) {
			if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("DB_CONNECTION_STRING="+sentinel+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
	}

	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			setup(t, dir)

			code, out := runAPI(t, dir, nil, "migrate")

			if code != 1 {
				t.Fatalf("expected exit code 1, got %d; output:\n%s", code, out)
			}
			if !strings.Contains(out, "command=migrate") || !strings.Contains(out, "DB_CONNECTION_STRING is not set") {
				t.Fatalf("expected the migrate command to report the missing DSN; output:\n%s", out)
			}
			for _, forbidden := range []string{"invalid configuration", "Config loaded", "dotenv-sentinel", "Starting server"} {
				if strings.Contains(out, forbidden) {
					t.Fatalf("migrate must not load server configuration or .env (found %q); output:\n%s", forbidden, out)
				}
			}
		})
	}
}

func TestMigrateStatusWithoutDSNFailsBeforeServerConfiguration(t *testing.T) {
	code, out := runAPI(t, t.TempDir(), nil, "migrate", "status")
	if code != 1 || !strings.Contains(out, "DB_CONNECTION_STRING is not set") {
		t.Fatalf("expected a migration status configuration error, got %d: %s", code, out)
	}
}

func TestMigrateRejectsExtraArguments(t *testing.T) {
	// A DSN is present but the scheme is unregistered, so a regression that
	// ignored the extra argument would still fail without network access.
	env := []string{"DB_CONNECTION_STRING=unregistered-scheme://unused"}
	for _, args := range [][]string{{"migrate", "down"}, {"migrate", "force", "1"}, {"migrate", "up"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			code, out := runAPI(t, t.TempDir(), env, args...)
			if code != 2 {
				t.Fatalf("expected usage exit code 2, got %d; output:\n%s", code, out)
			}
			if !strings.Contains(out, "command=migrate") || !strings.Contains(out, "takes no arguments") {
				t.Fatalf("expected usage error; output:\n%s", out)
			}
			if strings.Contains(out, "unregistered-scheme") {
				t.Fatalf("output leaked the DSN:\n%s", out)
			}
		})
	}
}

func TestBootstrapAdminWithoutDSNFailsBeforeServerConfiguration(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("DB_CONNECTION_STRING=dotenv-sentinel://unused\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	code, out := runAPI(t, dir, nil, "bootstrap-admin", "--email", "admin@example.com", "--full-name", "Admin")

	if code != 1 {
		t.Fatalf("expected exit code 1, got %d; output:\n%s", code, out)
	}
	if !strings.Contains(out, "command=bootstrap-admin") || !strings.Contains(out, "DB_CONNECTION_STRING is not set") {
		t.Fatalf("expected the bootstrap command to report the missing DSN; output:\n%s", out)
	}
	for _, forbidden := range []string{"invalid configuration", "Config loaded", "dotenv-sentinel", "Starting server"} {
		if strings.Contains(out, forbidden) {
			t.Fatalf("bootstrap-admin must not load server configuration or .env (found %q); output:\n%s", forbidden, out)
		}
	}
}

func TestBootstrapAdminRejectsInvalidUsageWithoutEchoingArguments(t *testing.T) {
	// The DSN scheme is unregistered, so a regression that ignored the usage
	// error would still fail without network access.
	env := []string{"DB_CONNECTION_STRING=unregistered-scheme://unused"}
	cases := [][]string{
		{"bootstrap-admin", "--password=dummy-flag-value"},
		{"bootstrap-admin", "--email", "admin@example.com", "dummy-positional-value"},
		{"bootstrap-admin", "--dummy-unknown-flag"},
		{"bootstrap-admin", "--email"},
	}
	for _, args := range cases {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			code, out := runAPI(t, t.TempDir(), env, args...)
			if code != 2 {
				t.Fatalf("expected usage exit code 2, got %d; output:\n%s", code, out)
			}
			if !strings.Contains(out, "command=bootstrap-admin") || !strings.Contains(out, "usage") {
				t.Fatalf("expected a usage error; output:\n%s", out)
			}
			for _, forbidden := range []string{"dummy", "unregistered-scheme", "invalid configuration", "Starting server"} {
				if strings.Contains(out, forbidden) {
					t.Fatalf("usage error must not echo arguments, the DSN or reach the server (found %q); output:\n%s", forbidden, out)
				}
			}
		})
	}
}

func TestStartupWithoutArgumentsStillLoadsServerConfiguration(t *testing.T) {
	// Empty environment: the server path must fail in configuration loading,
	// before any database or Valkey connection is attempted.
	code, out := runAPI(t, t.TempDir(), nil)
	if code != 1 {
		t.Fatalf("expected exit code 1, got %d; output:\n%s", code, out)
	}
	if !strings.Contains(out, "invalid configuration") {
		t.Fatalf("expected the server configuration path; output:\n%s", out)
	}
	if strings.Contains(out, "command=migrate") {
		t.Fatalf("startup without arguments must not run migrations; output:\n%s", out)
	}
}
