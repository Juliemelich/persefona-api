package auth

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestEvaluateRefresh(t *testing.T) {
	now := time.Now()
	revokedJustNow := now.Add(-10 * time.Second)
	revokedLongAgo := now.Add(-2 * time.Minute)

	active := func() *RefreshToken {
		return &RefreshToken{
			TokenHash:     "h",
			TokenFamilyId: uuid.New(),
			SubjectId:     1,
			ExpiresAt:     now.Add(time.Hour),
		}
	}

	cases := []struct {
		name          string
		token         func() *RefreshToken
		familyRevoked bool
		want          error
	}{
		{"active token", active, false, nil},
		{"unknown token", func() *RefreshToken { return nil }, false, ErrRefreshTokenNotFound},
		{"revoked family", active, true, ErrRefreshTokenRevoked},
		{"expired", func() *RefreshToken { t := active(); t.ExpiresAt = now; return t }, false, ErrRefreshTokenExpired},
		{"rotated within grace period", func() *RefreshToken { t := active(); t.RevokedAt = &revokedJustNow; return t }, false, nil},
		{"reused after grace period", func() *RefreshToken { t := active(); t.RevokedAt = &revokedLongAgo; return t }, false, ErrRefreshTokenReused},
		{"revoked family wins over grace", func() *RefreshToken { t := active(); t.RevokedAt = &revokedJustNow; return t }, true, ErrRefreshTokenRevoked},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := evaluateRefresh(tc.token(), tc.familyRevoked, now); !errors.Is(err, tc.want) {
				t.Fatalf("expected %v, got %v", tc.want, err)
			}
		})
	}
}
