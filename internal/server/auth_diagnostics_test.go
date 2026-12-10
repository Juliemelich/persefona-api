package server

import (
	"bufio"
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/Juliemelich/persefona-api/internal/auth"
)

const (
	unauthorizedBody   = `{"message":"Unauthorized."}`
	invalidSessionBody = `{"message":"Session is invalid or expired."}`
	diagRequestID      = "synthetic-request-id-1"
)

// captureLogs routes the default slog logger into a buffer for the test.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &buf
}

func logRecords(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	records := []map[string]any{}
	scanner := bufio.NewScanner(bytes.NewReader(buf.Bytes()))
	for scanner.Scan() {
		var rec map[string]any
		if err := json.Unmarshal(scanner.Bytes(), &rec); err != nil {
			continue // stdlib log lines routed through slog are still JSON; skip anything else
		}
		records = append(records, rec)
	}
	return records
}

// reasonRecords returns the auth diagnostic records (those with a reason).
func reasonRecords(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	out := []map[string]any{}
	for _, rec := range logRecords(t, buf) {
		if _, ok := rec["reason"]; ok {
			out = append(out, rec)
		}
	}
	return out
}

func withRequestID(r *http.Request) { r.Header.Set("X-Request-Id", diagRequestID) }

// assertDiagnostic checks one 401 with an unchanged body and exactly one
// allowlisted reason record that leaks none of the given values.
func assertDiagnostic(t *testing.T, buf *bytes.Buffer, res *response, wantBody, wantReason string, secrets ...string) {
	t.Helper()
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", res.StatusCode)
	}
	if strings.TrimSpace(res.Body) != wantBody {
		t.Errorf("401 body changed: %s", res.Body)
	}
	records := reasonRecords(t, buf)
	if len(records) != 1 {
		t.Fatalf("expected exactly one diagnostic record, got %d: %s", len(records), buf.String())
	}
	rec := records[0]
	if rec["reason"] != wantReason {
		t.Errorf("expected reason %q, got %v", wantReason, rec["reason"])
	}
	if rec["service"] != "auth" || rec["request_id"] != diagRequestID || rec["level"] != "INFO" {
		t.Errorf("unexpected record attributes: %v", rec)
	}
	for key := range rec {
		switch key {
		case "time", "level", "msg", "service", "reason", "request_id":
		default:
			t.Errorf("unexpected attribute %q in diagnostic record", key)
		}
	}
	assertNoLogLeak(t, buf, secrets...)
}

func assertNoLogLeak(t *testing.T, buf *bytes.Buffer, secrets ...string) {
	t.Helper()
	logs := buf.String()
	forbidden := append([]string{
		testPassword, "admin@example.com",
		// Raw library error texts must not reach the logs.
		"signature is invalid", "token is expired", "token is malformed", "token has invalid claims",
	}, secrets...)
	for _, s := range forbidden {
		if s != "" && strings.Contains(logs, s) {
			t.Errorf("logs leaked %q", s)
		}
	}
}

func TestAccessTokenFailuresLogAllowlistedReason(t *testing.T) {
	jwtSecret := strings.Repeat("j", 32)
	now := time.Now()
	mustToken := func(secret string, subject int, version int64, at time.Time) string {
		token, err := auth.GenerateAccessToken(secret, subject, version, at)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}

	cases := []struct {
		name, reason, token string
	}{
		{"missing cookie", "access_cookie_missing", ""},
		{"bad signature", "access_token_bad_signature", mustToken(strings.Repeat("x", 32), 1, 0, now)},
		{"expired", "access_token_expired", mustToken(jwtSecret, 1, 0, now.Add(-time.Hour))},
		{"malformed", "access_token_malformed", "synthetic-not-a-jwt"},
		{"invalid subject", "access_token_invalid", invalidSubjectToken(t, jwtSecret)},
		{"session version mismatch", "session_version_mismatch", mustToken(jwtSecret, 1, 7, now)},
		{"missing subject", "subject_not_found", mustToken(jwtSecret, 99, 0, now)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			buf := captureLogs(t)
			opts := []requestOption{withRequestID}
			if tc.token != "" {
				opts = append(opts, withCookies(&http.Cookie{Name: auth.AccessTokenCookieName, Value: tc.token}))
			}
			res := h.do(http.MethodGet, "/v1/auth/staff/userinfo", "", opts...)
			assertDiagnostic(t, buf, res, unauthorizedBody, tc.reason, tc.token)
		})
	}
}

