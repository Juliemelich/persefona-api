package auth

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Juliemelich/persefona-api/internal/config"
	"github.com/Juliemelich/persefona-api/internal/staff"
)

const (
	testPassword = "correct horse battery staple"
	testIP       = "203.0.113.7"
)

var testPasswordHash = func() string {
	h, err := HashPassword(testPassword)
	if err != nil {
		panic(err)
	}
	return h
}()

type fakeStaffService struct {
	byID map[int]*staff.Staff
	// afterGetByEmail runs after GetByEmail returned its snapshot, simulating
	// a concurrent change committed right after the read.
	afterGetByEmail func()
	// onChangePassword runs when ChangePassword is called, before the write.
	onChangePassword func()
	changeErr        error
	changeCalls      int
}

func (f *fakeStaffService) GetByEmail(_ context.Context, email string) (*staff.Staff, error) {
	email = staff.NormalizeEmail(email)
	for _, s := range f.byID {
		if s.Email == email {
			c := *s
			if f.afterGetByEmail != nil {
				f.afterGetByEmail()
			}
			return &c, nil
		}
	}
	return nil, staff.ErrUserNotFound
}

func (f *fakeStaffService) GetByID(_ context.Context, id int) (*staff.Staff, error) {
	if s, ok := f.byID[id]; ok {
		c := *s
		return &c, nil
	}
	return nil, staff.ErrUserNotFound
}

func (f *fakeStaffService) ChangeEmail(_ context.Context, current staff.Credentials, email string) (*staff.Staff, error) {
	f.changeCalls++
	s, ok := f.byID[current.ID]
	if !ok || s.Email != current.Email || s.Password != current.PasswordHash || s.SessionVersion != current.SessionVersion {
		return nil, staff.ErrCredentialsChanged
	}
	s.Email = staff.NormalizeEmail(email)
	c := *s
	return &c, nil
}

func (f *fakeStaffService) ChangePassword(_ context.Context, current staff.Credentials, passwordHash string) (*staff.Staff, error) {
	f.changeCalls++
	if f.onChangePassword != nil {
		f.onChangePassword()
	}
	if f.changeErr != nil {
		return nil, f.changeErr
	}
	s, ok := f.byID[current.ID]
	if !ok || s.Password != current.PasswordHash || s.SessionVersion != current.SessionVersion {
		return nil, staff.ErrCredentialsChanged
	}
	s.Password = passwordHash
	s.SessionVersion++
	c := *s
	return &c, nil
}

type fakeStore struct {
	mu              sync.Mutex
	tokens          map[string]*RefreshToken
	revokedFamilies map[uuid.UUID]bool
	createErr       error
}

func newFakeStore() *fakeStore {
	return &fakeStore{tokens: map[string]*RefreshToken{}, revokedFamilies: map[uuid.UUID]bool{}}
}

func (f *fakeStore) Create(_ context.Context, token RefreshToken) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.createErr != nil {
		return f.createErr
	}
	f.tokens[token.TokenHash] = &token
	return nil
}

func (f *fakeStore) Rotate(_ context.Context, oldHash string, next RefreshToken, now time.Time) (*RefreshToken, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	old := f.tokens[oldHash]
	revoked := old != nil && f.revokedFamilies[old.TokenFamilyId]
	if err := evaluateRefresh(old, revoked, now); err != nil {
		if errors.Is(err, ErrRefreshTokenReused) {
			f.revokedFamilies[old.TokenFamilyId] = true
		}
		return nil, err
	}

	if old.RevokedAt == nil {
		revokedAt := now
		old.RevokedAt = &revokedAt
	}
	next.TokenFamilyId = old.TokenFamilyId
	next.SubjectId = old.SubjectId
	next.SessionVersion = old.SessionVersion
	f.tokens[next.TokenHash] = &next
	return &next, nil
}

func (f *fakeStore) RevokeFamily(_ context.Context, familyID uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.revokedFamilies[familyID] = true
	return nil
}

func (f *fakeStore) RevokeFamilyByTokenHash(_ context.Context, tokenHash string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if t, ok := f.tokens[tokenHash]; ok {
		f.revokedFamilies[t.TokenFamilyId] = true
	}
	return nil
}

type fakeThrottle struct {
	blockedFor  time.Duration
	err         error
	registerErr error
	failures    map[string]int
	resets      map[string]int
}

func newFakeThrottle() *fakeThrottle {
	return &fakeThrottle{failures: map[string]int{}, resets: map[string]int{}}
}

func (f *fakeThrottle) Blocked(_ context.Context, key string) (time.Duration, error) {
	return f.blockedFor, f.err
}

func (f *fakeThrottle) RegisterFailure(_ context.Context, key string) error {
	if f.registerErr != nil {
		return f.registerErr
	}
	f.failures[key]++
	return nil
}

func (f *fakeThrottle) Reset(_ context.Context, key string) error {
	f.resets[key]++
	return nil
}

