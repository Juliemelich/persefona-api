package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/joho/godotenv"
)

// MinSecretLength is the minimum length in bytes of JWT_SECRET and HMAC_SECRET_KEY.
const MinSecretLength = 32

var (
	ErrInvalidOrigin        = errors.New("invalid CORS origin")
	ErrInvalidImagesBaseURL = errors.New("invalid public images base URL")
	ErrInvalidFilesBaseURL  = errors.New("invalid public files base URL")
	ErrInvalidUploadTempDir = errors.New("invalid upload temporary directory")
	ErrInvalidSwitch        = errors.New("must be true or false")
)

// imagesBasePath is the optional path prefix of PUBLIC_IMAGES_BASE_URL and
// PUBLIC_FILES_BASE_URL: zero
// or more non-empty segments of unreserved URL characters, excluding the dot
// segments "." and "..".
var imagesBasePath = regexp.MustCompile(
	`^(/([A-Za-z0-9_~-][A-Za-z0-9._~-]*|\.[A-Za-z0-9_~-][A-Za-z0-9._~-]*|\.\.[A-Za-z0-9._~-]+))*/?$`,
)

type Config struct {
	Port string
	// Env defaults to "development" when ENV is unset.
	Env string
	// ExplicitDevelopment is true only when the ENV variable itself is
	// exactly "development"; the default for an unset ENV does not count.
	// It gates the local-only cookie exception (see auth cookie policy).
	ExplicitDevelopment bool
	DbConnectionString  string
	ValkeyAddress       string
	ValkeyUsername      string
	ValkeyPassword      string
	JwtSecret           string
	HmacSecretKey       string
	CorsAllowedOrigins  []string
	// PublicImagesBaseURL is the absolute base URL that public image URLs are
	// built from, without a trailing slash. It is empty when not configured.
	PublicImagesBaseURL string
	// PublicFilesBaseURL is the absolute base URL that public document (PDF)
	// URLs are built from, without a trailing slash. It is empty when not
	// configured.
	PublicFilesBaseURL string
	// UploadTempDir is the directory for temporary files of streamed PDF
	// uploads. Empty means os.TempDir().
	UploadTempDir string
	// Staging marks a test deployment (STAGING=true): every response asks
	// search engines not to index it, and the seed commands may run there.
	Staging bool
	// TrustProxy (TRUST_PROXY=true) takes the client IP of the login throttle
	// from X-Real-IP. Only for a deployment reachable solely through a proxy
	// that overwrites this header, such as Railway's edge.
	TrustProxy bool
}

// LoadConfig loads configuration from the environment (and .env, if present)
// and exits the process if it is invalid.
func LoadConfig() *Config {
	loadDotEnv()

	cfg, err := FromEnv(os.Getenv)
	if err != nil {
		slog.Error("invalid configuration", slog.Any("error", err))
		os.Exit(1)
	}

	if cfg.ValkeyUsername == "" {
		slog.Warn("VALKEY_USERNAME is not set, anonymous access will be used")
	}
	if cfg.ValkeyPassword == "" {
		slog.Warn("VALKEY_PASSWORD is not set, passwordless access will be used")
	}

	slog.Info("Config loaded")
	return cfg
}

// LoadDatabaseConnectionString loads only DB_CONNECTION_STRING, for CLI tools
// that do not need the API secrets.
func LoadDatabaseConnectionString() (string, error) {
	loadDotEnv()

	dsn := os.Getenv("DB_CONNECTION_STRING")
	if dsn == "" {
		return "", errors.New("DB_CONNECTION_STRING is not set")
	}
	return dsn, nil
}

func loadDotEnv() {
	if err := godotenv.Load(); err != nil {
		slog.Debug("No .env file found, assuming environment variables are set.")
	}
}

