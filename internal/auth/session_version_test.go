package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

func (e *testEnv) storedRecord(t *testing.T, refreshToken string) *RefreshToken {
	t.Helper()
	hash, _ := HashToken(e.svc.config.HmacSecretKey, refreshToken)
	record, ok := e.store.tokens[hash]
	if !ok {
		t.Fatal("expected the refresh token to be stored")
	}
	return record
}

func TestLoginStampsTheVerifiedSnapshotVersion(t *testing.T) {
	env := newTestEnv(t)
	env.staff.byID[1].SessionVersion = 3

	session, err := env.svc.Login(context.Background(), "admin@example.com", testPassword, testIP)
	if err != nil {
		t.Fatal(err)
	}
	claims, err := ParseAccessToken(testJwtSecret, session.AccessToken)
	if err != nil || claims.SessionVersion != 3 {
		t.Fatalf("expected access version 3, got %+v, %v", claims, err)
	}
	if got := env.storedRecord(t, session.RefreshToken).SessionVersion; got != 3 {
		t.Fatalf("expected refresh record version 3, got %d", got)
	}
}

func TestAuthenticateAccessTokenRequiresTheCurrentVersion(t *testing.T) {
	env := newTestEnv(t)
	session, _ := env.svc.Login(context.Background(), "admin@example.com", testPassword, testIP)

	env.staff.byID[1].SessionVersion = 1
	if _, err := env.svc.AuthenticateAccessToken(context.Background(), session.AccessToken); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized for an older version, got %v", err)
	}
}

func TestLegacyAccessTokenIsValidOnlyAtVersionZero(t *testing.T) {
	env := newTestEnv(t)
	legacy, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": "1", "exp": env.now.Add(time.Minute).Unix(), "iat": env.now.Unix(),
	}).SignedString([]byte(testJwtSecret))

	if s, err := env.svc.AuthenticateAccessToken(context.Background(), legacy); err != nil || s.ID != 1 {
		t.Fatalf("a legacy token must stay valid at version 0, got %v, %v", s, err)
	}
	env.staff.byID[1].SessionVersion = 1
	if _, err := env.svc.AuthenticateAccessToken(context.Background(), legacy); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("a legacy token must be rejected after a password change, got %v", err)
	}
}

func TestRefreshKeepsTheRecordVersionAndNeverUpgradesIt(t *testing.T) {
	env := newTestEnv(t)
	// A legacy record (no version) of an account still at version 0.
	const raw = "legacy-raw"
	hash, _ := HashToken(env.svc.config.HmacSecretKey, raw)
	env.store.tokens[hash] = &RefreshToken{TokenHash: hash, TokenFamilyId: uuid.New(), SubjectId: 1, ExpiresAt: env.now.Add(time.Hour)}

	refreshed, err := env.svc.Refresh(context.Background(), raw, testIP)
	if err != nil {
		t.Fatalf("a legacy record must refresh at version 0, got %v", err)
	}
	if got := env.storedRecord(t, refreshed.RefreshToken).SessionVersion; got != 0 {
		t.Fatalf("the rotated record must keep version 0, got %d", got)
	}
	claims, _ := ParseAccessToken(testJwtSecret, refreshed.AccessToken)
	if claims.SessionVersion != 0 {
		t.Fatalf("the access token must carry the record's version, got %d", claims.SessionVersion)
	}
}

func TestRefreshRejectsAnOlderVersionAndRevokesTheFamily(t *testing.T) {
	env := newTestEnv(t)
	login, _ := env.svc.Login(context.Background(), "admin@example.com", testPassword, testIP)
	family := env.storedRecord(t, login.RefreshToken).TokenFamilyId

	env.staff.byID[1].SessionVersion = 1
	if _, err := env.svc.Refresh(context.Background(), login.RefreshToken, testIP); !errors.Is(err, ErrRefreshTokenRevoked) {
		t.Fatalf("expected ErrRefreshTokenRevoked, got %v", err)
	}
	if !env.store.revokedFamilies[family] {
		t.Fatal("the stale family must be revoked")
	}
}

// A password change committed between the login's read and the token
// issuance must not leave the login with a usable session.
func TestLoginRevalidatesTheSnapshotAfterMinting(t *testing.T) {
	env := newTestEnv(t)
	env.staff.afterGetByEmail = func() {
		env.staff.byID[1].SessionVersion = 1
		env.staff.afterGetByEmail = nil
	}

	_, err := env.svc.Login(context.Background(), "admin@example.com", testPassword, testIP)
	if !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("expected ErrInvalidCredentials, got %v", err)
	}
	for _, record := range env.store.tokens {
		if !env.store.revokedFamilies[record.TokenFamilyId] {
			t.Fatal("the family minted for the stale snapshot must be revoked")
		}
	}
	if len(env.throttle.failures) != 0 {
		t.Fatal("a concurrent change is not a credential failure")
	}
}

