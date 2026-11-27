package auth

import (
	"context"
	"time"
)

const (
	// MaxFailedLoginAttempts failures within LoginAttemptWindow trigger a block.
	MaxFailedLoginAttempts = 5
	LoginAttemptWindow     = 15 * time.Minute
	LoginBlockDuration     = 15 * time.Minute
)

// LoginThrottle counts failed logins per opaque key (see LoginThrottleKey).
type LoginThrottle interface {
	// Blocked returns the remaining block duration, or 0 if not blocked.
	Blocked(ctx context.Context, key string) (time.Duration, error)
	// RegisterFailure records a failed attempt and starts a block once
	// MaxFailedLoginAttempts is reached within LoginAttemptWindow.
	RegisterFailure(ctx context.Context, key string) error
	// Reset clears the failure counter after a successful login.
	Reset(ctx context.Context, key string) error
}
