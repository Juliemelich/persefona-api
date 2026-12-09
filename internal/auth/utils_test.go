package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

var testJwtSecret = strings.Repeat("j", 32)

func TestTokenLifetimesMatchReference(t *testing.T) {
	if DefaultAccessTokenExpiration != 15*time.Minute {
		t.Errorf("access token lifetime must be 15m, got %v", DefaultAccessTokenExpiration)
	}
	if DefaultRefreshTokenExpiration != 7*24*time.Hour {
		t.Errorf("refresh token lifetime must be 7d, got %v", DefaultRefreshTokenExpiration)
	}
}

func TestGenerateRefreshTokenIs32RandomBytes(t *testing.T) {
	a, err := GenerateRefreshToken()
	if err != nil {
		t.Fatal(err)
	}
	b, err := GenerateRefreshToken()
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Fatal("expected distinct refresh tokens")
	}
	raw, err := base64.RawURLEncoding.DecodeString(a)
	if err != nil {
		t.Fatalf("expected raw URL base64, got %v", err)
	}
	if len(raw) != 32 {
		t.Fatalf("expected 32 bytes, got %d", len(raw))
	}
}

func TestHashTokenIsHmacSha256Hex(t *testing.T) {
	key := strings.Repeat("h", 32)
	got, err := HashToken(key, "token")
	if err != nil {
		t.Fatal(err)
	}
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte("token"))
	if want := hex.EncodeToString(mac.Sum(nil)); got != want {
		t.Fatalf("expected %s, got %s", want, got)
	}
	other, _ := HashToken(strings.Repeat("x", 32), "token")
	if other == got {
		t.Fatal("hash must depend on the key")
	}
}

func TestHashPasswordUsesCost12(t *testing.T) {
	hash, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	cost, err := bcrypt.Cost([]byte(hash))
	if err != nil {
		t.Fatal(err)
	}
	if cost != 12 {
		t.Fatalf("expected bcrypt cost 12, got %d", cost)
	}
	if err := VerifyPassword("correct horse battery staple", hash); err != nil {
		t.Fatalf("expected password to verify, got %v", err)
	}
	if err := VerifyPassword("wrong", hash); err == nil {
		t.Fatal("expected wrong password to fail")
	}
}

func TestDummyPasswordHashIsCost12(t *testing.T) {
	cost, err := bcrypt.Cost([]byte(dummyPasswordHash))
	if err != nil {
		t.Fatal(err)
	}
	if cost != 12 {
		t.Fatalf("dummy hash must use cost 12 to equalise timing, got %d", cost)
	}
}

func TestAccessTokenRoundTrip(t *testing.T) {
	now := time.Now()
	token, err := GenerateAccessToken(testJwtSecret, 42, 7, now)
	if err != nil {
		t.Fatal(err)
	}

	parsed, _, err := jwt.NewParser().ParseUnverified(token, jwt.MapClaims{})
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Method.Alg() != "HS256" {
		t.Fatalf("expected HS256, got %s", parsed.Method.Alg())
	}
	exp, _ := parsed.Claims.GetExpirationTime()
	if got := exp.Sub(now.Truncate(time.Second)); got != 15*time.Minute {
		t.Fatalf("expected 15m expiry, got %v", got)
	}

	claims, err := ParseAccessToken(testJwtSecret, token)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if claims.SubjectID != 42 || claims.SessionVersion != 7 {
		t.Fatalf("expected subject 42 at version 7, got %+v", claims)
	}
}

// Tokens issued before session versions existed carry no "sv" claim; they
// parse as version 0, so they stay valid only for accounts still at 0.
func TestParseAccessTokenTreatsMissingSessionVersionAsLegacyZero(t *testing.T) {
	legacy, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": "1", "exp": time.Now().Add(time.Minute).Unix(), "iat": time.Now().Unix(),
	}).SignedString([]byte(testJwtSecret))

	claims, err := ParseAccessToken(testJwtSecret, legacy)
	if err != nil || claims.SubjectID != 1 || claims.SessionVersion != 0 {
		t.Fatalf("expected legacy version 0, got %+v, %v", claims, err)
	}
}

