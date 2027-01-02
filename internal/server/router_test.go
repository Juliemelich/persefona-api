package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"

	"github.com/Juliemelich/persefona-api/internal/aboutpage"
	"github.com/Juliemelich/persefona-api/internal/annualreports"
	"github.com/Juliemelich/persefona-api/internal/articles"
	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/auth"
	"github.com/Juliemelich/persefona-api/internal/config"
	"github.com/Juliemelich/persefona-api/internal/contactspage"
	"github.com/Juliemelich/persefona-api/internal/coursefeedbacks"
	"github.com/Juliemelich/persefona-api/internal/courses"
	"github.com/Juliemelich/persefona-api/internal/educationpage"
	"github.com/Juliemelich/persefona-api/internal/health"
	"github.com/Juliemelich/persefona-api/internal/images"
	"github.com/Juliemelich/persefona-api/internal/mediaitems"
	"github.com/Juliemelich/persefona-api/internal/pages"
	"github.com/Juliemelich/persefona-api/internal/services"
	"github.com/Juliemelich/persefona-api/internal/staff"
	"github.com/Juliemelich/persefona-api/internal/storage"
	"github.com/Juliemelich/persefona-api/internal/support"
)

const (
	allowedOrigin     = "https://admin.example.com"
	testPassword      = "correct horse battery staple"
	testImagesBaseURL = "http://localhost:9001/persefona-images"
)

var passwordHash = func() string {
	h, err := auth.HashPassword(testPassword)
	if err != nil {
		panic(err)
	}
	return h
}()

// fakeStaff behaves like the staff table: reads return copies, and profile
// changes apply only while the row matches the verified snapshot.
type fakeStaff struct {
	mu      sync.Mutex
	members map[int]*staff.Staff
	// changeErr, when set, fails the next profile change as a rolled-back
	// transaction (e.g. an audit failure) would.
	changeErr error
	// beforeChange runs inside a profile change before the snapshot check,
	// simulating a concurrent credential change.
	beforeChange func(members map[int]*staff.Staff)
}

func (f *fakeStaff) GetByEmail(_ context.Context, email string) (*staff.Staff, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, s := range f.members {
		if s.Email == staff.NormalizeEmail(email) {
			c := *s
			return &c, nil
		}
	}
	return nil, staff.ErrUserNotFound
}

func (f *fakeStaff) GetByID(_ context.Context, id int) (*staff.Staff, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if s, ok := f.members[id]; ok {
		c := *s
		return &c, nil
	}
	return nil, staff.ErrUserNotFound
}

func (f *fakeStaff) change(current staff.Credentials, checkEmail bool, apply func(s *staff.Staff) error) (*staff.Staff, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if hook := f.beforeChange; hook != nil {
		f.beforeChange = nil
		hook(f.members)
	}
	if err := f.changeErr; err != nil {
		f.changeErr = nil
		return nil, err
	}
	s, ok := f.members[current.ID]
	if !ok || s.Password != current.PasswordHash || s.SessionVersion != current.SessionVersion ||
		(checkEmail && s.Email != current.Email) {
		return nil, staff.ErrCredentialsChanged
	}
	updated := *s
	if err := apply(&updated); err != nil {
		return nil, err
	}
	f.members[current.ID] = &updated
	c := updated
	return &c, nil
}

func (f *fakeStaff) ChangeEmail(_ context.Context, current staff.Credentials, email string) (*staff.Staff, error) {
	email = staff.NormalizeEmail(email)
	return f.change(current, true, func(s *staff.Staff) error {
		for id, other := range f.members {
			if id != s.ID && other.Email == email {
				return staff.ErrEmailTaken
			}
		}
		s.Email = email
		return nil
	})
}

func (f *fakeStaff) ChangePassword(_ context.Context, current staff.Credentials, passwordHash string) (*staff.Staff, error) {
	return f.change(current, false, func(s *staff.Staff) error {
		s.Password = passwordHash
		s.SessionVersion++
		return nil
	})
}

// fakeStore is a minimal single-use store: a token can be rotated once and
// revoked families are rejected.
type fakeStore struct {
	mu      sync.Mutex
	tokens  map[string]*auth.RefreshToken
	revoked map[uuid.UUID]bool
}

func (f *fakeStore) Create(_ context.Context, t auth.RefreshToken) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tokens[t.TokenHash] = &t
	return nil
}

