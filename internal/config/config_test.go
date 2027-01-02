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

func TestFromEnvExplicitDevelopmentRequiresExactENV(t *testing.T) {
	cfg, err := FromEnv(lookup(validEnv()))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.ExplicitDevelopment {
		t.Fatal("unset ENV must not count as explicit development, even though Env defaults to development")
	}

	for value, want := range map[string]bool{
		"development":  true,
		"":             false,
		"production":   false,
		"Development":  false,
		" development": false,
		"development ": false,
		"dev":          false,
	} {
		env := validEnv()
		env["ENV"] = value
		cfg, err := FromEnv(lookup(env))
		if err != nil {
			t.Fatalf("%q: unexpected error: %v", value, err)
		}
		if cfg.ExplicitDevelopment != want {
			t.Errorf("ENV=%q: expected ExplicitDevelopment=%v", value, want)
		}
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

func TestFromEnvAllowsMissingPublicImagesBaseURL(t *testing.T) {
	cfg, err := FromEnv(lookup(validEnv()))
	if err != nil {
		t.Fatalf("local startup without images must work, got %v", err)
	}
	if cfg.PublicImagesBaseURL != "" {
		t.Fatalf("expected empty base URL, got %q", cfg.PublicImagesBaseURL)
	}
}

func TestFromEnvLoadsPublicImagesBaseURL(t *testing.T) {
	env := validEnv()
	env["PUBLIC_IMAGES_BASE_URL"] = " https://images.example.com/persefona/ "
	cfg, err := FromEnv(lookup(env))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.PublicImagesBaseURL != "https://images.example.com/persefona" {
		t.Fatalf("unexpected base URL %q", cfg.PublicImagesBaseURL)
	}
}

func TestFromEnvRejectsInvalidPublicImagesBaseURL(t *testing.T) {
	env := validEnv()
	env["PUBLIC_IMAGES_BASE_URL"] = "http://images.example.com"
	_, err := FromEnv(lookup(env))
	if !errors.Is(err, ErrInvalidImagesBaseURL) || !strings.Contains(err.Error(), "PUBLIC_IMAGES_BASE_URL") {
		t.Fatalf("expected ErrInvalidImagesBaseURL mentioning the variable, got %v", err)
	}
}

func TestParsePublicImagesBaseURL(t *testing.T) {
	valid := map[string]string{
		"https://images.example.com":         "https://images.example.com",
		"https://images.example.com/":        "https://images.example.com",
		"https://IMAGES.example.com/Bucket/": "https://images.example.com/Bucket",
		"https://cdn.example.com:8443/a/b":   "https://cdn.example.com:8443/a/b",
		"http://localhost:9001/persefona":    "http://localhost:9001/persefona",
		"http://127.0.0.1:9001":              "http://127.0.0.1:9001",
		"http://127.10.0.1":                  "http://127.10.0.1",
		"http://[::1]:9001/images":           "http://[::1]:9001/images",
		"https://localhost:9001":             "https://localhost:9001",
	}
	for in, want := range valid {
		got, err := ParsePublicImagesBaseURL(in)
		if err != nil {
			t.Errorf("%q: unexpected error %v", in, err)
			continue
		}
		if got != want {
			t.Errorf("%q: expected %q, got %q", in, want, got)
		}
	}

	invalid := []string{
		"",
		"   ",
		"/images",
		"images.example.com",
		"//images.example.com",
		"ftp://images.example.com",
		"http://images.example.com",
		"http://localhost.example.com",
		"http://10.0.0.1",
		"https://",
		"https://user:pass@images.example.com",
		"https://images.example.com?x=1",
		"https://images.example.com/#frag",
		"https://*.example.com",
		"https://images.example.com/a b",
		"https://images.example.com/.",
		"https://images.example.com/./",
		"https://images.example.com/..",
		"https://images.example.com/../",
		"https://images.example.com/./persefona",
		"https://images.example.com/a/../persefona",
		"http://localhost:9001/persefona/..",
	}
	for _, in := range invalid {
		if _, err := ParsePublicImagesBaseURL(in); !errors.Is(err, ErrInvalidImagesBaseURL) {
			t.Errorf("%q: expected ErrInvalidImagesBaseURL, got %v", in, err)
		}
	}
}

func TestParsePublicImagesBaseURLAllowsDotsInsideSegments(t *testing.T) {
	valid := map[string]string{
		"https://images.example.com/.well-known/": "https://images.example.com/.well-known",
		"https://images.example.com/v1.2/a..b":    "https://images.example.com/v1.2/a..b",
		"https://images.example.com/.../":         "https://images.example.com/...",
	}
	for in, want := range valid {
		got, err := ParsePublicImagesBaseURL(in)
		if err != nil {
			t.Errorf("%q: unexpected error %v", in, err)
			continue
		}
		if got != want {
			t.Errorf("%q: expected %q, got %q", in, want, got)
		}
	}
}

func TestParsePublicImagesBaseURLErrorsOmitInput(t *testing.T) {
	const (
		user   = "sampleuser"
		pass   = "s3cr3t-sample-pass"
		token  = "sample-signed-token-abc123"
		marker = "leak-marker-host"
	)
	inputs := []string{
		"https://" + user + ":" + pass + "@images.example.com",
		"https://images.example.com/?X-Amz-Signature=" + token,
		"https://images.example.com/?",
		"https://images.example.com/#" + token,
		"http://" + user + ":" + pass + "@localhost:9001",
		"http://" + marker + ".example.com/?sig=" + token,
		"ftp://" + user + ":" + pass + "@" + marker + ".example.com",
		"https://*." + marker + ".example.com/?sig=" + token,
		"https://" + marker + ".example.com/a b?sig=" + token,
		"https://" + marker + ".example.com/../?sig=" + token,
		"https://" + marker + ".example.com/%2e%2e",
		"https://" + user + ":" + pass + "@" + marker + ".example.com/%zz",
	}
	for _, in := range inputs {
		_, err := ParsePublicImagesBaseURL(in)
		if !errors.Is(err, ErrInvalidImagesBaseURL) {
			t.Errorf("expected ErrInvalidImagesBaseURL, got %v", err)
			continue
		}
		for _, secret := range []string{user, pass, token, marker} {
			if strings.Contains(err.Error(), secret) {
				t.Errorf("error %q leaks input fragment %q", err.Error(), secret)
			}
		}
	}

	env := validEnv()
	env["PUBLIC_IMAGES_BASE_URL"] = "https://" + user + ":" + pass + "@images.example.com/?sig=" + token
	_, err := FromEnv(lookup(env))
	if !errors.Is(err, ErrInvalidImagesBaseURL) {
		t.Fatalf("expected ErrInvalidImagesBaseURL, got %v", err)
	}
	for _, secret := range []string{user, pass, token} {
		if strings.Contains(err.Error(), secret) {
			t.Errorf("FromEnv error %q leaks input fragment %q", err.Error(), secret)
		}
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

func TestFromEnvAllowsMissingPublicFilesBaseURL(t *testing.T) {
	cfg, err := FromEnv(lookup(validEnv()))
	if err != nil {
		t.Fatalf("local startup without files must work, got %v", err)
	}
	if cfg.PublicFilesBaseURL != "" || cfg.UploadTempDir != "" {
		t.Fatalf("expected empty files base URL and temp dir, got %q, %q", cfg.PublicFilesBaseURL, cfg.UploadTempDir)
	}
}

func TestFromEnvLoadsPublicFilesBaseURL(t *testing.T) {
	env := validEnv()
	env["PUBLIC_FILES_BASE_URL"] = " http://localhost:3001/files/ "
	cfg, err := FromEnv(lookup(env))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.PublicFilesBaseURL != "http://localhost:3001/files" {
		t.Fatalf("unexpected base URL %q", cfg.PublicFilesBaseURL)
	}
}

func TestFromEnvRejectsInvalidPublicFilesBaseURL(t *testing.T) {
	for _, in := range []string{"http://files.example.com", "https://api.example.com/files?x=1", "https://u:p@api.example.com/files"} {
		env := validEnv()
		env["PUBLIC_FILES_BASE_URL"] = in
		_, err := FromEnv(lookup(env))
		if !errors.Is(err, ErrInvalidFilesBaseURL) || !strings.Contains(err.Error(), "PUBLIC_FILES_BASE_URL") {
			t.Fatalf("%q: expected ErrInvalidFilesBaseURL mentioning the variable, got %v", in, err)
		}
		if strings.Contains(err.Error(), "example.com") {
			t.Fatalf("error must not contain the input: %v", err)
		}
	}
}

func TestFromEnvUploadTempDir(t *testing.T) {
	env := validEnv()
	env["UPLOAD_TEMP_DIR"] = " /var/tmp/persefona/ "
	cfg, err := FromEnv(lookup(env))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.UploadTempDir != "/var/tmp/persefona" {
		t.Fatalf("unexpected temp dir %q", cfg.UploadTempDir)
	}

	env["UPLOAD_TEMP_DIR"] = "tmp/uploads"
	if _, err := FromEnv(lookup(env)); !errors.Is(err, ErrInvalidUploadTempDir) {
		t.Fatalf("expected ErrInvalidUploadTempDir for a relative path, got %v", err)
	}
}

func TestFromEnvSwitches(t *testing.T) {
	read := map[string]func(*Config) bool{
		"STAGING":     func(c *Config) bool { return c.Staging },
		"TRUST_PROXY": func(c *Config) bool { return c.TrustProxy },
	}
	for name, get := range read {
		for value, want := range map[string]bool{"": false, "false": false, "true": true, " true ": true} {
			env := validEnv()
			env[name] = value
			cfg, err := FromEnv(lookup(env))
			if err != nil {
				t.Fatalf("%s=%q: %v", name, value, err)
			}
			if get(cfg) != want {
				t.Errorf("%s=%q: got %v, want %v", name, value, !want, want)
			}
		}
		for _, value := range []string{"True", "1", "yes", "tru"} {
			env := validEnv()
			env[name] = value
			if _, err := FromEnv(lookup(env)); !errors.Is(err, ErrInvalidSwitch) || !strings.Contains(err.Error(), name) {
				t.Errorf("%s=%q: expected ErrInvalidSwitch naming the variable, got %v", name, value, err)
			}
		}
	}
}