func TestParseAccessTokenRejectsMalformedSessionVersion(t *testing.T) {
	for name, sv := range map[string]any{
		"empty":    "",
		"text":     "abc",
		"negative": "-1",
		"signed":   "+1",
		"spaces":   " 1",
		"overflow": "9223372036854775808",
		"number":   1,
		"null":     nil,
		"bool":     true,
	} {
		t.Run(name, func(t *testing.T) {
			token, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
				"sub": "1", "sv": sv, "exp": time.Now().Add(time.Minute).Unix(),
			}).SignedString([]byte(testJwtSecret))
			if _, err := ParseAccessToken(testJwtSecret, token); !errors.Is(err, ErrUnauthorized) {
				t.Fatalf("expected ErrUnauthorized, got %v", err)
			}
		})
	}
}

func TestParseRefreshTokenSessionVersion(t *testing.T) {
	fields := func(sv *string) map[string]string {
		m := map[string]string{"family": "0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a", "sub": "1", "exp": "1", "created": "1", "ip": "x"}
		if sv != nil {
			m["sv"] = *sv
		}
		return m
	}
	str := func(s string) *string { return &s }

	legacy, err := parseRefreshToken("h", fields(nil))
	if err != nil || legacy.SessionVersion != 0 {
		t.Fatalf("a record without sv must parse as legacy version 0, got %+v, %v", legacy, err)
	}
	current, err := parseRefreshToken("h", fields(str("3")))
	if err != nil || current.SessionVersion != 3 {
		t.Fatalf("expected version 3, got %+v, %v", current, err)
	}
	for _, bad := range []string{"", "x", "-1", "+1", "1.0"} {
		if _, err := parseRefreshToken("h", fields(str(bad))); err == nil {
			t.Errorf("sv %q: a malformed version must fail closed", bad)
		}
	}
}

func TestParseAccessTokenRejectsInvalidTokens(t *testing.T) {
	expired, _ := GenerateAccessToken(testJwtSecret, 1, 0, time.Now().Add(-time.Hour))
	wrongSecret, _ := GenerateAccessToken(strings.Repeat("x", 32), 1, 0, time.Now())
	hs512, _ := jwt.NewWithClaims(jwt.SigningMethodHS512, jwt.MapClaims{
		"sub": "1", "exp": time.Now().Add(time.Minute).Unix(), "iat": time.Now().Unix(),
	}).SignedString([]byte(testJwtSecret))
	none, _ := jwt.NewWithClaims(jwt.SigningMethodNone, jwt.MapClaims{
		"sub": "1", "exp": time.Now().Add(time.Minute).Unix(),
	}).SignedString(jwt.UnsafeAllowNoneSignatureType)
	noExp, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"sub": "1"}).SignedString([]byte(testJwtSecret))
	badSub, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": "abc", "exp": time.Now().Add(time.Minute).Unix(),
	}).SignedString([]byte(testJwtSecret))

	cases := map[string]string{
		"empty":        "",
		"garbage":      "not-a-jwt",
		"expired":      expired,
		"wrong secret": wrongSecret,
		"HS512":        hs512,
		"none":         none,
		"no exp":       noExp,
		"bad sub":      badSub,
	}
	for name, token := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseAccessToken(testJwtSecret, token); !errors.Is(err, ErrUnauthorized) {
				t.Fatalf("expected ErrUnauthorized, got %v", err)
			}
		})
	}
}

func TestLoginThrottleKeyIsStableAndOpaque(t *testing.T) {
	key := strings.Repeat("h", 32)
	a := LoginThrottleKey(key, "admin@example.com", "10.0.0.1")
	if a != LoginThrottleKey(key, "admin@example.com", "10.0.0.1") {
		t.Fatal("expected stable key")
	}
	if strings.Contains(a, "admin") || strings.Contains(a, "10.0.0.1") {
		t.Fatal("throttle key must not contain the raw account or IP")
	}
	if a == LoginThrottleKey(key, "admin@example.com", "10.0.0.2") {
		t.Fatal("key must depend on IP")
	}
	if a == LoginThrottleKey(key, "other@example.com", "10.0.0.1") {
		t.Fatal("key must depend on account")
	}
	// The separator must prevent ambiguous concatenations.
	if LoginThrottleKey(key, "a", "b|c") == LoginThrottleKey(key, "a|b", "c") {
		t.Fatal("key must not be ambiguous")
	}
}
