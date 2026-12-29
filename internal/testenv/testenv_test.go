package testenv

import (
	"errors"
	"strings"
	"testing"
)

func TestRequireTestDSN(t *testing.T) {
	const base = "postgres://postgres:secret@localhost:5434/"

	for _, dsn := range []string{
		base + "persefona_test",
		base + "persefona_test?sslmode=disable",
		base + "persefona_test?dbname=other_test",
	} {
		if err := requireTestDSN(dsn); err != nil {
			t.Errorf("%s: unexpected refusal %v", dsn, err)
		}
	}

	for name, dsn := range map[string]string{
		"development database":         base + "persefona?sslmode=disable",
		"maintenance database":         base + "postgres",
		"no database":                  base,
		"no path":                      "postgres://postgres:secret@localhost:5434",
		"suffix elsewhere in the name": base + "persefona_test_copy",
		"suffix without underscore":    base + "persefonatest",
		"suffix only in a parameter":   base + "persefona?application_name=x_test",
		"dbname overrides the path":    base + "persefona_test?dbname=persefona",
		"second dbname":                base + "persefona_test?dbname=a_test&dbname=persefona",
		"key=value form":               "host=localhost password=secret dbname=persefona",
		"unparsable":                   "postgres://postgres:secret@localhost:port/persefona_test",
		"empty":                        "",
	} {
		t.Run(name, func(t *testing.T) {
			err := requireTestDSN(dsn)
			if !errors.Is(err, errNotTestDatabase) {
				t.Fatalf("expected a refusal, got %v", err)
			}
			if strings.Contains(err.Error(), "secret") {
				t.Fatal("the refusal must not contain the connection string")
			}
		})
	}
}

func TestRequireLocalValkey(t *testing.T) {
	for _, addr := range []string{"localhost:6380", "127.0.0.1:6380", "[::1]:6380"} {
		if err := requireLocalValkey(addr); err != nil {
			t.Errorf("%s: unexpected refusal %v", addr, err)
		}
	}
	for _, addr := range []string{"", "localhost", "valkey.railway.internal:6379", "10.0.0.5:6379", "localhost.example.com:6380"} {
		if err := requireLocalValkey(addr); !errors.Is(err, errNotLocalValkey) {
			t.Errorf("%s: expected a refusal, got %v", addr, err)
		}
	}
}
