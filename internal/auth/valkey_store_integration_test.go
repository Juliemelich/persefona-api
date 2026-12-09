//go:build integration

package auth

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	vk "github.com/valkey-io/valkey-go"
)

// Run with: VALKEY_ADDRESS=localhost:6380 go test -tags integration ./internal/auth/...
func newValkeyClient(t *testing.T) vk.Client {
	t.Helper()
	addr := os.Getenv("VALKEY_ADDRESS")
	if addr == "" {
		t.Skip("VALKEY_ADDRESS not set")
	}
	client, err := vk.NewClient(vk.ClientOption{InitAddress: []string{addr}})
	if err != nil {
		t.Fatalf("valkey: %v", err)
	}
	t.Cleanup(client.Close)
	return client
}

func TestValkeyRefreshTokenStoreRotation(t *testing.T) {
	ctx := context.Background()
	store := NewValkeyRefreshTokenStore(newValkeyClient(t))
	now := time.Now()

	first := RefreshToken{
		TokenHash:     uuid.NewString(),
		TokenFamilyId: uuid.New(),
		SubjectId:     1,
		ExpiresAt:     now.Add(DefaultRefreshTokenExpiration),
		CreatedAt:     now,
		CreatedByIp:   "127.0.0.1",
	}
	if err := store.Create(ctx, first); err != nil {
		t.Fatal(err)
	}

	second := RefreshToken{TokenHash: uuid.NewString(), ExpiresAt: now.Add(DefaultRefreshTokenExpiration), CreatedAt: now}
	rotated, err := store.Rotate(ctx, first.TokenHash, second, now)
	if err != nil {
		t.Fatalf("rotate: %v", err)
	}
	if rotated.TokenFamilyId != first.TokenFamilyId || rotated.SubjectId != 1 {
		t.Fatalf("unexpected rotated token %+v", rotated)
	}

	reuse := RefreshToken{TokenHash: uuid.NewString(), ExpiresAt: now.Add(DefaultRefreshTokenExpiration), CreatedAt: now}
	if _, err := store.Rotate(ctx, first.TokenHash, reuse, now.Add(2*time.Minute)); !errors.Is(err, ErrRefreshTokenReused) {
		t.Fatalf("expected reuse, got %v", err)
	}

	third := RefreshToken{TokenHash: uuid.NewString(), ExpiresAt: now.Add(DefaultRefreshTokenExpiration), CreatedAt: now}
	if _, err := store.Rotate(ctx, second.TokenHash, third, now.Add(2*time.Minute)); !errors.Is(err, ErrRefreshTokenRevoked) {
		t.Fatalf("expected revoked family, got %v", err)
	}

	if _, err := store.Rotate(ctx, uuid.NewString(), third, now); !errors.Is(err, ErrRefreshTokenNotFound) {
		t.Fatalf("expected not found, got %v", err)
	}
}

