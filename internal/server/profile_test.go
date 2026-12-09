package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/Juliemelich/persefona-api/internal/auth"
	"github.com/Juliemelich/persefona-api/internal/staff"
)

const (
	profileEmailPath    = "/v1/auth/staff/profile/email"
	profilePasswordPath = "/v1/auth/staff/profile/password"
	newTestPassword     = "a brand new passphrase"
)

// session is one browser's cookie pair.
type session struct{ access, refresh *http.Cookie }

func (h *harness) loginAs(t *testing.T, email, password string) session {
	t.Helper()
	res := h.do(http.MethodPost, "/v1/auth/staff/login", jsonBody(map[string]string{"email": email, "password": password}), withXRW)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("login failed: %d %s", res.StatusCode, res.Body)
	}
	return session{cookieByName(res, auth.AccessTokenCookieName), cookieByName(res, auth.RefreshTokenCookieName)}
}

func jsonBody(v map[string]string) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func (h *harness) changeEmail(access *http.Cookie, email, currentPassword string) *response {
	return h.do(http.MethodPatch, profileEmailPath,
		jsonBody(map[string]string{"email": email, "current_password": currentPassword}), withXRW, withCookies(access))
}

func (h *harness) changePassword(access *http.Cookie, currentPassword, newPassword string) *response {
	return h.do(http.MethodPatch, profilePasswordPath,
		jsonBody(map[string]string{"current_password": currentPassword, "new_password": newPassword}), withXRW, withCookies(access))
}

func (h *harness) userinfoStatus(access *http.Cookie) int {
	return h.do(http.MethodGet, "/v1/auth/staff/userinfo", "", withCookies(access)).StatusCode
}

func (h *harness) refreshStatus(refresh *http.Cookie) int {
	return h.do(http.MethodPost, "/v1/auth/staff/refresh", "", withXRW, withCookies(refresh)).StatusCode
}

func (h *harness) loginStatus(email, password string) int {
	return h.do(http.MethodPost, "/v1/auth/staff/login", jsonBody(map[string]string{"email": email, "password": password}), withXRW).StatusCode
}

func TestProfileEmailChangeUpdatesTheAuthenticatedAccount(t *testing.T) {
	h := newHarness(t)
	access := cookieByName(h.login(t), auth.AccessTokenCookieName)

	res := h.do(http.MethodPatch, profileEmailPath,
		`{"email":"  New.Admin@Example.com ","current_password":"`+testPassword+`"}`,
		withXRW, withCookies(access))
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d %s", res.StatusCode, res.Body)
	}
	if !strings.Contains(res.Body, `"email":"new.admin@example.com"`) || !strings.Contains(res.Body, `"id":1`) {
		t.Fatalf("expected the normalized new email in a userinfo-compatible body, got %s", res.Body)
	}
	if res.Header.Get("Cache-Control") != "no-store" {
		t.Error("profile responses must not be cached")
	}

	info := h.do(http.MethodGet, "/v1/auth/staff/userinfo", "", withCookies(access))
	if info.StatusCode != http.StatusOK || !strings.Contains(info.Body, `"email":"new.admin@example.com"`) {
		t.Fatalf("the existing session must see the new email, got %d %s", info.StatusCode, info.Body)
	}

	if got := h.loginStatus("admin@example.com", testPassword); got != http.StatusUnauthorized {
		t.Errorf("the old email must no longer log in, got %d", got)
	}
	if got := h.loginStatus("new.admin@example.com", testPassword); got != http.StatusOK {
		t.Errorf("the new email must log in, got %d", got)
	}
}

func TestProfileEmailChangeRejectsWrongCurrentPasswordWith403(t *testing.T) {
	h := newHarness(t)
	s := h.loginAs(t, "admin@example.com", testPassword)

	res := h.changeEmail(s.access, "new@example.com", "wrong password")
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 (not 401, which would trigger a refresh), got %d %s", res.StatusCode, res.Body)
	}
	if strings.Contains(res.Body, "wrong password") || !strings.Contains(res.Body, `"message"`) {
		t.Fatalf("unexpected body %s", res.Body)
	}
	if len(res.Cookies()) != 0 {
		t.Error("a failed credential check must not touch the session cookies")
	}
	if h.staff.members[1].Email != "admin@example.com" {
		t.Fatal("the email must not change")
	}
	if got := h.userinfoStatus(s.access); got != http.StatusOK {
		t.Fatalf("the session must stay valid, got %d", got)
	}
}