// FromEnv builds a Config using getenv. Errors never include secret values.
func FromEnv(getenv func(string) string) (*Config, error) {
	cfg := &Config{
		Port:               getenv("PORT"),
		Env:                getenv("ENV"),
		DbConnectionString: getenv("DB_CONNECTION_STRING"),
		ValkeyAddress:      getenv("VALKEY_ADDRESS"),
		ValkeyUsername:     getenv("VALKEY_USERNAME"),
		ValkeyPassword:     getenv("VALKEY_PASSWORD"),
		JwtSecret:          getenv("JWT_SECRET"),
		HmacSecretKey:      getenv("HMAC_SECRET_KEY"),
	}

	// Captured before the default below, so an unset ENV never enables
	// development-only behavior.
	cfg.ExplicitDevelopment = cfg.Env == "development"

	if cfg.Port == "" {
		cfg.Port = "3001"
	}
	if cfg.Env == "" {
		cfg.Env = "development"
	}

	if cfg.DbConnectionString == "" {
		return nil, errors.New("DB_CONNECTION_STRING is not set")
	}
	if cfg.ValkeyAddress == "" {
		return nil, errors.New("VALKEY_ADDRESS is not set")
	}
	if err := requireSecret("JWT_SECRET", cfg.JwtSecret); err != nil {
		return nil, err
	}
	if err := requireSecret("HMAC_SECRET_KEY", cfg.HmacSecretKey); err != nil {
		return nil, err
	}
	if cfg.JwtSecret == cfg.HmacSecretKey {
		return nil, errors.New("JWT_SECRET and HMAC_SECRET_KEY must be different")
	}

	origins := getenv("CORS_ALLOWED_ORIGINS")
	if strings.TrimSpace(origins) == "" {
		return nil, errors.New("CORS_ALLOWED_ORIGINS is not set")
	}
	allowed, err := ParseAllowedOrigins(origins)
	if err != nil {
		return nil, fmt.Errorf("CORS_ALLOWED_ORIGINS: %w", err)
	}
	cfg.CorsAllowedOrigins = allowed

	// Optional so local development works before any image exists; articles
	// with a cover image then fail closed when their URL is built.
	if imagesBase := getenv("PUBLIC_IMAGES_BASE_URL"); strings.TrimSpace(imagesBase) != "" {
		base, err := ParsePublicImagesBaseURL(imagesBase)
		if err != nil {
			return nil, fmt.Errorf("PUBLIC_IMAGES_BASE_URL: %w", err)
		}
		cfg.PublicImagesBaseURL = base
	}

	// Optional like PUBLIC_IMAGES_BASE_URL; annual reports with a file then
	// fail closed when their URL is built.
	if filesBase := getenv("PUBLIC_FILES_BASE_URL"); strings.TrimSpace(filesBase) != "" {
		base, err := ParsePublicFilesBaseURL(filesBase)
		if err != nil {
			return nil, fmt.Errorf("PUBLIC_FILES_BASE_URL: %w", err)
		}
		cfg.PublicFilesBaseURL = base
	}

	if dir := strings.TrimSpace(getenv("UPLOAD_TEMP_DIR")); dir != "" {
		if !filepath.IsAbs(dir) {
			return nil, fmt.Errorf("UPLOAD_TEMP_DIR: %w: must be an absolute path", ErrInvalidUploadTempDir)
		}
		cfg.UploadTempDir = filepath.Clean(dir)
	}

	if cfg.Staging, err = ParseStaging(getenv); err != nil {
		return nil, err
	}
	if cfg.TrustProxy, err = parseSwitch(getenv, "TRUST_PROXY"); err != nil {
		return nil, err
	}

	return cfg, nil
}

// ParseStaging reads the STAGING switch, also for the seed commands, which do
// not load the whole configuration.
func ParseStaging(getenv func(string) string) (bool, error) {
	return parseSwitch(getenv, "STAGING")
}

// parseSwitch accepts exactly true or false and an unset value as false, so a
// typo stops the start instead of silently choosing one of them.
func parseSwitch(getenv func(string) string, name string) (bool, error) {
	switch strings.TrimSpace(getenv(name)) {
	case "", "false":
		return false, nil
	case "true":
		return true, nil
	default:
		return false, fmt.Errorf("%s: %w", name, ErrInvalidSwitch)
	}
}

