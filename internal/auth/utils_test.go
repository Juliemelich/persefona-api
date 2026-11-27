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
	token, err := GenerateAccessToken(testJwtSecret, 42, now)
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

	id, err := ParseAccessToken(testJwtSecret, token)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if id != 42 {
		t.Fatalf("expected subject 42, got %d", id)
	}
}

func TestParseAccessTokenRejectsInvalidTokens(t *testing.T) {
	expired, _ := GenerateAccessToken(testJwtSecret, 1, time.Now().Add(-time.Hour))
	wrongSecret, _ := GenerateAccessToken(strings.Repeat("x", 32), 1, time.Now())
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