func TestProfileEmailChangeToSameAddressStillRequiresThePassword(t *testing.T) {
	h := newHarness(t)
	s := h.loginAs(t, "admin@example.com", testPassword)

	if res := h.changeEmail(s.access, "ADMIN@example.com", "wrong password"); res.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for a no-op change with a wrong password, got %d", res.StatusCode)
	}
	res := h.changeEmail(s.access, "ADMIN@example.com", testPassword)
	if res.StatusCode != http.StatusOK || !strings.Contains(res.Body, `"email":"admin@example.com"`) {
		t.Fatalf("expected 200 with the unchanged email, got %d %s", res.StatusCode, res.Body)
	}
}

func TestProfileEmailChangeConflictsWithAnotherAccount(t *testing.T) {
	h := newHarness(t)
	h.staff.members[2] = &staff.Staff{ID: 2, FullName: "Other", Email: "other@example.com", Password: passwordHash}
	s := h.loginAs(t, "admin@example.com", testPassword)

	res := h.changeEmail(s.access, " Other@Example.com", testPassword)
	if res.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409, got %d %s", res.StatusCode, res.Body)
	}
	if h.staff.members[1].Email != "admin@example.com" {
		t.Fatal("the email must not change")
	}
}

func TestProfileEmailChangeValidation(t *testing.T) {
	h := newHarness(t)
	s := h.loginAs(t, "admin@example.com", testPassword)

	cases := map[string]string{
		"malformed":        `{`,
		"missing email":    `{"current_password":"` + testPassword + `"}`,
		"invalid email":    `{"email":"not-an-email","current_password":"` + testPassword + `"}`,
		"missing password": `{"email":"new@example.com"}`,
		"password > 72 B":  `{"email":"new@example.com","current_password":"` + strings.Repeat("a", 73) + `"}`,
	}
	for name, body := range cases {
		res := h.do(http.MethodPatch, profileEmailPath, body, withXRW, withCookies(s.access))
		if res.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: expected 400, got %d", name, res.StatusCode)
		}
	}
	if len(h.throttle.keys) != 0 {
		t.Error("invalid requests must not count as credential failures")
	}
}

func TestProfileEndpointsRequireSessionAndXRequestedWith(t *testing.T) {
	h := newHarness(t)
	s := h.loginAs(t, "admin@example.com", testPassword)

	for _, path := range []string{profileEmailPath, profilePasswordPath} {
		body := `{"email":"new@example.com","current_password":"` + testPassword + `","new_password":"` + newTestPassword + `"}`
		if res := h.do(http.MethodPatch, path, body, withXRW); res.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s: expected 401 without a session, got %d", path, res.StatusCode)
		}
		if res := h.do(http.MethodPatch, path, body, withCookies(s.access)); res.StatusCode != http.StatusForbidden {
			t.Errorf("%s: expected 403 without X-Requested-With, got %d", path, res.StatusCode)
		}
		// The account is selected only from the session; an ID in the body
		// is ignored.
		if res := h.do(http.MethodPatch, path+"?id=2", `{"id":2}`, withXRW, withCookies(s.access)); res.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: expected 400 for an incomplete body, got %d", path, res.StatusCode)
		}
	}
	if len(h.throttle.keys) != 0 || h.staff.members[1].Email != "admin@example.com" || h.staff.members[1].SessionVersion != 0 {
		t.Fatal("rejected requests must not reach the profile logic")
	}
}