func (f *fakeStore) Rotate(_ context.Context, oldHash string, next auth.RefreshToken, now time.Time) (*auth.RefreshToken, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	old, ok := f.tokens[oldHash]
	switch {
	case !ok:
		return nil, auth.ErrRefreshTokenNotFound
	case f.revoked[old.TokenFamilyId]:
		return nil, auth.ErrRefreshTokenRevoked
	case !now.Before(old.ExpiresAt):
		return nil, auth.ErrRefreshTokenExpired
	case old.RevokedAt != nil:
		f.revoked[old.TokenFamilyId] = true
		return nil, auth.ErrRefreshTokenReused
	}
	old.RevokedAt = &now
	next.TokenFamilyId, next.SubjectId, next.SessionVersion = old.TokenFamilyId, old.SubjectId, old.SessionVersion
	f.tokens[next.TokenHash] = &next
	return &next, nil
}

// usableFamilies counts the token families that are not revoked.
func (f *fakeStore) usableFamilies() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	families := map[uuid.UUID]bool{}
	for _, t := range f.tokens {
		if !f.revoked[t.TokenFamilyId] {
			families[t.TokenFamilyId] = true
		}
	}
	return len(families)
}

func (f *fakeStore) RevokeFamily(_ context.Context, id uuid.UUID) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.revoked[id] = true
	return nil
}

func (f *fakeStore) RevokeFamilyByTokenHash(_ context.Context, h string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if t, ok := f.tokens[h]; ok {
		f.revoked[t.TokenFamilyId] = true
	}
	return nil
}

// fakeThrottle blocks after auth.MaxFailedLoginAttempts failures per key.
type fakeThrottle struct {
	mu       sync.Mutex
	failures map[string]int
	keys     []string
	err      error
}

func (f *fakeThrottle) Blocked(_ context.Context, key string) (time.Duration, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return 0, f.err
	}
	if f.failures[key] >= auth.MaxFailedLoginAttempts {
		return auth.LoginBlockDuration, nil
	}
	return 0, nil
}

func (f *fakeThrottle) RegisterFailure(_ context.Context, key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failures[key]++
	f.keys = append(f.keys, key)
	return nil
}

func (f *fakeThrottle) Reset(_ context.Context, key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.failures, key)
	return nil
}

type harness struct {
	handler  http.Handler
	throttle *fakeThrottle
	staff    *fakeStaff
	store    *fakeStore
	cfg      *config.Config
	db       sqlmock.Sqlmock
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	return newHarnessWith(t, testImagesBaseURL, nil)
}

func newHarnessWith(t *testing.T, imagesBaseURL string, imageStore images.ObjectReader) *harness {
	t.Helper()
	return newHarnessWithReadiness(t, imagesBaseURL, imageStore, health.NewReadiness(time.Second))
}

func newHarnessWithReadiness(t *testing.T, imagesBaseURL string, imageStore images.ObjectReader, readiness *health.Readiness) *harness {
	t.Helper()
	cfg := &config.Config{
		JwtSecret:           strings.Repeat("j", 32),
		HmacSecretKey:       strings.Repeat("h", 32),
		CorsAllowedOrigins:  []string{allowedOrigin},
		PublicImagesBaseURL: imagesBaseURL,
	}
	return newHarnessFromConfig(t, cfg, imageStore, readiness)
}

func newHarnessFromConfig(t *testing.T, cfg *config.Config, imageStore images.ObjectReader, readiness *health.Readiness) *harness {
	t.Helper()
	throttle := &fakeThrottle{failures: map[string]int{}}
	staffSvc := &fakeStaff{members: map[int]*staff.Staff{1: {ID: 1, FullName: "Admin", Email: "admin@example.com", Password: passwordHash}}}
	store := &fakeStore{tokens: map[string]*auth.RefreshToken{}, revoked: map[uuid.UUID]bool{}}
	svc := auth.NewService(cfg, staffSvc, store, throttle)
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock: %v", err)
	}
	t.Cleanup(func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Errorf("unmet expectations: %v", err)
		}
		_ = db.Close()
	})
	articlesSvc := articles.NewService(db, audit.NewService(db))
	coursesSvc := courses.NewService(db, audit.NewService(db))
	return &harness{handler: NewRouter(cfg, svc, articlesSvc, coursesSvc, aboutpage.NewService(db, audit.NewService(db)), contactspage.NewService(db, audit.NewService(db)), annualreports.NewService(db, audit.NewService(db)), support.NewService(db, audit.NewService(db)), pages.NewService(db, audit.NewService(db)), services.NewService(db, audit.NewService(db)), educationpage.NewService(db, audit.NewService(db)), coursefeedbacks.NewService(db, audit.NewService(db)), mediaitems.NewService(db, audit.NewService(db)), imageStore, readiness), throttle: throttle, staff: staffSvc, store: store, cfg: cfg, db: mock}
}

