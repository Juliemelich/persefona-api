package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strconv"
	"time"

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

	refreshTokenBytes = 32
)

// dummyPasswordHash is a cost-12 bcrypt hash of random bytes. Login compares
// against it when the account does not exist, so unknown accounts take as long
// as wrong passwords.
const dummyPasswordHash = "$2a$12$2QuRhXwmnbUP7EWC0fIr6uy4C4YIiNPNw2OEbwR3TcIT6x6hlFu6G"

// GenerateAccessToken generates an HS256 JWT access token for the staff member.
// jwtSecret should be injected, not read from environment directly
func GenerateAccessToken(jwtSecret string, subjectID int, now time.Time) (string, error) {
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": strconv.Itoa(subjectID),
		"exp": now.Add(DefaultAccessTokenExpiration).Unix(),
		"iat": now.Unix(),
	})

	return token.SignedString([]byte(jwtSecret))
}

// ParseAccessToken validates an HS256 access token and returns its subject.
// Every failure is reported as ErrUnauthorized.
func ParseAccessToken(jwtSecret, tokenString string) (int, error) {
	if tokenString == "" {
		return 0, ErrUnauthorized
	}

	token, err := jwt.Parse(tokenString, func(token *jwt.Token) (any, error) {
		return []byte(jwtSecret), nil
	},
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
	)
	if err != nil || !token.Valid {
		return 0, fmt.Errorf("%w: %w", ErrUnauthorized, err)
	}

	sub, err := token.Claims.GetSubject()
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrUnauthorized, err)
	}

	id, err := strconv.Atoi(sub)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("%w: invalid subject", ErrUnauthorized)
	}

	return id, nil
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