// Acceptance: two independent sessions A and B; A changes the password.
func TestPasswordChangeKeepsCallerAndEndsEveryOtherSession(t *testing.T) {
	h := newHarness(t)
	a := h.loginAs(t, "admin@example.com", testPassword)
	b := h.loginAs(t, "admin@example.com", testPassword)

	res := h.changePassword(a.access, testPassword, newTestPassword)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d %s", res.StatusCode, res.Body)
	}
	if !strings.Contains(res.Body, `"staff":{"id":1`) || !strings.Contains(res.Body, `"access_expires_in"`) {
		t.Fatalf("expected the session envelope, got %s", res.Body)
	}
	newA := session{cookieByName(res, auth.AccessTokenCookieName), cookieByName(res, auth.RefreshTokenCookieName)}
	if newA.access == nil || newA.refresh == nil || newA.access.Value == a.access.Value || newA.refresh.Value == a.refresh.Value {
		t.Fatalf("expected both cookies to rotate, got %v", res.Cookies())
	}
	if strings.Contains(res.Body, newA.access.Value) || strings.Contains(res.Body, newA.refresh.Value) || strings.Contains(res.Body, newTestPassword) {
		t.Fatal("tokens and passwords must not appear in the body")
	}

	if got := h.userinfoStatus(newA.access); got != http.StatusOK {
		t.Errorf("A's new access token must be valid, got %d", got)
	}
	if got := h.userinfoStatus(a.access); got != http.StatusUnauthorized {
		t.Errorf("A's old access token must be rejected immediately, got %d", got)
	}
	if got := h.userinfoStatus(b.access); got != http.StatusUnauthorized {
		t.Errorf("B's still time-valid access token must be rejected immediately, got %d", got)
	}
	if got := h.refreshStatus(b.refresh); got != http.StatusUnauthorized {
		t.Errorf("B's refresh token must be rejected, got %d", got)
	}
	if got := h.refreshStatus(a.refresh); got != http.StatusUnauthorized {
		t.Errorf("A's old refresh token must be rejected, got %d", got)
	}

	refreshed := h.do(http.MethodPost, "/v1/auth/staff/refresh", "", withXRW, withCookies(newA.refresh))
	if refreshed.StatusCode != http.StatusOK {
		t.Fatalf("A's new refresh token must be valid, got %d", refreshed.StatusCode)
	}
	if got := h.userinfoStatus(cookieByName(refreshed, auth.AccessTokenCookieName)); got != http.StatusOK {
		t.Errorf("an access token refreshed from A's new family must be valid, got %d", got)
	}

	if got := h.loginStatus("admin@example.com", testPassword); got != http.StatusUnauthorized {
		t.Errorf("the old password must be rejected, got %d", got)
	}
	if got := h.loginStatus("admin@example.com", newTestPassword); got != http.StatusOK {
		t.Errorf("the new password must log in, got %d", got)
	}
}

func TestPasswordChangeRejectsWrongCurrentPasswordWith403(t *testing.T) {
	h := newHarness(t)
	s := h.loginAs(t, "admin@example.com", testPassword)

	res := h.changePassword(s.access, "wrong password", newTestPassword)
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403, got %d %s", res.StatusCode, res.Body)
	}
	if len(res.Cookies()) != 0 || strings.Contains(res.Body, "wrong password") {
		t.Fatal("a failed check must not set cookies or echo input")
	}
	if h.userinfoStatus(s.access) != http.StatusOK || h.refreshStatus(s.refresh) != http.StatusOK {
		t.Fatal("the session must stay valid")
	}
	if got := h.loginStatus("admin@example.com", testPassword); got != http.StatusOK {
		t.Fatalf("the password must not change, got %d", got)
	}
}

func TestPasswordChangeValidation(t *testing.T) {
	h := newHarness(t)
	s := h.loginAs(t, "admin@example.com", testPassword)

	cases := map[string][2]string{
		"missing current":    {"", newTestPassword},
		"missing new":        {testPassword, ""},
		"11 code points":     {testPassword, "ěščřžýáíéůú"},
		"new > 72 bytes":     {testPassword, strings.Repeat("ž", 37)},
		"current > 72 bytes": {strings.Repeat("a", 73), newTestPassword},
		"same as current":    {testPassword, testPassword},
	}
	for name, c := range cases {
		if res := h.changePassword(s.access, c[0], c[1]); res.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: expected 400, got %d %s", name, res.StatusCode, res.Body)
		}
	}
	if res := h.do(http.MethodPatch, profilePasswordPath, `{`, withXRW, withCookies(s.access)); res.StatusCode != http.StatusBadRequest {
		t.Errorf("malformed: expected 400, got %d", res.StatusCode)
	}
	if len(h.throttle.keys) != 0 || h.staff.members[1].SessionVersion != 0 {
		t.Fatal("invalid requests must not count as failures or change anything")
	}
}

