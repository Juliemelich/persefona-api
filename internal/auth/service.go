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
	// ErrCurrentPasswordInvalid is returned when a profile change presents a
	// wrong current password. It is not an authentication failure of the
	// session itself (the HTTP layer answers 403, not 401).
	ErrCurrentPasswordInvalid = errors.New("current password invalid")
)

// Typed causes of authentication failures. Access-token causes are wrapped
// in ErrUnauthorized and refresh causes in the matching ErrRefreshToken*
// error, so existing errors.Is checks and HTTP mapping are unchanged. They
// only select a fixed diagnostic label (see unauthorizedReason).
var (
	ErrAccessTokenMissing   = errors.New("access token missing")
	ErrAccessTokenSignature = errors.New("access token signature invalid")
	ErrAccessTokenExpired   = errors.New("access token expired")
	ErrAccessTokenMalformed = errors.New("access token malformed")
	ErrAccessTokenInvalid   = errors.New("access token invalid")
	ErrRefreshTokenMissing  = errors.New("refresh token missing")
	// ErrSessionVersionMismatch: the token was issued for an older staff
	// session version (e.g. before a password change).
	ErrSessionVersionMismatch = errors.New("session version mismatch")
	// ErrSubjectNotFound: the token's staff account no longer exists.
	ErrSubjectNotFound = errors.New("subject not found")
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
	// ChangeEmail and ChangePassword write only while the account still
	// matches current (staff.ErrCredentialsChanged otherwise) and audit the
	// change in the same transaction.
	ChangeEmail(ctx context.Context, current staff.Credentials, email string) (*staff.Staff, error)
	ChangePassword(ctx context.Context, current staff.Credentials, passwordHash string) (*staff.Staff, error)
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
	refreshToken, record, err := s.createFamily(ctx, member.ID, member.SessionVersion, clientIP, now)
	if err != nil {
		return nil, err
	}

	// Revalidate: a password change committed after the account was read
	// must not leave this login with a session. The tokens carry the
	// snapshot version either way, so a later change still rejects them.
	current, err := s.staffSvc.GetByID(ctx, member.ID)
	if err != nil || current.SessionVersion != member.SessionVersion {
		s.discardFamily(ctx, record.TokenFamilyId)
		if err != nil && !errors.Is(err, staff.ErrUserNotFound) {
			return nil, err
		}
		return nil, ErrInvalidCredentials
	}

	return s.newSession(member, refreshToken, record.ExpiresAt, member.SessionVersion, now)
}

// Refresh rotates a refresh token within its family and issues a new access
// token. Presenting an already rotated token outside the grace period revokes
// the whole family.
func (s *Service) Refresh(ctx context.Context, refreshToken, clientIP string) (*Session, error) {
	if refreshToken == "" {
		return nil, fmt.Errorf("%w: %w", ErrRefreshTokenNotFound, ErrRefreshTokenMissing)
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
			return nil, fmt.Errorf("%w: %w", ErrRefreshTokenNotFound, ErrSubjectNotFound)
		}
		return nil, err
	}

	// The record keeps the version it was issued for; after a password
	// change it no longer matches and the whole family is revoked.
	if rotated.SessionVersion != member.SessionVersion {
		s.discardFamily(ctx, rotated.TokenFamilyId)
		return nil, fmt.Errorf("%w: %w", ErrRefreshTokenRevoked, ErrSessionVersionMismatch)
	}

	return s.newSession(member, nextToken, rotated.ExpiresAt, rotated.SessionVersion, now)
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
// staff member it was issued to. The token's session version must equal the
// account's current one, so a password change rejects older tokens at once.
// The returned member is the credential snapshot profile changes verify
// against.
func (s *Service) AuthenticateAccessToken(ctx context.Context, accessToken string) (*staff.Staff, error) {
	claims, err := ParseAccessToken(s.config.JwtSecret, accessToken)
	if err != nil {
		return nil, err
	}

	member, err := s.staffSvc.GetByID(ctx, claims.SubjectID)
	if err != nil {
		if errors.Is(err, staff.ErrUserNotFound) {
			return nil, fmt.Errorf("%w: %w", ErrUnauthorized, ErrSubjectNotFound)
		}
		return nil, err
	}

	if claims.SessionVersion != member.SessionVersion {
		return nil, fmt.Errorf("%w: %w", ErrUnauthorized, ErrSessionVersionMismatch)
	}

	return member, nil
}

// ChangeEmail changes the email of the authenticated member after verifying
// the current password (also for an unchanged address, which then writes
// nothing). Sessions stay valid.
func (s *Service) ChangeEmail(ctx context.Context, member *staff.Staff, email, currentPassword, clientIP string) (*staff.Staff, error) {
	if err := s.verifyCurrentPassword(ctx, member, currentPassword, clientIP); err != nil {
		return nil, err
	}

	if staff.NormalizeEmail(email) == staff.NormalizeEmail(member.Email) {
		return member, nil
	}

	return s.staffSvc.ChangeEmail(ctx, staff.CredentialsOf(member), email)
}

