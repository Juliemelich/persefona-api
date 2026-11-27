package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/Juliemelich/persefona-api/internal/staff"
)

const strongPassword = "a sufficiently long passphrase"

type recorder struct {
	fullName, email, hash string
	calls                 int
	err                   error
}

func (r *recorder) create(_ context.Context, fullName, email, hash string) (*staff.Staff, error) {
	r.calls++
	r.fullName, r.email, r.hash = fullName, email, hash
	if r.err != nil {
		return nil, r.err
	}
	return &staff.Staff{ID: 1, FullName: fullName, Email: email}, nil
}

func secrets(values ...string) func(string) (string, error) {
	return func(string) (string, error) {
		if len(values) == 0 {
			return "", errors.New("no more input")
		}
		v := values[0]
		values = values[1:]
		return v, nil
	}
}

func runWith(t *testing.T, input string, rec *recorder, passwords ...string) (string, error) {
	t.Helper()
	out := &bytes.Buffer{}
	err := run(context.Background(), bufio.NewReader(strings.NewReader(input)), out, secrets(passwords...), rec.create)
	return out.String(), err
}

func TestSeedCreatesAccountWithBcryptCost12(t *testing.T) {
	rec := &recorder{}
	out, err := runWith(t, " Admin@Example.com \nJane Admin\n", rec, strongPassword, strongPassword)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rec.calls != 1 || rec.email != "admin@example.com" || rec.fullName != "Jane Admin" {
		t.Fatalf("unexpected create call %+v", rec)
	}
	if cost, _ := bcrypt.Cost([]byte(rec.hash)); cost != 12 {
		t.Fatalf("expected bcrypt cost 12, got %d", cost)
	}
	if bcrypt.CompareHashAndPassword([]byte(rec.hash), []byte(strongPassword)) != nil {
		t.Fatal("hash does not match password")
	}
	if strings.Contains(out, strongPassword) || strings.Contains(out, rec.hash) {
		t.Fatal("password and hash must never be printed")
	}
}

func TestSeedValidation(t *testing.T) {
	cases := []struct {
		name      string
		input     string
		passwords []string
	}{
		{"invalid email", "not-an-email\nJane\n", []string{strongPassword, strongPassword}},
		{"empty name", "admin@example.com\n\n", []string{strongPassword, strongPassword}},
		{"short password", "admin@example.com\nJane\n", []string{"short", "short"}},
		{"too long password", "admin@example.com\nJane\n", []string{strings.Repeat("a", 73), strings.Repeat("a", 73)}},
		{"mismatch", "admin@example.com\nJane\n", []string{strongPassword, strongPassword + "x"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := &recorder{}
			out, err := runWith(t, tc.input, rec, tc.passwords...)
			if err == nil {
				t.Fatal("expected error")
			}
			if rec.calls != 0 {
				t.Fatal("account must not be created")
			}
			for _, p := range tc.passwords {
				if strings.Contains(out, p) || strings.Contains(err.Error(), p) {
					t.Fatal("password must not be echoed")
				}
			}
		})
	}
}

func TestSeedRefusesWhenAccountExists(t *testing.T) {
	rec := &recorder{err: staff.ErrInitialAccountExists}
	_, err := runWith(t, "admin@example.com\nJane\n", rec, strongPassword, strongPassword)
	if !errors.Is(err, staff.ErrInitialAccountExists) {
		t.Fatalf("expected ErrInitialAccountExists, got %v", err)
	}
}
