package auth

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// refreshReuseGracePeriod allows a just-rotated token to be presented again
// (e.g. concurrent refreshes from two tabs) without being treated as reuse.
const refreshReuseGracePeriod = time.Minute

// RefreshTokenStore persists refresh-token families. Implementations must make
// Rotate atomic with respect to concurrent rotations of the same token.
type RefreshTokenStore interface {
	// Create stores a new token (first token of a family).
	Create(ctx context.Context, token RefreshToken) error
	// Rotate validates the token identified by oldHash with evaluateRefresh,
	// marks it rotated and stores next in the same family for the same subject.
	// On ErrRefreshTokenReused the whole family is revoked.
	Rotate(ctx context.Context, oldHash string, next RefreshToken, now time.Time) (*RefreshToken, error)
	// RevokeFamily revokes every token in the family.
	RevokeFamily(ctx context.Context, familyID uuid.UUID) error
	// RevokeFamilyByTokenHash revokes the family of the given token, if it exists.
	RevokeFamilyByTokenHash(ctx context.Context, tokenHash string) error
}

// evaluateRefresh decides whether a stored token may be rotated.
func evaluateRefresh(token *RefreshToken, familyRevoked bool, now time.Time) error {
	if token == nil {
		return ErrRefreshTokenNotFound
	}

	if familyRevoked {
		return ErrRefreshTokenRevoked
	}

	if !now.Before(token.ExpiresAt) {
		return ErrRefreshTokenExpired
	}

	if token.RevokedAt != nil && token.RevokedAt.Before(now.Add(-refreshReuseGracePeriod)) {
		return ErrRefreshTokenReused
	}

	return nil
}
