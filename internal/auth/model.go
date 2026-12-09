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
	// SessionVersion is the staff session version the family was issued
	// for. Rotation copies it unchanged; records stored before versions
	// existed read as 0.
	SessionVersion int64

	// RevokedAt is set when the token has been rotated.
	RevokedAt *time.Time
	ExpiresAt time.Time

	CreatedAt   time.Time
	CreatedByIp string
}