type requestOption func(*http.Request)

func withXRW(r *http.Request) { r.Header.Set("X-Requested-With", "XMLHttpRequest") }

func withCookies(cookies ...*http.Cookie) requestOption {
	return func(r *http.Request) {
		for _, c := range cookies {
			r.AddCookie(&http.Cookie{Name: c.Name, Value: c.Value})
		}
	}
}

func (h *harness) do(method, path, body string, opts ...requestOption) *response {
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	req.RemoteAddr = "203.0.113.7:51234"
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, opt := range opts {
		opt(req)
	}
	rec := httptest.NewRecorder()
	h.handler.ServeHTTP(rec, req)

	res := rec.Result()
	defer res.Body.Close()
	resBody, _ := io.ReadAll(res.Body)
	return &response{StatusCode: res.StatusCode, Header: res.Header, Body: string(resBody), cookies: res.Cookies()}
}

// response is a fully read HTTP response, so tests never leak bodies.
type response struct {
	StatusCode int
	Header     http.Header
	Body       string
	cookies    []*http.Cookie
}

func (r *response) Cookies() []*http.Cookie { return r.cookies }

func (h *harness) login(t *testing.T) *response {
	t.Helper()
	res := h.do(http.MethodPost, "/v1/auth/staff/login", `{"email":"admin@example.com","password":"`+testPassword+`"}`, withXRW)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("login failed: %d %s", res.StatusCode, readBody(res))
	}
	return res
}

func readBody(res *response) string { return res.Body }

func cookieByName(res *response, name string) *http.Cookie {
	for _, c := range res.Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func TestUploadTimeoutSetsRequestAndResponseDeadlines(t *testing.T) {
	const timeout = 120 * time.Second
	handler := uploadTimeout(timeout)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	recorder := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	started := time.Now()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPut, "/", nil))

	if recorder.readDeadline.IsZero() || recorder.readDeadline.Before(started.Add(timeout)) || recorder.readDeadline.After(started.Add(timeout+time.Second)) {
		t.Errorf("unexpected read deadline %v", recorder.readDeadline)
	}
	if recorder.writeDeadline.IsZero() || recorder.writeDeadline.Before(started.Add(timeout)) || recorder.writeDeadline.After(started.Add(timeout+time.Second)) {
		t.Errorf("unexpected write deadline %v", recorder.writeDeadline)
	}
}

type deadlineRecorder struct {
	*httptest.ResponseRecorder
	readDeadline, writeDeadline time.Time
}

func (w *deadlineRecorder) SetReadDeadline(deadline time.Time) error {
	w.readDeadline = deadline
	return nil
}

func (w *deadlineRecorder) SetWriteDeadline(deadline time.Time) error {
	w.writeDeadline = deadline
	return nil
}

func TestHealthIsPublic(t *testing.T) {
	h := newHarness(t)
	res := h.do(http.MethodGet, "/health", "")
	if res.StatusCode != http.StatusOK || readBody(res) != "OK" {
		t.Fatalf("unexpected health response %d", res.StatusCode)
	}
}

func TestReadyIsPublicAndReportsReadiness(t *testing.T) {
	h := newHarness(t)
	res := h.do(http.MethodGet, "/ready", "")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 from /ready without a session, got %d %s", res.StatusCode, res.Body)
	}
	if res.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("readiness must not be cached, got %q", res.Header.Get("Cache-Control"))
	}
}

func TestReadyFailureIsGenericAndLeavesLivenessUp(t *testing.T) {
	const secret = "postgres://persefona:s3cret@db.internal:5432/persefona"
	readiness := health.NewReadiness(time.Second, health.Check{
		Name:  "database",
		Probe: func(context.Context) error { return errors.New("dial " + secret) },
	})
	h := newHarnessWithReadiness(t, testImagesBaseURL, nil, readiness)

	res := h.do(http.MethodGet, "/ready", "", func(r *http.Request) { r.Header.Set("Origin", allowedOrigin) })
	if res.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", res.StatusCode)
	}
	for _, leak := range []string{secret, "s3cret", "database", "postgres", "db.internal"} {
		if strings.Contains(res.Body, leak) {
			t.Errorf("readiness body leaked %q: %s", leak, res.Body)
		}
	}
	if res.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("readiness failures must not be cached, got %q", res.Header.Get("Cache-Control"))
	}

	if live := h.do(http.MethodGet, "/health", ""); live.StatusCode != http.StatusOK || live.Body != "OK" {
		t.Fatalf("liveness must stay 200 OK while not ready, got %d %s", live.StatusCode, live.Body)
	}
}

