package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/Juliemelich/persefona-api/internal/config"
	"github.com/Juliemelich/persefona-api/internal/staff"
)

var (
	ErrInvalidCredentials   = errors.New("invalid credentials")
	ErrTooManyLoginAttempts = errors.New("too many login attempts")
	ErrUnauthorized         = errors.New("unauthorized")
	ErrRefreshTokenNotFound = errors.New("refresh token not found")
	ErrRefreshTokenExpired  = errors.New("refresh token expired")
	ErrRefreshTokenRevoked  = errors.New("refresh token revoked")
	ErrRefreshTokenReused   = errors.New("refresh token reused")
)

// TooManyAttemptsError is returned while a login throttle block is active.
type TooManyAttemptsError struct {
	RetryAfter time.Duration
}

func (e *TooManyAttemptsError) Error() string { return ErrTooManyLoginAttempts.Error() }

func (e *TooManyAttemptsError) Unwrap() error { return ErrTooManyLoginAttempts }

type StaffService interface {
	GetByEmail(ctx context.Context, email string) (*staff.Staff, error)
	GetByID(ctx context.Context, id int) (*staff.Staff, error)
}

// Session is the result of a successful login or refresh. The raw tokens are
// only ever handed to the HTTP layer to be set as cookies.
type Session struct {
	Staff            *staff.Staff
	IssuedAt         time.Time
	AccessToken      string
	AccessExpiresAt  time.Time
	RefreshToken     string
	RefreshExpiresAt time.Time
}

type Service struct {
	config   *config.Config
	staffSvc StaffService
	store    RefreshTokenStore
	throttle LoginThrottle
	now      func() time.Time
}

func NewService(config *config.Config, staffSvc StaffService, store RefreshTokenStore, throttle LoginThrottle) *Service {
	return &Service{
		config:   config,
		staffSvc: staffSvc,
		store:    store,
		throttle: throttle,
		now:      time.Now,
	}
}

// Login authenticates a staff member. Unknown accounts and wrong passwords
// both return ErrInvalidCredentials after equivalent work, and both count
// towards the per-account+IP throttle.
func (s *Service) Login(ctx context.Context, email, password, clientIP string) (*Session, error) {
	throttleKey := LoginThrottleKey(s.config.HmacSecretKey, staff.NormalizeEmail(email), clientIP)

	retryAfter, err := s.throttle.Blocked(ctx, throttleKey)
	if err != nil {
		return nil, fmt.Errorf("check login throttle: %w", err)
	}
	if retryAfter > 0 {
		return nil, &TooManyAttemptsError{RetryAfter: retryAfter}
	}

	member, err := s.staffSvc.GetByEmail(ctx, email)
	if err != nil && !errors.Is(err, staff.ErrUserNotFound) {
		return nil, err
	}

	passwordHash := dummyPasswordHash
	if member != nil {
		passwordHash = member.Password
	}
	verifyErr := VerifyPassword(password, passwordHash)

	if member == nil || verifyErr != nil || len(password) > MaxPasswordBytes {
		if err := s.throttle.RegisterFailure(ctx, throttleKey); err != nil {
			return nil, fmt.Errorf("register login failure: %w", err)
		}
		return nil, ErrInvalidCredentials
	}

	if err := s.throttle.Reset(ctx, throttleKey); err != nil {
		slog.With("service", "auth").With("error", err).Warn("failed to reset login throttle")
	}

	now := s.now()
	refreshToken, refreshHash, err := s.newRefreshToken()
	if err != nil {
		return nil, err
	}

	record := RefreshToken{
		TokenHash:     refreshHash,
		TokenFamilyId: uuid.New(),
		SubjectId:     member.ID,
		ExpiresAt:     now.Add(DefaultRefreshTokenExpiration),
		CreatedAt:     now,
		CreatedByIp:   clientIP,
	}
	if err := s.store.Create(ctx, record); err != nil {
		return nil, fmt.Errorf("create refresh token: %w", err)
	}

	return s.newSession(member, refreshToken, record.ExpiresAt, now)
}

// Refresh rotates a refresh token within its family and issues a new access
// token. Presenting an already rotated token outside the grace period revokes
// the whole family.
func (s *Service) Refresh(ctx context.Context, refreshToken, clientIP string) (*Session, error) {
	if refreshToken == "" {
		return nil, ErrRefreshTokenNotFound
	}

	oldHash, err := HashToken(s.config.HmacSecretKey, refreshToken)
	if err != nil {
		return nil, err
	}

	now := s.now()
	nextToken, nextHash, err := s.newRefreshToken()
	if err != nil {
		return nil, err
	}

	rotated, err := s.store.Rotate(ctx, oldHash, RefreshToken{
		TokenHash:   nextHash,
		ExpiresAt:   now.Add(DefaultRefreshTokenExpiration),
		CreatedAt:   now,
		CreatedByIp: clientIP,
	}, now)
	if err != nil {
		if errors.Is(err, ErrRefreshTokenReused) {
			slog.With("service", "auth").Warn("refresh token reuse detected, token family revoked")
		}
		return nil, err
	}

	member, err := s.staffSvc.GetByID(ctx, rotated.SubjectId)
	if err != nil {
		if errors.Is(err, staff.ErrUserNotFound) {
			if err := s.store.RevokeFamily(ctx, rotated.TokenFamilyId); err != nil {
				slog.With("service", "auth").With("error", err).Error("failed to revoke token family")
			}
			return nil, ErrRefreshTokenNotFound
		}
		return nil, err
	}

	return s.newSession(member, nextToken, rotated.ExpiresAt, now)
}

// Logout revokes the refresh-token family of the given token. It is a no-op
// for empty or unknown tokens.
func (s *Service) Logout(ctx context.Context, refreshToken string) error {
	if refreshToken == "" {
		return nil
	}

	tokenHash, err := HashToken(s.config.HmacSecretKey, refreshToken)
	if err != nil {
		return err
	}

	return s.store.RevokeFamilyByTokenHash(ctx, tokenHash)
}

// AuthenticateAccessToken validates an access token and loads the active
// staff member it was issued to.
func (s *Service) AuthenticateAccessToken(ctx context.Context, accessToken string) (*staff.Staff, error) {
	staffID, err := ParseAccessToken(s.config.JwtSecret, accessToken)
	if err != nil {
		return nil, err
	}

	member, err := s.staffSvc.GetByID(ctx, staffID)
	if err != nil {
		if errors.Is(err, staff.ErrUserNotFound) {
			return nil, ErrUnauthorized
		}
		return nil, err
	}

	return member, nil
}

func (s *Service) newRefreshToken() (token, hash string, err error) {
	token, err = GenerateRefreshToken()
	if err != nil {
		return "", "", fmt.Errorf("generate refresh token: %w", err)
	}

	hash, err = HashToken(s.config.HmacSecretKey, token)
	if err != nil {
		return "", "", fmt.Errorf("hash refresh token: %w", err)
	}

	return token, hash, nil
}

func (s *Service) newSession(member *staff.Staff, refreshToken string, refreshExpiresAt, now time.Time) (*Session, error) {
	accessToken, err := GenerateAccessToken(s.config.JwtSecret, member.ID, now)
	if err != nil {
		return nil, fmt.Errorf("generate access token: %w", err)
	}

	return &Session{
		Staff:            member,
		IssuedAt:         now,
		AccessToken:      accessToken,
		AccessExpiresAt:  now.Add(DefaultAccessTokenExpiration),
		RefreshToken:     refreshToken,
		RefreshExpiresAt: refreshExpiresAt,
	}, nil
}