func TestPasswordChangeCountsCodePointsAndDoesNotTrim(t *testing.T) {
	h := newHarness(t)
	s := h.loginAs(t, "admin@example.com", testPassword)

	// 12 code points, 24 bytes.
	const unicode = "ěščřžýáíéůúň"
	res := h.changePassword(s.access, testPassword, unicode)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("12 code points must be accepted, got %d %s", res.StatusCode, res.Body)
	}

	const padded = "  padded passphrase  "
	res = h.changePassword(cookieByName(res, auth.AccessTokenCookieName), unicode, padded)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d %s", res.StatusCode, res.Body)
	}
	if got := h.loginStatus("admin@example.com", strings.TrimSpace(padded)); got != http.StatusUnauthorized {
		t.Errorf("the password must not be trimmed, trimmed login got %d", got)
	}
	if got := h.loginStatus("admin@example.com", padded); got != http.StatusOK {
		t.Errorf("the exact password must log in, got %d", got)
	}
}

func TestProfileChecksShareTheLoginThrottle(t *testing.T) {
	h := newHarness(t)
	s := h.loginAs(t, "admin@example.com", testPassword)

	// Two login failures, two email failures and one password failure for
	// the same normalized account and client IP reach the shared limit.
	for i := 0; i < 2; i++ {
		if got := h.loginStatus("ADMIN@example.com", "wrong password"); got != http.StatusUnauthorized {
			t.Fatalf("expected 401, got %d", got)
		}
		if res := h.changeEmail(s.access, "new@example.com", "wrong password"); res.StatusCode != http.StatusForbidden {
			t.Fatalf("expected 403, got %d", res.StatusCode)
		}
	}
	if res := h.changePassword(s.access, "wrong password", newTestPassword); res.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403, got %d", res.StatusCode)
	}

	want := auth.LoginThrottleKey(h.cfg.HmacSecretKey, "admin@example.com", "203.0.113.7")
	if len(h.throttle.keys) != auth.MaxFailedLoginAttempts {
		t.Fatalf("expected %d failures, got %d", auth.MaxFailedLoginAttempts, len(h.throttle.keys))
	}
	for _, key := range h.throttle.keys {
		if key != want {
			t.Fatal("every credential check must use the login throttle key of the account's current email and client IP")
		}
	}

	for name, res := range map[string]*response{
		"email":    h.changeEmail(s.access, "new@example.com", testPassword),
		"password": h.changePassword(s.access, testPassword, newTestPassword),
		"login": h.do(http.MethodPost, "/v1/auth/staff/login",
			`{"email":"admin@example.com","password":"`+testPassword+`"}`, withXRW),
	} {
		if res.StatusCode != http.StatusTooManyRequests || res.Header.Get("Retry-After") != "900" {
			t.Errorf("%s: expected 429 with Retry-After 900 even with the right password, got %d %q", name, res.StatusCode, res.Header.Get("Retry-After"))
		}
		if len(res.Cookies()) != 0 {
			t.Errorf("%s: a blocked request must not set cookies", name)
		}
	}
	if m := h.staff.members[1]; m.Email != "admin@example.com" || m.SessionVersion != 0 {
		t.Fatal("blocked requests must not change the account")
	}
}

func TestProfileChecksUseTheCurrentEmailForTheThrottle(t *testing.T) {
	h := newHarness(t)
	s := h.loginAs(t, "admin@example.com", testPassword)
	if res := h.changeEmail(s.access, "renamed@example.com", testPassword); res.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", res.StatusCode)
	}

	h.changePassword(s.access, "wrong password", newTestPassword)
	want := auth.LoginThrottleKey(h.cfg.HmacSecretKey, "renamed@example.com", "203.0.113.7")
	if len(h.throttle.keys) != 1 || h.throttle.keys[0] != want {
		t.Fatal("the throttle key must follow the account's current email")
	}
}

func TestProfileChecksFailClosedWhenTheThrottleFails(t *testing.T) {
	h := newHarness(t)
	s := h.loginAs(t, "admin@example.com", testPassword)
	h.throttle.err = errors.New("valkey down")

	for name, res := range map[string]*response{
		"email":    h.changeEmail(s.access, "new@example.com", testPassword),
		"password": h.changePassword(s.access, testPassword, newTestPassword),
	} {
		if res.StatusCode != http.StatusInternalServerError || strings.Contains(res.Body, "valkey") {
			t.Errorf("%s: expected a generic 500, got %d %s", name, res.StatusCode, res.Body)
		}
	}
	if m := h.staff.members[1]; m.Email != "admin@example.com" || m.SessionVersion != 0 {
		t.Fatal("nothing may change while the throttle is unavailable")
	}
}

