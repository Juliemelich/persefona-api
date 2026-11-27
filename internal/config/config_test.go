package config

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func validEnv() map[string]string {
	return map[string]string{
		"DB_CONNECTION_STRING": "postgres://postgres@localhost:5434/persefona?sslmode=disable",
		"VALKEY_ADDRESS":       "localhost:6380",
		"JWT_SECRET":           strings.Repeat("j", 32),
		"HMAC_SECRET_KEY":      strings.Repeat("h", 32),
		"CORS_ALLOWED_ORIGINS": "http://localhost:5174, https://admin.example.com",
	}
}

func lookup(env map[string]string) func(string) string {
	return func(key string) string { return env[key] }
}

func TestFromEnvLoadsValidConfig(t *testing.T) {
	cfg, err := FromEnv(lookup(validEnv()))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Port != "3001" {
		t.Errorf("expected default port 3001, got %q", cfg.Port)
	}
	if cfg.Env != "development" {
		t.Errorf("expected default env development, got %q", cfg.Env)
	}
	want := []string{"http://localhost:5174", "https://admin.example.com"}
	if !reflect.DeepEqual(cfg.CorsAllowedOrigins, want) {
		t.Errorf("expected origins %v, got %v", want, cfg.CorsAllowedOrigins)
	}
}

func TestFromEnvRequiresSettings(t *testing.T) {
	for _, key := range []string{"DB_CONNECTION_STRING", "VALKEY_ADDRESS", "JWT_SECRET", "HMAC_SECRET_KEY", "CORS_ALLOWED_ORIGINS"} {
		t.Run(key, func(t *testing.T) {
			env := validEnv()
			delete(env, key)
			_, err := FromEnv(lookup(env))
			if err == nil || !strings.Contains(err.Error(), key) {
				t.Fatalf("expected error mentioning %s, got %v", key, err)
			}
		})
	}
}

func TestFromEnvRejectsShortSecrets(t *testing.T) {
	for _, key := range []string{"JWT_SECRET", "HMAC_SECRET_KEY"} {
		t.Run(key, func(t *testing.T) {
			env := validEnv()
			env[key] = "too-short"
			_, err := FromEnv(lookup(env))
			if err == nil || !strings.Contains(err.Error(), key) {
				t.Fatalf("expected error mentioning %s, got %v", key, err)
			}
			if strings.Contains(err.Error(), "too-short") {
				t.Fatal("error must not include the secret value")
			}
		})
	}
}

func TestFromEnvRejectsIdenticalSecrets(t *testing.T) {
	env := validEnv()
	env["HMAC_SECRET_KEY"] = env["JWT_SECRET"]
	if _, err := FromEnv(lookup(env)); err == nil {
		t.Fatal("expected error when JWT_SECRET and HMAC_SECRET_KEY are identical")
	}
}

func TestParseAllowedOrigins(t *testing.T) {
	valid := map[string][]string{
		"https://admin.example.com":                        {"https://admin.example.com"},
		"http://localhost:5174,https://admin.example.com/": {"http://localhost:5174", "https://admin.example.com"},
		" https://A.example.com ":                          {"https://a.example.com"},
	}
	for in, want := range valid {
		got, err := ParseAllowedOrigins(in)
		if err != nil {
			t.Errorf("%q: unexpected error %v", in, err)
			continue
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%q: expected %v, got %v", in, want, got)
		}
	}

	invalid := []string{
		"",
		" , ",
		"*",
		"https://*",
		"https://*.example.com",
		"http://localhost:5174,*",
		"null",
		"admin.example.com",
		"ftp://admin.example.com",
		"https://admin.example.com/path",
		"https://admin.example.com?x=1",
		"https://user@admin.example.com",
	}
	for _, in := range invalid {
		if _, err := ParseAllowedOrigins(in); !errors.Is(err, ErrInvalidOrigin) {
			t.Errorf("%q: expected ErrInvalidOrigin, got %v", in, err)
		}
	}
}