func TestChangePasswordPreparesAnIndependentFamilyBeforeTheWrite(t *testing.T) {
	env := newTestEnv(t)
	login, _ := env.svc.Login(context.Background(), "admin@example.com", testPassword, testIP)
	member, _ := env.staff.GetByID(context.Background(), 1)
	callerFamily := env.storedRecord(t, login.RefreshToken).TokenFamilyId

	var prepared []RefreshToken
	env.staff.onChangePassword = func() {
		for _, record := range env.store.tokens {
			if record.TokenFamilyId != callerFamily {
				prepared = append(prepared, *record)
			}
		}
	}

	session, err := env.svc.ChangePassword(context.Background(), member, testPassword, "a brand new passphrase", testIP)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(prepared) != 1 || prepared[0].SessionVersion != 1 || prepared[0].SubjectId != 1 {
		t.Fatalf("expected one prepared version-1 record before the write, got %+v", prepared)
	}
	record := env.storedRecord(t, session.RefreshToken)
	if record.TokenFamilyId != prepared[0].TokenFamilyId || record.TokenFamilyId == callerFamily {
		t.Fatal("the new refresh token must belong to the prepared, independent family")
	}
	claims, _ := ParseAccessToken(testJwtSecret, session.AccessToken)
	if claims.SessionVersion != 1 || session.Staff.SessionVersion != 1 {
		t.Fatalf("expected the new session at version 1, got %+v", claims)
	}
	if env.throttle.resets[env.throttleKey("admin@example.com")] != 2 {
		t.Fatal("a verified password must reset the shared throttle like a login")
	}
}

func TestChangePasswordDoesNotWriteWhenPreparingTheSessionFails(t *testing.T) {
	env := newTestEnv(t)
	member, _ := env.staff.GetByID(context.Background(), 1)
	env.store.createErr = errors.New("valkey down")

	if _, err := env.svc.ChangePassword(context.Background(), member, testPassword, "a brand new passphrase", testIP); err == nil {
		t.Fatal("expected an error")
	}
	if env.staff.changeCalls != 0 || env.staff.byID[1].SessionVersion != 0 || env.staff.byID[1].Password != testPasswordHash {
		t.Fatal("no credential change may be written without a prepared session")
	}
}

func TestChangePasswordRevokesOnlyItsOwnFamilyWhenTheWriteFails(t *testing.T) {
	for name, writeErr := range map[string]error{
		"rollback": errors.New("audit insert failed"),
		"stale":    nil, // the snapshot is changed concurrently below
	} {
		t.Run(name, func(t *testing.T) {
			env := newTestEnv(t)
			login, _ := env.svc.Login(context.Background(), "admin@example.com", testPassword, testIP)
			callerFamily := env.storedRecord(t, login.RefreshToken).TokenFamilyId
			member, _ := env.staff.GetByID(context.Background(), 1)
			env.staff.changeErr = writeErr
			if writeErr == nil {
				env.staff.onChangePassword = func() { env.staff.byID[1].SessionVersion = 1 }
			}

			if _, err := env.svc.ChangePassword(context.Background(), member, testPassword, "a brand new passphrase", testIP); err == nil {
				t.Fatal("expected an error")
			}
			for _, record := range env.store.tokens {
				revoked := env.store.revokedFamilies[record.TokenFamilyId]
				if record.TokenFamilyId == callerFamily && revoked {
					t.Fatal("a failed change must not revoke the caller's existing family")
				}
				if record.TokenFamilyId != callerFamily && !revoked {
					t.Fatal("the prepared family must be revoked")
				}
			}
		})
	}
}

func TestChangePasswordWrongCurrentPasswordCountsAsFailure(t *testing.T) {
	env := newTestEnv(t)
	member, _ := env.staff.GetByID(context.Background(), 1)

	_, err := env.svc.ChangePassword(context.Background(), member, "wrong password", "a brand new passphrase", testIP)
	if !errors.Is(err, ErrCurrentPasswordInvalid) {
		t.Fatalf("expected ErrCurrentPasswordInvalid, got %v", err)
	}
	if env.throttle.failures[env.throttleKey("admin@example.com")] != 1 || len(env.store.tokens) != 0 || env.staff.changeCalls != 0 {
		t.Fatal("expected one throttle failure and no session or write")
	}
}

func TestProfileChecksFailClosedWhenTheFailureCannotBeRecorded(t *testing.T) {
	env := newTestEnv(t)
	member, _ := env.staff.GetByID(context.Background(), 1)
	env.throttle.registerErr = errors.New("valkey down")

	_, err := env.svc.ChangeEmail(context.Background(), member, "new@example.com", "wrong password", testIP)
	if err == nil || errors.Is(err, ErrCurrentPasswordInvalid) {
		t.Fatalf("expected an internal error, got %v", err)
	}
}