func TestMutatingRequestsRequireXRequestedWith(t *testing.T) {
	h := newHarness(t)
	for _, path := range []string{"/v1/auth/staff/login", "/v1/auth/staff/refresh", "/v1/auth/staff/logout"} {
		res := h.do(http.MethodPost, path, `{"email":"admin@example.com","password":"`+testPassword+`"}`)
		if res.StatusCode != http.StatusForbidden {
			t.Errorf("%s: expected 403 without X-Requested-With, got %d", path, res.StatusCode)
		}
		if len(res.Cookies()) != 0 {
			t.Errorf("%s: no cookies may be set on rejected requests", path)
		}
	}
	if len(h.throttle.keys) != 0 {
		t.Error("rejected login must not reach the auth service")
	}
}

func TestCORSAllowsOnlyConfiguredOriginsWithCredentials(t *testing.T) {
	h := newHarness(t)

	preflight := func(origin string) *response {
		return h.do(http.MethodOptions, "/v1/auth/staff/login", "", func(r *http.Request) {
			r.Header.Set("Origin", origin)
			r.Header.Set("Access-Control-Request-Method", http.MethodPost)
			r.Header.Set("Access-Control-Request-Headers", "content-type,x-requested-with")
		})
	}

	res := preflight(allowedOrigin)
	if got := res.Header.Get("Access-Control-Allow-Origin"); got != allowedOrigin {
		t.Fatalf("expected allowed origin echoed, got %q", got)
	}
	if res.Header.Get("Access-Control-Allow-Credentials") != "true" {
		t.Fatal("expected credentials to be allowed")
	}
	if !strings.Contains(strings.ToLower(res.Header.Get("Access-Control-Allow-Headers")), "x-requested-with") {
		t.Fatalf("expected X-Requested-With in allowed headers, got %q", res.Header.Get("Access-Control-Allow-Headers"))
	}

	res = preflight("https://evil.example.com")
	if got := res.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("disallowed origin must not be echoed, got %q", got)
	}
}

