package auth

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	vk "github.com/valkey-io/valkey-go"
)

const (
	keyPrefix = "persefona:auth:"

	maxRotateAttempts = 3
)

var errRotateConflict = errors.New("refresh token rotation conflict")

func refreshTokenKey(tokenHash string) string { return keyPrefix + "refresh:" + tokenHash }

func familyRevokedKey(familyID uuid.UUID) string {
	return keyPrefix + "refresh_family_revoked:" + familyID.String()
}

func loginFailuresKey(key string) string { return keyPrefix + "login_failures:" + key }

func loginBlockedKey(key string) string { return keyPrefix + "login_blocked:" + key }

// ValkeyRefreshTokenStore keeps refresh-token family state in Valkey. Each
// token is a hash that expires with the token; a revoked family is a flag key
// that outlives every token issued before the revocation.
type ValkeyRefreshTokenStore struct {
	client vk.Client
}

func NewValkeyRefreshTokenStore(client vk.Client) *ValkeyRefreshTokenStore {
	return &ValkeyRefreshTokenStore{client: client}
}

func (s *ValkeyRefreshTokenStore) Create(ctx context.Context, token RefreshToken) error {
	return firstError(s.client.DoMulti(ctx, writeTokenCmds(s.client, token)...))
}

func firstError(resps []vk.ValkeyResult) error {
	for _, resp := range resps {
		if err := resp.Error(); err != nil {
			return err
		}
	}
	return nil
}

func (s *ValkeyRefreshTokenStore) Rotate(ctx context.Context, oldHash string, next RefreshToken, now time.Time) (*RefreshToken, error) {
	var rotated *RefreshToken

	err := s.client.Dedicated(func(c vk.DedicatedClient) error {
		for range maxRotateAttempts {
			result, err := rotateOnce(ctx, c, oldHash, next, now)
			if errors.Is(err, errRotateConflict) {
				continue
			}
			rotated = result
			return err
		}
		return errRotateConflict
	})
	if err != nil {
		return nil, err
	}

	return rotated, nil
}

// rotateOnce performs one optimistic WATCH/MULTI/EXEC rotation attempt.
func rotateOnce(ctx context.Context, c vk.DedicatedClient, oldHash string, next RefreshToken, now time.Time) (*RefreshToken, error) {
	oldKey := refreshTokenKey(oldHash)

	if err := c.Do(ctx, c.B().Watch().Key(oldKey).Build()).Error(); err != nil {
		return nil, err
	}
	unwatch := func() { _ = c.Do(ctx, c.B().Unwatch().Build()).Error() }

	fields, err := c.Do(ctx, c.B().Hgetall().Key(oldKey).Build()).AsStrMap()
	if err != nil {
		unwatch()
		return nil, err
	}

	old, err := parseRefreshToken(oldHash, fields)
	if err != nil {
		unwatch()
		return nil, err
	}

	familyRevoked := false
	if old != nil {
		familyKey := familyRevokedKey(old.TokenFamilyId)
		if err := c.Do(ctx, c.B().Watch().Key(familyKey).Build()).Error(); err != nil {
			unwatch()
			return nil, err
		}
		n, err := c.Do(ctx, c.B().Exists().Key(familyKey).Build()).AsInt64()
		if err != nil {
			unwatch()
			return nil, err
		}
		familyRevoked = n > 0
	}

	if err := evaluateRefresh(old, familyRevoked, now); err != nil {
		unwatch()
		if errors.Is(err, ErrRefreshTokenReused) {
			if revokeErr := revokeFamily(ctx, c, old.TokenFamilyId); revokeErr != nil {
				return nil, errors.Join(err, revokeErr)
			}
		}
		return nil, err
	}

	// The family's subject and session version are inherited, never taken
	// from the caller, so a rotation cannot upgrade an old record.
	next.TokenFamilyId = old.TokenFamilyId
	next.SubjectId = old.SubjectId
	next.SessionVersion = old.SessionVersion

	cmds := vk.Commands{c.B().Multi().Build()}
	if old.RevokedAt == nil {
		cmds = append(cmds, c.B().Hset().Key(oldKey).FieldValue().FieldValue("rev", formatTime(now)).Build())
	}
	cmds = append(cmds, writeTokenCmds(c, next)...)
	cmds = append(cmds, c.B().Exec().Build())

	resps := c.DoMulti(ctx, cmds...)
	if err := firstError(resps[:len(resps)-1]); err != nil {
		return nil, err
	}
	if _, err := resps[len(resps)-1].ToArray(); err != nil {
		if vk.IsValkeyNil(err) {
			return nil, errRotateConflict
		}
		return nil, err
	}

	return &next, nil
}

func (s *ValkeyRefreshTokenStore) RevokeFamily(ctx context.Context, familyID uuid.UUID) error {
	return revokeFamily(ctx, s.client, familyID)
}

func (s *ValkeyRefreshTokenStore) RevokeFamilyByTokenHash(ctx context.Context, tokenHash string) error {
	family, err := s.client.Do(ctx, s.client.B().Hget().Key(refreshTokenKey(tokenHash)).Field("family").Build()).ToString()
	if err != nil {
		if vk.IsValkeyNil(err) {
			return nil
		}
		return err
	}

	familyID, err := uuid.Parse(family)
	if err != nil {
		return fmt.Errorf("parse token family: %w", err)
	}

	return revokeFamily(ctx, s.client, familyID)
}