type testEnv struct {
	svc      *Service
	staff    *fakeStaffService
	store    *fakeStore
	throttle *fakeThrottle
	now      time.Time
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	env := &testEnv{
		staff: &fakeStaffService{byID: map[int]*staff.Staff{
			1: {ID: 1, FullName: "Admin", Email: "admin@example.com", Password: testPasswordHash},
		}},
		store:    newFakeStore(),
		throttle: newFakeThrottle(),
		now:      time.Now(),
	}
	cfg := &config.Config{JwtSecret: testJwtSecret, HmacSecretKey: strings.Repeat("h", 32)}
	env.svc = NewService(cfg, env.staff, env.store, env.throttle)
	env.svc.now = func() time.Time { return env.now }
	return env
}

func (e *testEnv) throttleKey(email string) string {
	return LoginThrottleKey(e.svc.config.HmacSecretKey, staff.NormalizeEmail(email), testIP)
}

func TestLoginIssuesTokensAndStoresOnlyHash(t *testing.T) {
	env := newTestEnv(t)

	session, err := env.svc.Login(context.Background(), " Admin@Example.com ", testPassword, testIP)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if session.Staff.ID != 1 {
		t.Fatalf("expected staff 1, got %d", session.Staff.ID)
	}
	if claims, err := ParseAccessToken(testJwtSecret, session.AccessToken); err != nil || claims.SubjectID != 1 {
		t.Fatalf("access token invalid: claims=%+v err=%v", claims, err)
	}
	if !session.AccessExpiresAt.Equal(env.now.Add(DefaultAccessTokenExpiration)) {
		t.Errorf("unexpected access expiry %v", session.AccessExpiresAt)
	}

	if _, ok := env.store.tokens[session.RefreshToken]; ok {
		t.Fatal("raw refresh token must never be stored")
	}
	hash, _ := HashToken(env.svc.config.HmacSecretKey, session.RefreshToken)
	stored, ok := env.store.tokens[hash]
	if !ok {
		t.Fatal("expected refresh token hash to be stored")
	}
	if stored.SubjectId != 1 || stored.TokenFamilyId == uuid.Nil || stored.CreatedByIp != testIP {
		t.Fatalf("unexpected stored token %+v", stored)
	}
	if !stored.ExpiresAt.Equal(env.now.Add(DefaultRefreshTokenExpiration)) {
		t.Errorf("expected 7d refresh expiry, got %v", stored.ExpiresAt)
	}
	if !session.RefreshExpiresAt.Equal(stored.ExpiresAt) {
		t.Errorf("session refresh expiry %v does not match stored %v", session.RefreshExpiresAt, stored.ExpiresAt)
	}

	if env.throttle.resets[env.throttleKey("admin@example.com")] != 1 {
		t.Fatal("expected throttle reset on successful login")
	}
}

func TestLoginFailuresAreUniform(t *testing.T) {
	env := newTestEnv(t)

	_, unknownErr := env.svc.Login(context.Background(), "nobody@example.com", testPassword, testIP)
	_, wrongErr := env.svc.Login(context.Background(), "admin@example.com", "wrong password", testIP)

	if !errors.Is(unknownErr, ErrInvalidCredentials) || !errors.Is(wrongErr, ErrInvalidCredentials) {
		t.Fatalf("expected ErrInvalidCredentials for both, got %v and %v", unknownErr, wrongErr)
	}
	if unknownErr.Error() != wrongErr.Error() {
		t.Fatalf("errors must be identical, got %q and %q", unknownErr, wrongErr)
	}
	if env.throttle.failures[env.throttleKey("nobody@example.com")] != 1 {
		t.Error("expected failure recorded for unknown account")
	}
	if env.throttle.failures[env.throttleKey("admin@example.com")] != 1 {
		t.Error("expected failure recorded for wrong password")
	}
	if len(env.store.tokens) != 0 {
		t.Error("no refresh token may be issued on failure")
	}
}

func TestLoginBlockedByThrottleSkipsCredentialCheck(t *testing.T) {
	env := newTestEnv(t)
	env.throttle.blockedFor = 10 * time.Minute

	_, err := env.svc.Login(context.Background(), "admin@example.com", testPassword, testIP)

	var tooMany *TooManyAttemptsError
	if !errors.As(err, &tooMany) || !errors.Is(err, ErrTooManyLoginAttempts) {
		t.Fatalf("expected TooManyAttemptsError, got %v", err)
	}
	if tooMany.RetryAfter != 10*time.Minute {
		t.Errorf("expected retry after 10m, got %v", tooMany.RetryAfter)
	}
	if len(env.throttle.failures) != 0 || len(env.throttle.resets) != 0 {
		t.Error("blocked attempts must not touch the failure counter")
	}
	if len(env.store.tokens) != 0 {
		t.Error("no refresh token may be issued while blocked")
	}
}