// The session version is stored with the record and inherited by rotation;
// the caller's value for the next token is ignored, so it can never upgrade.
func TestValkeyRefreshTokenStoreKeepsSessionVersionAcrossRotation(t *testing.T) {
	ctx := context.Background()
	client := newValkeyClient(t)
	store := NewValkeyRefreshTokenStore(client)
	now := time.Now()

	first := RefreshToken{
		TokenHash: uuid.NewString(), TokenFamilyId: uuid.New(), SubjectId: 1, SessionVersion: 4,
		ExpiresAt: now.Add(time.Hour), CreatedAt: now,
	}
	if err := store.Create(ctx, first); err != nil {
		t.Fatal(err)
	}
	next := RefreshToken{TokenHash: uuid.NewString(), SessionVersion: 99, ExpiresAt: now.Add(time.Hour), CreatedAt: now}
	rotated, err := store.Rotate(ctx, first.TokenHash, next, now)
	if err != nil || rotated.SessionVersion != 4 {
		t.Fatalf("expected the rotated record to keep version 4, got %+v, %v", rotated, err)
	}
	stored, err := client.Do(ctx, client.B().Hget().Key(refreshTokenKey(next.TokenHash)).Field("sv").Build()).ToString()
	if err != nil || stored != "4" {
		t.Fatalf("expected sv=4 stored, got %q, %v", stored, err)
	}

	// A legacy record without sv rotates as version 0; a malformed one fails.
	legacy := RefreshToken{TokenHash: uuid.NewString(), TokenFamilyId: uuid.New(), SubjectId: 1, ExpiresAt: now.Add(time.Hour), CreatedAt: now}
	if err := store.Create(ctx, legacy); err != nil {
		t.Fatal(err)
	}
	if err := client.Do(ctx, client.B().Hdel().Key(refreshTokenKey(legacy.TokenHash)).Field("sv").Build()).Error(); err != nil {
		t.Fatal(err)
	}
	legacyNext := RefreshToken{TokenHash: uuid.NewString(), ExpiresAt: now.Add(time.Hour), CreatedAt: now}
	if rotated, err := store.Rotate(ctx, legacy.TokenHash, legacyNext, now); err != nil || rotated.SessionVersion != 0 {
		t.Fatalf("expected legacy version 0, got %+v, %v", rotated, err)
	}

	malformed := RefreshToken{TokenHash: uuid.NewString(), TokenFamilyId: uuid.New(), SubjectId: 1, ExpiresAt: now.Add(time.Hour), CreatedAt: now}
	if err := store.Create(ctx, malformed); err != nil {
		t.Fatal(err)
	}
	if err := client.Do(ctx, client.B().Hset().Key(refreshTokenKey(malformed.TokenHash)).FieldValue().FieldValue("sv", "x").Build()).Error(); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Rotate(ctx, malformed.TokenHash, RefreshToken{TokenHash: uuid.NewString(), ExpiresAt: now.Add(time.Hour), CreatedAt: now}, now); err == nil {
		t.Fatal("a malformed session version must fail closed")
	}
}

func TestValkeyRefreshTokenStoreLogout(t *testing.T) {
	ctx := context.Background()
	store := NewValkeyRefreshTokenStore(newValkeyClient(t))
	now := time.Now()

	token := RefreshToken{
		TokenHash:     uuid.NewString(),
		TokenFamilyId: uuid.New(),
		SubjectId:     1,
		ExpiresAt:     now.Add(DefaultRefreshTokenExpiration),
		CreatedAt:     now,
	}
	if err := store.Create(ctx, token); err != nil {
		t.Fatal(err)
	}
	if err := store.RevokeFamilyByTokenHash(ctx, token.TokenHash); err != nil {
		t.Fatal(err)
	}
	next := RefreshToken{TokenHash: uuid.NewString(), ExpiresAt: now.Add(time.Hour), CreatedAt: now}
	if _, err := store.Rotate(ctx, token.TokenHash, next, now); !errors.Is(err, ErrRefreshTokenRevoked) {
		t.Fatalf("expected revoked, got %v", err)
	}
	if err := store.RevokeFamilyByTokenHash(ctx, uuid.NewString()); err != nil {
		t.Fatalf("unknown token must be a no-op, got %v", err)
	}
}

func TestValkeyLoginThrottle(t *testing.T) {
	ctx := context.Background()
	throttle := NewValkeyLoginThrottle(newValkeyClient(t))
	key := uuid.NewString()

	for i := 1; i < MaxFailedLoginAttempts; i++ {
		if err := throttle.RegisterFailure(ctx, key); err != nil {
			t.Fatal(err)
		}
		if d, err := throttle.Blocked(ctx, key); err != nil || d != 0 {
			t.Fatalf("attempt %d: expected not blocked, got %v %v", i, d, err)
		}
	}

	if err := throttle.RegisterFailure(ctx, key); err != nil {
		t.Fatal(err)
	}
	d, err := throttle.Blocked(ctx, key)
	if err != nil || d <= 0 || d > LoginBlockDuration {
		t.Fatalf("expected active block, got %v %v", d, err)
	}

	other := uuid.NewString()
	_ = throttle.RegisterFailure(ctx, other)
	if err := throttle.Reset(ctx, other); err != nil {
		t.Fatal(err)
	}
}