// A rolled-back change (e.g. an audit failure) keeps the old credentials and
// sessions valid and discards the prepared session.
func TestPasswordChangeRollbackKeepsOldCredentials(t *testing.T) {
	h := newHarness(t)
	s := h.loginAs(t, "admin@example.com", testPassword)
	h.staff.changeErr = errors.New(`audit insert failed: "secret detail"`)

	res := h.changePassword(s.access, testPassword, newTestPassword)
	if res.StatusCode != http.StatusInternalServerError || strings.Contains(res.Body, "secret detail") {
		t.Fatalf("expected a generic 500, got %d %s", res.StatusCode, res.Body)
	}
	if len(res.Cookies()) != 0 {
		t.Fatal("no cookies may be issued for a rolled-back change")
	}
	if h.userinfoStatus(s.access) != http.StatusOK || h.refreshStatus(s.refresh) != http.StatusOK {
		t.Fatal("the existing session must stay valid")
	}
	if h.loginStatus("admin@example.com", testPassword) != http.StatusOK || h.loginStatus("admin@example.com", newTestPassword) != http.StatusUnauthorized {
		t.Fatal("the old password must stay in effect")
	}
	// The session login and the successful login check above; the family
	// prepared for the rolled-back change must be revoked.
	if got := h.store.usableFamilies(); got != 2 {
		t.Fatalf("expected only the 2 login families to stay usable, got %d", got)
	}
}

func TestEmailChangeRollbackKeepsOldEmail(t *testing.T) {
	h := newHarness(t)
	s := h.loginAs(t, "admin@example.com", testPassword)
	h.staff.changeErr = errors.New("audit insert failed")

	if res := h.changeEmail(s.access, "new@example.com", testPassword); res.StatusCode != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", res.StatusCode)
	}
	if h.staff.members[1].Email != "admin@example.com" || h.userinfoStatus(s.access) != http.StatusOK {
		t.Fatal("the email and session must be unchanged")
	}
}

// A request authorized against a snapshot that a concurrent request has
// already changed must not write, and must not revoke the winner's session.
func TestPasswordChangeLosingAConcurrentRaceDoesNotWriteOrRevokeTheWinner(t *testing.T) {
	h := newHarness(t)
	a := h.loginAs(t, "admin@example.com", testPassword)
	b := h.loginAs(t, "admin@example.com", testPassword)

	// B wins: its change commits while A's request is between the password
	// check and the write.
	var winner session
	h.staff.beforeChange = func(map[int]*staff.Staff) {
		h.staff.mu.Unlock()
		defer h.staff.mu.Lock()
		res := h.changePassword(b.access, testPassword, newTestPassword)
		if res.StatusCode != http.StatusOK {
			t.Errorf("winner: expected 200, got %d", res.StatusCode)
		}
		winner = session{cookieByName(res, auth.AccessTokenCookieName), cookieByName(res, auth.RefreshTokenCookieName)}
	}

	res := h.changePassword(a.access, testPassword, "the losing passphrase")
	if res.StatusCode != http.StatusConflict || len(res.Cookies()) != 0 {
		t.Fatalf("expected 409 without cookies, got %d %v", res.StatusCode, res.Cookies())
	}
	if h.staff.members[1].SessionVersion != 1 {
		t.Fatalf("only the winner may bump the version, got %d", h.staff.members[1].SessionVersion)
	}
	if h.userinfoStatus(winner.access) != http.StatusOK || h.refreshStatus(winner.refresh) != http.StatusOK {
		t.Fatal("the loser must not revoke the winner's session")
	}
	if h.userinfoStatus(a.access) != http.StatusUnauthorized {
		t.Fatal("the loser's old session must be rejected after the winner's change")
	}
	if h.loginStatus("admin@example.com", newTestPassword) != http.StatusOK {
		t.Fatal("the winner's password must be in effect")
	}
}

func TestEmailChangeWithAStaleSnapshotConflicts(t *testing.T) {
	h := newHarness(t)
	s := h.loginAs(t, "admin@example.com", testPassword)
	h.staff.beforeChange = func(members map[int]*staff.Staff) {
		updated := *members[1]
		updated.Email = "concurrent@example.com"
		members[1] = &updated
	}

	if res := h.changeEmail(s.access, "new@example.com", testPassword); res.StatusCode != http.StatusConflict {
		t.Fatalf("expected 409, got %d %s", res.StatusCode, res.Body)
	}
	if h.staff.members[1].Email != "concurrent@example.com" {
		t.Fatal("a stale request must not overwrite the concurrent change")
	}
}