// ChangePassword changes the password of the authenticated member after
// verifying the current one, increments the session version (ending every
// other session) and returns a fresh session for the caller.
//
// The caller's new refresh family is prepared and stored at the new version
// before the database write, so a committed change always has a usable
// session; its raw token is only returned after the commit. If preparing it
// fails nothing is written and the old credentials stay valid. If the write
// fails or loses a race, only this prepared family is revoked; families of
// other requests are never touched.
func (s *Service) ChangePassword(ctx context.Context, member *staff.Staff, currentPassword, newPassword, clientIP string) (*Session, error) {
	if err := s.verifyCurrentPassword(ctx, member, currentPassword, clientIP); err != nil {
		return nil, err
	}

	passwordHash, err := HashPassword(newPassword)
	if err != nil {
		return nil, fmt.Errorf("hash password: %w", err)
	}

	now := s.now()
	nextVersion := member.SessionVersion + 1
	refreshToken, record, err := s.createFamily(ctx, member.ID, nextVersion, clientIP, now)
	if err != nil {
		return nil, err
	}

	updated, err := s.staffSvc.ChangePassword(ctx, staff.CredentialsOf(member), passwordHash)
	if err != nil {
		s.discardFamily(ctx, record.TokenFamilyId)
		return nil, err
	}
	if updated.SessionVersion != nextVersion {
		s.discardFamily(ctx, record.TokenFamilyId)
		return nil, fmt.Errorf("unexpected session version after password change")
	}

	session, err := s.newSession(updated, refreshToken, record.ExpiresAt, nextVersion, now)
	if err != nil {
		s.discardFamily(ctx, record.TokenFamilyId)
		return nil, err
	}
	return session, nil
}

// verifyCurrentPassword checks a profile change's current password using the
// login throttle: the same key (the account's current normalized email and
// the client IP), counter, limit and block. It fails closed when the throttle
// is unavailable.
func (s *Service) verifyCurrentPassword(ctx context.Context, member *staff.Staff, password, clientIP string) error {
	throttleKey := LoginThrottleKey(s.config.HmacSecretKey, staff.NormalizeEmail(member.Email), clientIP)

	retryAfter, err := s.throttle.Blocked(ctx, throttleKey)
	if err != nil {
		return fmt.Errorf("check login throttle: %w", err)
	}
	if retryAfter > 0 {
		return &TooManyAttemptsError{RetryAfter: retryAfter}
	}

	if len(password) > MaxPasswordBytes || VerifyPassword(password, member.Password) != nil {
		if err := s.throttle.RegisterFailure(ctx, throttleKey); err != nil {
			return fmt.Errorf("register login failure: %w", err)
		}
		return ErrCurrentPasswordInvalid
	}

	if err := s.throttle.Reset(ctx, throttleKey); err != nil {
		slog.With("service", "auth").With("error", err).Warn("failed to reset login throttle")
	}
	return nil
}

// createFamily stores the first token of a new refresh family for the
// subject at the given session version.
func (s *Service) createFamily(ctx context.Context, subjectID int, sessionVersion int64, clientIP string, now time.Time) (string, RefreshToken, error) {
	refreshToken, refreshHash, err := s.newRefreshToken()
	if err != nil {
		return "", RefreshToken{}, err
	}

	record := RefreshToken{
		TokenHash:      refreshHash,
		TokenFamilyId:  uuid.New(),
		SubjectId:      subjectID,
		SessionVersion: sessionVersion,
		ExpiresAt:      now.Add(DefaultRefreshTokenExpiration),
		CreatedAt:      now,
		CreatedByIp:    clientIP,
	}
	if err := s.store.Create(ctx, record); err != nil {
		return "", RefreshToken{}, fmt.Errorf("create refresh token: %w", err)
	}
	return refreshToken, record, nil
}

// discardFamily revokes a family this request created and never handed out.
// It runs even if the request was canceled; failures are only logged because
// the raw token was never exposed.
func (s *Service) discardFamily(ctx context.Context, familyID uuid.UUID) {
	if err := s.store.RevokeFamily(context.WithoutCancel(ctx), familyID); err != nil {
		slog.With("service", "auth").With("error", err).Error("failed to revoke token family")
	}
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

func (s *Service) newSession(member *staff.Staff, refreshToken string, refreshExpiresAt time.Time, sessionVersion int64, now time.Time) (*Session, error) {
	accessToken, err := GenerateAccessToken(s.config.JwtSecret, member.ID, sessionVersion, now)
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
