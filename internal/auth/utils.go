package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

const (
	// DefaultAccessTokenExpiration is the default expiration time for access tokens
	DefaultAccessTokenExpiration = 15 * time.Minute
	// DefaultRefreshTokenExpiration is the default expiration time for refresh tokens
	DefaultRefreshTokenExpiration = 7 * 24 * time.Hour

	// BcryptCost is the bcrypt work factor for staff passwords.
	BcryptCost = 12
	// MaxPasswordBytes is bcrypt's input limit; longer passwords are rejected
	// rather than silently truncated.
	MaxPasswordBytes = 72
	// MinPasswordRunes is the minimum length of a new password in Unicode
	// code points, matching the bootstrap command.
	MinPasswordRunes = 12

	refreshTokenBytes = 32
)

var (
	ErrPasswordTooShort = errors.New("password too short")
	ErrPasswordTooLong  = errors.New("password too long")
)

// dummyPasswordHash is a cost-12 bcrypt hash of random bytes. Login compares
// against it when the account does not exist, so unknown accounts take as long
// as wrong passwords.
const dummyPasswordHash = "$2a$12$2QuRhXwmnbUP7EWC0fIr6uy4C4YIiNPNw2OEbwR3TcIT6x6hlFu6G"

// sessionVersionClaim carries the staff session version as a decimal string,
// so it round-trips exactly (JSON numbers decode as float64).
const sessionVersionClaim = "sv"

// AccessClaims are the validated claims of an access token.
type AccessClaims struct {
	SubjectID int
	// SessionVersion is 0 for legacy tokens issued without the claim.
	SessionVersion int64
}

// GenerateAccessToken generates an HS256 JWT access token for the staff member
// at the given session version.
// jwtSecret should be injected, not read from environment directly
func GenerateAccessToken(jwtSecret string, subjectID int, sessionVersion int64, now time.Time) (string, error) {
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub":               strconv.Itoa(subjectID),
		sessionVersionClaim: strconv.FormatInt(sessionVersion, 10),
		"exp":               now.Add(DefaultAccessTokenExpiration).Unix(),
		"iat":               now.Unix(),
	})

	return token.SignedString([]byte(jwtSecret))
}

// ParseAccessToken validates an HS256 access token and returns its claims.
// A missing session version is a legacy token (version 0); a present but
// malformed one is rejected. Every failure is reported as ErrUnauthorized
// wrapping one typed cause (ErrAccessToken*); the library error is not kept.
func ParseAccessToken(jwtSecret, tokenString string) (AccessClaims, error) {
	if tokenString == "" {
		return AccessClaims{}, unauthorized(ErrAccessTokenMissing)
	}

	claims := jwt.MapClaims{}
	token, err := jwt.ParseWithClaims(tokenString, claims, func(token *jwt.Token) (any, error) {
		return []byte(jwtSecret), nil
	},
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
	)
	switch {
	case err == nil && token.Valid:
	case errors.Is(err, jwt.ErrTokenSignatureInvalid):
		return AccessClaims{}, unauthorized(ErrAccessTokenSignature)
	case errors.Is(err, jwt.ErrTokenExpired):
		return AccessClaims{}, unauthorized(ErrAccessTokenExpired)
	case errors.Is(err, jwt.ErrTokenMalformed):
		return AccessClaims{}, unauthorized(ErrAccessTokenMalformed)
	default:
		return AccessClaims{}, unauthorized(ErrAccessTokenInvalid)
	}

	sub, err := claims.GetSubject()
	if err != nil {
		return AccessClaims{}, unauthorized(ErrAccessTokenInvalid)
	}

	id, err := strconv.Atoi(sub)
	if err != nil || id <= 0 {
		return AccessClaims{}, unauthorized(ErrAccessTokenInvalid)
	}

	var version int64
	if raw, ok := claims[sessionVersionClaim]; ok {
		s, isString := raw.(string)
		if !isString {
			return AccessClaims{}, unauthorized(ErrAccessTokenInvalid)
		}
		if version, err = parseSessionVersion(s); err != nil {
			return AccessClaims{}, unauthorized(ErrAccessTokenInvalid)
		}
	}

	return AccessClaims{SubjectID: id, SessionVersion: version}, nil
}

var errInvalidSessionVersion = errors.New("invalid session version")

// parseSessionVersion accepts only a canonical non-negative decimal (digits,
// no sign or whitespace) that fits in int64.
func parseSessionVersion(s string) (int64, error) {
	if s == "" {
		return 0, errInvalidSessionVersion
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, errInvalidSessionVersion
		}
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, errInvalidSessionVersion
	}
	return v, nil
}

// ValidateNewPassword enforces the account password policy: at least
// MinPasswordRunes Unicode code points and at most MaxPasswordBytes bytes.
// The password is never trimmed or normalized.
func ValidateNewPassword(password string) error {
	switch {
	case utf8.RuneCountInString(password) < MinPasswordRunes:
		return ErrPasswordTooShort
	case len(password) > MaxPasswordBytes:
		return ErrPasswordTooLong
	}
	return nil
}

// GenerateRefreshToken creates a secure random refresh token string
func GenerateRefreshToken() (refreshToken string, err error) {
	bytes := make([]byte, refreshTokenBytes)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}

	refreshToken = base64.RawURLEncoding.EncodeToString(bytes)
	return refreshToken, nil
}

// HashToken hashes the refresh token for secure storage
func HashToken(hmacSecretKey, refreshToken string) (string, error) {
	hasher := hmac.New(sha256.New, []byte(hmacSecretKey))
	if _, err := hasher.Write([]byte(refreshToken)); err != nil {
		return "", err
	}

	hashBytes := hasher.Sum(nil)
	tokenHash := hex.EncodeToString(hashBytes)
	return tokenHash, nil
}

// LoginThrottleKey derives an opaque throttle key from the normalized account
// and client IP so neither is stored in Valkey in plain text.
func LoginThrottleKey(hmacSecretKey, normalizedEmail, clientIP string) string {
	hasher := hmac.New(sha256.New, []byte(hmacSecretKey))
	// Length-prefix the account so "a" + "b|c" cannot collide with "a|b" + "c".
	_, _ = fmt.Fprintf(hasher, "login:%d:%s|%s", len(normalizedEmail), normalizedEmail, clientIP)
	return hex.EncodeToString(hasher.Sum(nil))
}

// HashPassword hashes a password using bcrypt.
func HashPassword(password string) (string, error) {
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(password), BcryptCost)
	if err != nil {
		return "", err
	}

	return string(hashedPassword), nil
}

// VerifyPassword verifies a password using bcrypt.
func VerifyPassword(password, hash string) error {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
}