// ParsePublicImagesBaseURL validates an absolute images base URL
// (scheme://host[:port][/path]) and returns it without a trailing slash.
// HTTPS is required, except that plain HTTP is allowed for loopback hosts
// (localhost, 127.0.0.0/8, ::1) in local development. Userinfo, queries,
// fragments, wildcards and dot path segments are rejected. Errors never include
// the input, which may contain credentials or a signed query token.
func ParsePublicImagesBaseURL(raw string) (string, error) {
	return parsePublicBaseURL(raw, ErrInvalidImagesBaseURL)
}

// ParsePublicFilesBaseURL validates the documents base URL with exactly the
// rules of ParsePublicImagesBaseURL.
func ParsePublicFilesBaseURL(raw string) (string, error) {
	return parsePublicBaseURL(raw, ErrInvalidFilesBaseURL)
}

func parsePublicBaseURL(raw string, errInvalid error) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("%w: empty", errInvalid)
	}
	if strings.Contains(raw, "*") {
		return "", fmt.Errorf("%w: wildcards are not allowed", errInvalid)
	}

	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("%w: malformed URL", errInvalid)
	}
	if u.Host == "" || u.Hostname() == "" || u.Opaque != "" {
		return "", fmt.Errorf("%w: must be an absolute URL with a host", errInvalid)
	}
	if u.User != nil {
		return "", fmt.Errorf("%w: userinfo is not allowed", errInvalid)
	}
	if u.RawQuery != "" || u.ForceQuery {
		return "", fmt.Errorf("%w: query is not allowed", errInvalid)
	}
	if u.Fragment != "" || strings.Contains(raw, "#") {
		return "", fmt.Errorf("%w: fragment is not allowed", errInvalid)
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !isLoopbackHost(u.Hostname()) {
			return "", fmt.Errorf("%w: http is only allowed for loopback hosts", errInvalid)
		}
	default:
		return "", fmt.Errorf("%w: scheme must be https (or http for loopback)", errInvalid)
	}
	if u.RawPath != "" || !imagesBasePath.MatchString(u.Path) {
		return "", fmt.Errorf("%w: invalid path", errInvalid)
	}

	return u.Scheme + "://" + strings.ToLower(u.Host) + strings.TrimSuffix(u.Path, "/"), nil
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func requireSecret(name, value string) error {
	if value == "" {
		return fmt.Errorf("%s is not set", name)
	}
	if len(value) < MinSecretLength {
		return fmt.Errorf("%s must be at least %d bytes", name, MinSecretLength)
	}
	return nil
}

// ParseAllowedOrigins parses a comma-separated list of exact origins
// (scheme://host[:port]). Wildcards, "null", paths, queries and userinfo are
// rejected because the API allows credentialed CORS requests.
func ParseAllowedOrigins(raw string) ([]string, error) {
	origins := []string{}
	for part := range strings.SplitSeq(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}

		origin, err := parseOrigin(part)
		if err != nil {
			return nil, err
		}
		origins = append(origins, origin)
	}

	if len(origins) == 0 {
		return nil, fmt.Errorf("%w: at least one origin is required", ErrInvalidOrigin)
	}
	return origins, nil
}

func parseOrigin(raw string) (string, error) {
	if strings.Contains(raw, "*") {
		return "", fmt.Errorf("%w: wildcards are not allowed: %q", ErrInvalidOrigin, raw)
	}

	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("%w: %q", ErrInvalidOrigin, raw)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("%w: scheme must be http or https: %q", ErrInvalidOrigin, raw)
	}
	if u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return "", fmt.Errorf("%w: %q", ErrInvalidOrigin, raw)
	}
	if u.Path != "" && u.Path != "/" {
		return "", fmt.Errorf("%w: origin must not contain a path: %q", ErrInvalidOrigin, raw)
	}

	return u.Scheme + "://" + strings.ToLower(u.Host), nil
}