type commandBuilder interface {
	B() vk.Builder
}

type commandDoer interface {
	commandBuilder
	Do(ctx context.Context, cmd vk.Completed) vk.ValkeyResult
}

// revokeFamily flags the family as revoked. The flag lives as long as the
// longest-lived token that could have been issued before revocation.
func revokeFamily(ctx context.Context, c commandDoer, familyID uuid.UUID) error {
	return c.Do(ctx, c.B().Set().Key(familyRevokedKey(familyID)).Value("1").Ex(DefaultRefreshTokenExpiration).Build()).Error()
}

func writeTokenCmds(c commandBuilder, token RefreshToken) vk.Commands {
	key := refreshTokenKey(token.TokenHash)
	return vk.Commands{
		c.B().Hset().Key(key).FieldValue().
			FieldValue("family", token.TokenFamilyId.String()).
			FieldValue("sub", strconv.Itoa(token.SubjectId)).
			FieldValue("sv", strconv.FormatInt(token.SessionVersion, 10)).
			FieldValue("exp", formatTime(token.ExpiresAt)).
			FieldValue("created", formatTime(token.CreatedAt)).
			FieldValue("ip", token.CreatedByIp).
			Build(),
		c.B().Pexpireat().Key(key).MillisecondsTimestamp(token.ExpiresAt.UnixMilli()).Build(),
	}
}

func parseRefreshToken(tokenHash string, fields map[string]string) (*RefreshToken, error) {
	if len(fields) == 0 {
		return nil, nil
	}

	familyID, err := uuid.Parse(fields["family"])
	if err != nil {
		return nil, fmt.Errorf("parse token family: %w", err)
	}
	subjectID, err := strconv.Atoi(fields["sub"])
	if err != nil {
		return nil, fmt.Errorf("parse token subject: %w", err)
	}
	expiresAt, err := parseTime(fields["exp"])
	if err != nil {
		return nil, fmt.Errorf("parse token expiry: %w", err)
	}
	createdAt, err := parseTime(fields["created"])
	if err != nil {
		return nil, fmt.Errorf("parse token creation time: %w", err)
	}

	token := &RefreshToken{
		TokenHash:     tokenHash,
		TokenFamilyId: familyID,
		SubjectId:     subjectID,
		ExpiresAt:     expiresAt,
		CreatedAt:     createdAt,
		CreatedByIp:   fields["ip"],
	}

	// A missing version is a record written before session versions
	// existed (version 0); a present but malformed one fails closed.
	if sv, ok := fields["sv"]; ok {
		version, err := parseSessionVersion(sv)
		if err != nil {
			return nil, fmt.Errorf("parse token session version: %w", err)
		}
		token.SessionVersion = version
	}

	if rev, ok := fields["rev"]; ok {
		revokedAt, err := parseTime(rev)
		if err != nil {
			return nil, fmt.Errorf("parse token revocation time: %w", err)
		}
		token.RevokedAt = &revokedAt
	}

	return token, nil
}

func formatTime(t time.Time) string { return strconv.FormatInt(t.UnixMilli(), 10) }

func parseTime(s string) (time.Time, error) {
	ms, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return time.Time{}, err
	}
	return time.UnixMilli(ms), nil
}

// ValkeyLoginThrottle implements LoginThrottle with a fixed-window failure
// counter and a separate block key.
type ValkeyLoginThrottle struct {
	client vk.Client
}

func NewValkeyLoginThrottle(client vk.Client) *ValkeyLoginThrottle {
	return &ValkeyLoginThrottle{client: client}
}

func (t *ValkeyLoginThrottle) Blocked(ctx context.Context, key string) (time.Duration, error) {
	ms, err := t.client.Do(ctx, t.client.B().Pttl().Key(loginBlockedKey(key)).Build()).AsInt64()
	if err != nil {
		return 0, err
	}
	if ms <= 0 {
		// -2: no block; -1 cannot happen because the block is always set with a TTL.
		return 0, nil
	}
	return time.Duration(ms) * time.Millisecond, nil
}

func (t *ValkeyLoginThrottle) RegisterFailure(ctx context.Context, key string) error {
	failuresKey := loginFailuresKey(key)

	resps := t.client.DoMulti(ctx,
		t.client.B().Incr().Key(failuresKey).Build(),
		t.client.B().Expire().Key(failuresKey).Seconds(int64(LoginAttemptWindow.Seconds())).Nx().Build(),
	)
	count, err := resps[0].AsInt64()
	if err != nil {
		return err
	}
	if err := resps[1].Error(); err != nil {
		return err
	}

	if count < MaxFailedLoginAttempts {
		return nil
	}

	return firstError(t.client.DoMulti(ctx,
		t.client.B().Set().Key(loginBlockedKey(key)).Value("1").Ex(LoginBlockDuration).Build(),
		t.client.B().Del().Key(failuresKey).Build(),
	))
}

func (t *ValkeyLoginThrottle) Reset(ctx context.Context, key string) error {
	return t.client.Do(ctx, t.client.B().Del().Key(loginFailuresKey(key)).Build()).Error()
}