func TestLoginSetsSecureCookiesAndNoTokensInBody(t *testing.T) {
	h := newHarness(t)
	res := h.login(t)

	access := cookieByName(res, auth.AccessTokenCookieName)
	refresh := cookieByName(res, auth.RefreshTokenCookieName)
	if access == nil || refresh == nil {
		t.Fatalf("expected both cookies, got %v", res.Cookies())
	}
	for _, c := range []*http.Cookie{access, refresh} {
		if !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode {
			t.Errorf("%s: expected Secure, HttpOnly, SameSite=Lax, got %+v", c.Name, c)
		}
		if c.Domain != "" {
			t.Errorf("%s: cookie must be host-only", c.Name)
		}
	}
	if access.Path != "/" || access.MaxAge != int(auth.DefaultAccessTokenExpiration.Seconds()) {
		t.Errorf("unexpected access cookie scope %+v", access)
	}
	if refresh.Path != "/v1/auth" || refresh.MaxAge != int(auth.DefaultRefreshTokenExpiration.Seconds()) {
		t.Errorf("unexpected refresh cookie scope %+v", refresh)
	}
	if res.Header.Get("Cache-Control") != "no-store" {
		t.Error("auth responses must not be cached")
	}

	body := readBody(res)
	if strings.Contains(body, access.Value) || strings.Contains(body, refresh.Value) {
		t.Fatal("tokens must not appear in the response body")
	}
	var payload struct {
		Data struct {
			Staff struct {
				ID    int    `json:"id"`
				Email string `json:"email"`
			} `json:"staff"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil || payload.Data.Staff.ID != 1 {
		t.Fatalf("unexpected body %s", body)
	}
	if strings.Contains(body, "password") {
		t.Fatal("password hash must never be returned")
	}
}

func TestLoginErrorsAreUniform(t *testing.T) {
	h := newHarness(t)
	unknown := h.do(http.MethodPost, "/v1/auth/staff/login", `{"email":"nobody@example.com","password":"`+testPassword+`"}`, withXRW)
	wrong := h.do(http.MethodPost, "/v1/auth/staff/login", `{"email":"admin@example.com","password":"wrong password"}`, withXRW)

	if unknown.StatusCode != http.StatusUnauthorized || wrong.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for both, got %d and %d", unknown.StatusCode, wrong.StatusCode)
	}
	if a, b := readBody(unknown), readBody(wrong); a != b {
		t.Fatalf("bodies differ: %q vs %q", a, b)
	}
	if len(unknown.Cookies()) != 0 || len(wrong.Cookies()) != 0 {
		t.Fatal("failed logins must not set cookies")
	}
}

func TestLoginValidation(t *testing.T) {
	h := newHarness(t)
	cases := map[string]string{
		"malformed":       `{`,
		"missing email":   `{"password":"x"}`,
		"missing pass":    `{"email":"admin@example.com"}`,
		"password > 72 B": `{"email":"admin@example.com","password":"` + strings.Repeat("a", 73) + `"}`,
	}
	for name, body := range cases {
		res := h.do(http.MethodPost, "/v1/auth/staff/login", body, withXRW)
		if res.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: expected 400, got %d", name, res.StatusCode)
		}
	}
}

func TestLoginThrottleUsesNormalizedAccountAndClientIP(t *testing.T) {
	h := newHarness(t)
	for i := 0; i < auth.MaxFailedLoginAttempts; i++ {
		email := "admin@example.com"
		if i%2 == 0 {
			email = "  ADMIN@example.com "
		}
		res := h.do(http.MethodPost, "/v1/auth/staff/login", `{"email":"`+email+`","password":"wrong password"}`, withXRW,
			func(r *http.Request) { r.Header.Set("X-Forwarded-For", "198.51.100."+string(rune('1'+i))) })
		if res.StatusCode != http.StatusUnauthorized {
			t.Fatalf("attempt %d: expected 401, got %d", i+1, res.StatusCode)
		}
	}

	want := auth.LoginThrottleKey(h.cfg.HmacSecretKey, "admin@example.com", "203.0.113.7")
	for _, key := range h.throttle.keys {
		if key != want {
			t.Fatal("throttle key must use the normalized email and the connection IP, not X-Forwarded-For")
		}
	}

	res := h.do(http.MethodPost, "/v1/auth/staff/login", `{"email":"admin@example.com","password":"`+testPassword+`"}`, withXRW)
	if res.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("expected 429 once blocked, even with the right password, got %d", res.StatusCode)
	}
	if res.Header.Get("Retry-After") != "900" {
		t.Errorf("expected Retry-After 900, got %q", res.Header.Get("Retry-After"))
	}
	if len(res.Cookies()) != 0 {
		t.Fatal("blocked login must not set cookies")
	}

	blockedUnknown := h.do(http.MethodPost, "/v1/auth/staff/login", `{"email":"nobody@example.com","password":"x"}`, withXRW)
	if blockedUnknown.StatusCode != http.StatusUnauthorized {
		t.Fatalf("other accounts from the same IP must not be blocked, got %d", blockedUnknown.StatusCode)
	}
}

func TestUserInfoRequiresAccessCookie(t *testing.T) {
	h := newHarness(t)

	if res := h.do(http.MethodGet, "/v1/auth/staff/userinfo", ""); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without cookie, got %d", res.StatusCode)
	}
	bearer := h.do(http.MethodGet, "/v1/auth/staff/userinfo", "", func(r *http.Request) { r.Header.Set("Authorization", "Bearer x") })
	if bearer.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 with only a bearer header, got %d", bearer.StatusCode)
	}

	login := h.login(t)
	res := h.do(http.MethodGet, "/v1/auth/staff/userinfo", "", withCookies(cookieByName(login, auth.AccessTokenCookieName)))
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", res.StatusCode)
	}
	if body := readBody(res); !strings.Contains(body, `"email":"admin@example.com"`) {
		t.Fatalf("unexpected body %s", body)
	}
}

func TestRefreshRotatesCookies(t *testing.T) {
	h := newHarness(t)
	login := h.login(t)
	oldRefresh := cookieByName(login, auth.RefreshTokenCookieName)

	res := h.do(http.MethodPost, "/v1/auth/staff/refresh", "", withXRW, withCookies(oldRefresh))
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", res.StatusCode)
	}
	newRefresh := cookieByName(res, auth.RefreshTokenCookieName)
	if newRefresh == nil || newRefresh.Value == oldRefresh.Value {
		t.Fatal("expected a rotated refresh cookie")
	}
	if cookieByName(res, auth.AccessTokenCookieName) == nil {
		t.Fatal("expected a new access cookie")
	}

	reused := h.do(http.MethodPost, "/v1/auth/staff/refresh", "", withXRW, withCookies(oldRefresh))
	if reused.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 on reuse, got %d", reused.StatusCode)
	}
	assertCookiesCleared(t, reused)

	if res := h.do(http.MethodPost, "/v1/auth/staff/refresh", "", withXRW, withCookies(newRefresh)); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("reuse must revoke the whole family, got %d", res.StatusCode)
	}
}

func TestRefreshWithoutCookie(t *testing.T) {
	h := newHarness(t)
	res := h.do(http.MethodPost, "/v1/auth/staff/refresh", "", withXRW)
	if res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", res.StatusCode)
	}
}

func TestLogoutRevokesAndClearsCookies(t *testing.T) {
	h := newHarness(t)
	login := h.login(t)
	refresh := cookieByName(login, auth.RefreshTokenCookieName)

	res := h.do(http.MethodPost, "/v1/auth/staff/logout", "", withXRW, withCookies(refresh))
	if res.StatusCode != http.StatusNoContent {
		t.Fatalf("expected 204, got %d", res.StatusCode)
	}
	assertCookiesCleared(t, res)

	if res := h.do(http.MethodPost, "/v1/auth/staff/refresh", "", withXRW, withCookies(refresh)); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected refresh after logout to fail, got %d", res.StatusCode)
	}
	if res := h.do(http.MethodPost, "/v1/auth/staff/logout", "", withXRW); res.StatusCode != http.StatusNoContent {
		t.Fatalf("logout without cookie must succeed, got %d", res.StatusCode)
	}
}

func assertCookiesCleared(t *testing.T, res *response) {
	t.Helper()
	for _, name := range []string{auth.AccessTokenCookieName, auth.RefreshTokenCookieName} {
		c := cookieByName(res, name)
		if c == nil || c.MaxAge >= 0 || c.Value != "" || !c.Secure || !c.HttpOnly {
			t.Errorf("expected %s to be cleared, got %+v", name, c)
		}
	}
}

func TestClientIP(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = "[2001:db8::1]:443"
	r.Header.Set("X-Real-Ip", "198.51.100.9")
	if got := auth.ClientIP(r, false); got != "2001:db8::1" {
		t.Fatalf("unexpected ip %q", got)
	}
	r.RemoteAddr = "garbage"
	if got := auth.ClientIP(r, false); got != "garbage" {
		t.Fatalf("unexpected ip %q", got)
	}
}

func TestClientIPBehindTrustedProxy(t *testing.T) {
	const peer = "100.64.0.3"
	cases := map[string]struct {
		header http.Header
		want   string
	}{
		"address from the proxy":    {http.Header{"X-Real-Ip": {"198.51.100.9"}}, "198.51.100.9"},
		"IPv6":                      {http.Header{"X-Real-Ip": {"2001:DB8::9"}}, "2001:db8::9"},
		"IPv4 mapped to IPv6":       {http.Header{"X-Real-Ip": {"::ffff:198.51.100.9"}}, "198.51.100.9"},
		"forged X-Forwarded-For":    {http.Header{"X-Forwarded-For": {"192.0.2.66"}, "X-Real-Ip": {"198.51.100.9"}}, "198.51.100.9"},
		"only X-Forwarded-For":      {http.Header{"X-Forwarded-For": {"192.0.2.66"}}, peer},
		"no header":                 {http.Header{}, peer},
		"not an address":            {http.Header{"X-Real-Ip": {"evil"}}, peer},
		"list in one header":        {http.Header{"X-Real-Ip": {"192.0.2.66, 198.51.100.9"}}, peer},
		"forged header next to it":  {http.Header{"X-Real-Ip": {"192.0.2.66", "198.51.100.9"}}, peer},
		"address with a zone":       {http.Header{"X-Real-Ip": {"fe80::1%eth0"}}, peer},
		"address with a port":       {http.Header{"X-Real-Ip": {"198.51.100.9:80"}}, peer},
		"other client address name": {http.Header{"True-Client-Ip": {"192.0.2.66"}}, peer},
	}
	for name, tc := range cases {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = peer + ":4711"
		r.Header = tc.header
		if got := auth.ClientIP(r, true); got != tc.want {
			t.Errorf("%s: got %q, want %q", name, got, tc.want)
		}
	}
}

// Behind the proxy every request has the same peer, so a stranger must not be
// able to block the account for its owner, nor to avoid the block with a
// forged header.
func TestLoginThrottleBehindTrustedProxy(t *testing.T) {
	h := newHarness(t)
	h.cfg.TrustProxy = true
	login := func(ip, forged, password string) int {
		return h.do(http.MethodPost, "/v1/auth/staff/login", `{"email":"admin@example.com","password":"`+password+`"}`, withXRW,
			func(r *http.Request) {
				r.Header.Set("X-Real-Ip", ip)
				r.Header.Set("X-Forwarded-For", forged)
			}).StatusCode
	}
	for i := range auth.MaxFailedLoginAttempts {
		if code := login("198.51.100.9", fmt.Sprintf("192.0.2.%d", i), "wrong password"); code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: expected 401, got %d", i+1, code)
		}
	}
	if code := login("198.51.100.9", "192.0.2.99", testPassword); code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 despite a new X-Forwarded-For, got %d", code)
	}
	if code := login("198.51.100.10", "198.51.100.9", testPassword); code != http.StatusOK {
		t.Fatalf("another client must not be blocked, got %d", code)
	}
}

func TestLoginThrottleIgnoresRealIPByDefault(t *testing.T) {
	h := newHarness(t)
	for i := range auth.MaxFailedLoginAttempts + 1 {
		res := h.do(http.MethodPost, "/v1/auth/staff/login", `{"email":"admin@example.com","password":"wrong password"}`, withXRW,
			func(r *http.Request) { r.Header.Set("X-Real-Ip", fmt.Sprintf("192.0.2.%d", i)) })
		if want := i == auth.MaxFailedLoginAttempts; (res.StatusCode == http.StatusTooManyRequests) != want {
			t.Fatalf("attempt %d: unexpected status %d", i+1, res.StatusCode)
		}
	}
}

func TestPublicArticlesNeedNoAuthentication(t *testing.T) {
	h := newHarness(t)
	h.db.ExpectQuery(`FROM articles a`).WithArgs("cs", 100, 0).WillReturnRows(sqlmock.NewRows(nil))

	res := h.do(http.MethodGet, "/v1/articles", "")
	if res.StatusCode != http.StatusOK || strings.TrimSpace(res.Body) != `{"data":[]}` {
		t.Fatalf("expected public empty list, got %d %s", res.StatusCode, res.Body)
	}
}

func TestPublicArticlesUseConfiguredImagesBaseURL(t *testing.T) {
	h := newHarness(t)
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	h.db.ExpectQuery(`FROM articles a`).WithArgs("cs", 100, 0).WillReturnRows(sqlmock.NewRows([]string{
		"id", "author_id", "published_at", "created_at", "updated_at", "deleted_at", "cover_image_key",
		"t_id", "language", "title", "perex", "slug", "content_html", "reading_minutes",
		"is_machine_translated", "cover_image_alt", "t_created_at", "t_updated_at",
	}).AddRow(42, 1, now, now, now, nil, "articles/42/abc", 7, "cs", "T", "P", "t", "<p>x</p>", 1, false, "Popis", now, now))

	res := h.do(http.MethodGet, "/v1/articles", "")
	want := `"cover_image_url":"` + testImagesBaseURL + `/articles/42/abc/card.jpg"`
	if res.StatusCode != http.StatusOK || !strings.Contains(res.Body, want) {
		t.Fatalf("expected absolute card URL from config, got %d %s", res.StatusCode, res.Body)
	}
}

var adminArticleRoutes = []struct{ method, path string }{
	{http.MethodGet, "/v1/admin/articles"},
	{http.MethodPost, "/v1/admin/articles"},
	{http.MethodGet, "/v1/admin/articles/x"},
	{http.MethodPut, "/v1/admin/articles/x"},
	{http.MethodDelete, "/v1/admin/articles/x"},
	{http.MethodPost, "/v1/admin/articles/x/publish"},
	{http.MethodPost, "/v1/admin/articles/x/unpublish"},
	{http.MethodPut, "/v1/admin/articles/x/cover"},
	{http.MethodDelete, "/v1/admin/articles/x/cover"},
}

type fakeImageStore struct {
	objects map[string]string
	keys    []string
}

func (f *fakeImageStore) Get(_ context.Context, key string) (*storage.Object, error) {
	f.keys = append(f.keys, key)
	body, ok := f.objects[key]
	if !ok {
		return nil, storage.ErrNotFound
	}
	return &storage.Object{Body: io.NopCloser(strings.NewReader(body)), Size: int64(len(body)), ETag: "e1"}, nil
}

const routeImageKey = "articles/42/0b8f2c1e-6d0a-4c3e-9a51-7f1d2e3c4b5a/card.jpg"

func TestImagesRouteIsPublicAndServesTheBuiltCoverURLs(t *testing.T) {
	store := &fakeImageStore{objects: map[string]string{routeImageKey: "jpeg"}}
	h := newHarnessWith(t, "http://localhost:3001/images", store)
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	h.db.ExpectQuery(`FROM articles a`).WithArgs("cs", 100, 0).WillReturnRows(sqlmock.NewRows([]string{
		"id", "author_id", "published_at", "created_at", "updated_at", "deleted_at", "cover_image_key",
		"t_id", "language", "title", "perex", "slug", "content_html", "reading_minutes",
		"is_machine_translated", "cover_image_alt", "t_created_at", "t_updated_at",
	}).AddRow(42, 1, now, now, now, nil, strings.TrimSuffix(routeImageKey, "/card.jpg"), 7, "cs", "T", "P", "t", "<p>x</p>", 1, false, "Popis", now, now))

	list := h.do(http.MethodGet, "/v1/articles", "")
	var payload struct {
		Data []struct {
			CoverImageURL string `json:"cover_image_url"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(list.Body), &payload); err != nil || len(payload.Data) != 1 {
		t.Fatalf("unexpected list %d %s", list.StatusCode, list.Body)
	}
	coverURL := payload.Data[0].CoverImageURL
	if coverURL != "http://localhost:3001/images/"+routeImageKey {
		t.Fatalf("unexpected cover URL %q", coverURL)
	}

	// Anonymous, cross-origin, no cookies and no X-Requested-With.
	path := strings.TrimPrefix(coverURL, "http://localhost:3001")
	res := h.do(http.MethodGet, path, "", func(r *http.Request) { r.Header.Set("Origin", "https://www.example.org") })
	if res.StatusCode != http.StatusOK || res.Body != "jpeg" {
		t.Fatalf("expected the image, got %d %s", res.StatusCode, res.Body)
	}
	if res.Header.Get("Content-Type") != "image/jpeg" || res.Header.Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Errorf("unexpected image headers %v", res.Header)
	}
	if res.Header.Get("Set-Cookie") != "" {
		t.Error("image responses must not set cookies")
	}
	if len(store.keys) != 1 || store.keys[0] != routeImageKey {
		t.Errorf("expected one read of the variant key, got %v", store.keys)
	}

	if res := h.do(http.MethodGet, "/images/backups/db.sql", ""); res.StatusCode != http.StatusNotFound {
		t.Errorf("non-variant keys must be 404, got %d", res.StatusCode)
	}
}

func TestImagesRouteWithoutStorageIsUnavailable(t *testing.T) {
	h := newHarness(t)
	if res := h.do(http.MethodGet, "/images/"+routeImageKey, ""); res.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d %s", res.StatusCode, res.Body)
	}
}

