package staff

import (
	"time"
)

type Staff struct {
	ID int `json:"id"`

	FullName string `json:"full_name"`
	Email    string `json:"email"`
	Password string `json:"-"`
	// SessionVersion is incremented on every password change; tokens issued
	// for an older version are rejected.
	SessionVersion int64 `json:"-"`

	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	DeletedAt *time.Time `json:"deleted_at,omitempty"`
}

// Credentials is the verified credential state a profile change was
// authorized against. Updates apply only while the row still matches it, so
// a request authorized before a concurrent credential change cannot write.
type Credentials struct {
	ID             int
	Email          string
	PasswordHash   string
	SessionVersion int64
}

// CredentialsOf returns the credential snapshot of a loaded staff member.
func CredentialsOf(s *Staff) Credentials {
	return Credentials{ID: s.ID, Email: s.Email, PasswordHash: s.Password, SessionVersion: s.SessionVersion}
}