// invalidSubjectToken returns a correctly signed, unexpired HS256 token whose
// subject is not a numeric staff ID.
func invalidSubjectToken(t *testing.T, secret string) string {
	t.Helper()
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": "synthetic", "sv": "0",
		"exp": time.Now().Add(time.Minute).Unix(), "iat": time.Now().Unix(),
	}).SignedString([]byte(secret))
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func TestRefreshFailuresLogAllowlistedReason(t *testing.T) {
	refreshWith := func(h *harness, value string) *response {
		opts := []requestOption{withXRW, withRequestID}
		if value != "" {
			opts = append(opts, withCookies(&http.Cookie{Name: auth.RefreshTokenCookieName, Value: value}))
		}
		return h.do(http.MethodPost, "/v1/auth/staff/refresh", "", opts...)
	}
	loggedIn := func(t *testing.T) (*harness, string) {
		h := newHarness(t)
		return h, cookieByName(h.login(t), auth.RefreshTokenCookieName).Value
	}

	cases := []struct {
		name, reason string
		setup        func(t *testing.T) (*harness, string)
	}{
		{"missing cookie", "refresh_cookie_missing", func(t *testing.T) (*harness, string) { return newHarness(t), "" }},
		{"unknown token", "refresh_token_not_found", func(t *testing.T) (*harness, string) {
			return newHarness(t), "synthetic-unknown-refresh-token"
		}},
		{"expired", "refresh_token_expired", func(t *testing.T) (*harness, string) {
			h, token := loggedIn(t)
			hash, _ := auth.HashToken(h.cfg.HmacSecretKey, token)
			h.store.mu.Lock()
			h.store.tokens[hash].ExpiresAt = time.Now().Add(-time.Minute)
			h.store.mu.Unlock()
			return h, token
		}},
		{"revoked", "refresh_token_revoked", func(t *testing.T) (*harness, string) {
			h, token := loggedIn(t)
			if res := h.do(http.MethodPost, "/v1/auth/staff/logout", "", withXRW, withCookies(&http.Cookie{Name: auth.RefreshTokenCookieName, Value: token})); res.StatusCode != http.StatusNoContent {
				t.Fatalf("logout: %d", res.StatusCode)
			}
			return h, token
		}},
		{"session version mismatch", "session_version_mismatch", func(t *testing.T) (*harness, string) {
			h, token := loggedIn(t)
			h.staff.mu.Lock()
			h.staff.members[1].SessionVersion++
			h.staff.mu.Unlock()
			return h, token
		}},
		{"missing subject", "subject_not_found", func(t *testing.T) (*harness, string) {
			h, token := loggedIn(t)
			h.staff.mu.Lock()
			delete(h.staff.members, 1)
			h.staff.mu.Unlock()
			return h, token
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h, token := tc.setup(t)
			buf := captureLogs(t)
			res := refreshWith(h, token)
			hash, _ := auth.HashToken(h.cfg.HmacSecretKey, token)
			if token == "" {
				hash = ""
			}
			assertDiagnostic(t, buf, res, invalidSessionBody, tc.reason, token, hash)
			assertCookiesCleared(t, res)
		})
	}
}

func TestRefreshReuseIsLoggedOnce(t *testing.T) {
	h := newHarness(t)
	token := cookieByName(h.login(t), auth.RefreshTokenCookieName).Value
	cookie := withCookies(&http.Cookie{Name: auth.RefreshTokenCookieName, Value: token})
	if res := h.do(http.MethodPost, "/v1/auth/staff/refresh", "", withXRW, cookie); res.StatusCode != http.StatusOK {
		t.Fatalf("first refresh: %d", res.StatusCode)
	}

	buf := captureLogs(t)
	res := h.do(http.MethodPost, "/v1/auth/staff/refresh", "", withXRW, withRequestID, cookie)
	if res.StatusCode != http.StatusUnauthorized || strings.TrimSpace(res.Body) != invalidSessionBody {
		t.Fatalf("expected unchanged 401, got %d %s", res.StatusCode, res.Body)
	}
	reuse := 0
	for _, rec := range logRecords(t, buf) {
		msg, _ := rec["msg"].(string)
		if strings.Contains(msg, "reuse") || rec["reason"] == "refresh_token_reused" {
			reuse++
		}
	}
	if reuse != 1 {
		t.Errorf("expected reuse to be logged exactly once, got %d: %s", reuse, buf.String())
	}
	hash, _ := auth.HashToken(h.cfg.HmacSecretKey, token)
	assertNoLogLeak(t, buf, token, hash)
}

func TestSuccessfulAuthLogsNoDiagnostic(t *testing.T) {
	h := newHarness(t)
	login := h.login(t)
	buf := captureLogs(t)
	if res := h.do(http.MethodGet, "/v1/auth/staff/userinfo", "", withCookies(cookieByName(login, auth.AccessTokenCookieName))); res.StatusCode != http.StatusOK {
		t.Fatalf("userinfo: %d", res.StatusCode)
	}
	if res := h.do(http.MethodPost, "/v1/auth/staff/refresh", "", withXRW, withCookies(cookieByName(login, auth.RefreshTokenCookieName))); res.StatusCode != http.StatusOK {
		t.Fatalf("refresh: %d", res.StatusCode)
	}
	if records := reasonRecords(t, buf); len(records) != 0 {
		t.Errorf("successful requests must not log diagnostics: %v", records)
	}
}