func TestLoginFailsClosedWhenThrottleUnavailable(t *testing.T) {
	env := newTestEnv(t)
	env.throttle.err = errors.New("valkey down")

	_, err := env.svc.Login(context.Background(), "admin@example.com", testPassword, testIP)
	if err == nil || errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("expected internal error, got %v", err)
	}
	if len(env.store.tokens) != 0 {
		t.Error("no refresh token may be issued when throttle is unavailable")
	}
}

func TestRefreshRotatesWithinFamily(t *testing.T) {
	env := newTestEnv(t)
	login, err := env.svc.Login(context.Background(), "admin@example.com", testPassword, testIP)
	if err != nil {
		t.Fatal(err)
	}

	env.now = env.now.Add(5 * time.Minute)
	refreshed, err := env.svc.Refresh(context.Background(), login.RefreshToken, testIP)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if refreshed.RefreshToken == login.RefreshToken {
		t.Fatal("refresh token must rotate")
	}
	if refreshed.Staff.ID != 1 {
		t.Fatalf("unexpected staff %d", refreshed.Staff.ID)
	}

	oldHash, _ := HashToken(env.svc.config.HmacSecretKey, login.RefreshToken)
	newHash, _ := HashToken(env.svc.config.HmacSecretKey, refreshed.RefreshToken)
	if env.store.tokens[oldHash].RevokedAt == nil {
		t.Fatal("old token must be marked as rotated")
	}
	if env.store.tokens[oldHash].TokenFamilyId != env.store.tokens[newHash].TokenFamilyId {
		t.Fatal("rotated token must stay in the same family")
	}
	if !env.store.tokens[newHash].ExpiresAt.Equal(env.now.Add(DefaultRefreshTokenExpiration)) {
		t.Fatal("rotated token must get a fresh 7d expiry")
	}
}

func TestRefreshReuseRevokesFamily(t *testing.T) {
	env := newTestEnv(t)
	login, _ := env.svc.Login(context.Background(), "admin@example.com", testPassword, testIP)
	refreshed, err := env.svc.Refresh(context.Background(), login.RefreshToken, testIP)
	if err != nil {
		t.Fatal(err)
	}

	env.now = env.now.Add(2 * time.Minute)
	if _, err := env.svc.Refresh(context.Background(), login.RefreshToken, testIP); !errors.Is(err, ErrRefreshTokenReused) {
		t.Fatalf("expected ErrRefreshTokenReused, got %v", err)
	}
	if _, err := env.svc.Refresh(context.Background(), refreshed.RefreshToken, testIP); !errors.Is(err, ErrRefreshTokenRevoked) {
		t.Fatalf("expected the whole family to be revoked, got %v", err)
	}
}

func TestRefreshRejectsUnknownAndEmptyTokens(t *testing.T) {
	env := newTestEnv(t)
	for _, token := range []string{"", "unknown"} {
		if _, err := env.svc.Refresh(context.Background(), token, testIP); !errors.Is(err, ErrRefreshTokenNotFound) {
			t.Fatalf("%q: expected ErrRefreshTokenNotFound, got %v", token, err)
		}
	}
}

func TestRefreshForDeletedStaffRevokesFamily(t *testing.T) {
	env := newTestEnv(t)
	login, _ := env.svc.Login(context.Background(), "admin@example.com", testPassword, testIP)
	delete(env.staff.byID, 1)

	if _, err := env.svc.Refresh(context.Background(), login.RefreshToken, testIP); !errors.Is(err, ErrRefreshTokenNotFound) {
		t.Fatalf("expected ErrRefreshTokenNotFound, got %v", err)
	}
	hash, _ := HashToken(env.svc.config.HmacSecretKey, login.RefreshToken)
	if !env.store.revokedFamilies[env.store.tokens[hash].TokenFamilyId] {
		t.Fatal("expected family to be revoked")
	}
}

func TestLogoutRevokesFamily(t *testing.T) {
	env := newTestEnv(t)
	login, _ := env.svc.Login(context.Background(), "admin@example.com", testPassword, testIP)

	if err := env.svc.Logout(context.Background(), login.RefreshToken); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, err := env.svc.Refresh(context.Background(), login.RefreshToken, testIP); !errors.Is(err, ErrRefreshTokenRevoked) {
		t.Fatalf("expected revoked token after logout, got %v", err)
	}
	if err := env.svc.Logout(context.Background(), ""); err != nil {
		t.Fatalf("logout without a token must be a no-op, got %v", err)
	}
}

func TestAuthenticateAccessToken(t *testing.T) {
	env := newTestEnv(t)
	login, _ := env.svc.Login(context.Background(), "admin@example.com", testPassword, testIP)

	s, err := env.svc.AuthenticateAccessToken(context.Background(), login.AccessToken)
	if err != nil || s.ID != 1 {
		t.Fatalf("expected staff 1, got %v, %v", s, err)
	}

	delete(env.staff.byID, 1)
	if _, err := env.svc.AuthenticateAccessToken(context.Background(), login.AccessToken); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized for deleted staff, got %v", err)
	}
}
