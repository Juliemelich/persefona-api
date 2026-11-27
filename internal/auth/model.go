package auth

import (
	"time"

	"github.com/google/uuid"
)

// RefreshToken is the persisted state of a refresh token. Only the HMAC of the
// token is stored; the raw value exists solely in the client's cookie.
type RefreshToken struct {
	TokenHash     string
	TokenFamilyId uuid.UUID

	SubjectId int

	// RevokedAt is set when the token has been rotated.
	RevokedAt *time.Time
	ExpiresAt time.Time

	CreatedAt   time.Time
	CreatedByIp string
}