func TestAdminArticlesRequireAuthentication(t *testing.T) {
	h := newHarness(t)
	for _, route := range adminArticleRoutes {
		res := h.do(route.method, route.path, `{"title":"x"}`, withXRW)
		if res.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s %s: expected 401 without session, got %d", route.method, route.path, res.StatusCode)
		}
	}
}

func TestAdminArticleMutationsRequireXRequestedWith(t *testing.T) {
	h := newHarness(t)
	access := cookieByName(h.login(t), auth.AccessTokenCookieName)
	for _, route := range adminArticleRoutes {
		if route.method == http.MethodGet {
			continue
		}
		res := h.do(route.method, route.path, `{"title":"x"}`, withCookies(access))
		if res.StatusCode != http.StatusForbidden {
			t.Errorf("%s %s: expected 403 without X-Requested-With, got %d", route.method, route.path, res.StatusCode)
		}
	}
}

func TestAdminArticlesReachHandlersWhenAuthenticated(t *testing.T) {
	h := newHarness(t)
	access := cookieByName(h.login(t), auth.AccessTokenCookieName)
	for _, route := range adminArticleRoutes {
		if route.path == "/v1/admin/articles" {
			continue
		}
		// The non-numeric ID is rejected by the handler, proving the request
		// passed authentication and CSRF checks without touching the database.
		res := h.do(route.method, route.path, `{"title":"x"}`, withXRW, withCookies(access))
		if res.StatusCode != http.StatusBadRequest {
			t.Errorf("%s %s: expected 400 from handler, got %d %s", route.method, route.path, res.StatusCode, res.Body)
		}
		if res.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("%s %s: admin responses must not be cached", route.method, route.path)
		}
	}
}
