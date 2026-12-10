package server

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Juliemelich/persefona-api/internal/auth"
	"github.com/Juliemelich/persefona-api/internal/config"
	"github.com/Juliemelich/persefona-api/internal/health"
)

// The local development cookie names. They are spelled out here, not taken
// from the auth package, so a renamed constant cannot silently pass.
const (
	localAccessCookie  = "persefona_local_access"
	localRefreshCookie = "persefona_local_refresh"
)

// envHarness builds the router exactly as startup does: configuration comes
// from config.FromEnv over a synthetic environment (never .env or the shell).
// env holds only the variables to set; a missing key is an unset variable.
func envHarness(t *testing.T, env map[string]string) *harness {
	t.Helper()
	vars := map[string]string{
		"DB_CONNECTION_STRING": "postgres://synthetic@localhost:5434/persefona?sslmode=disable",
		"VALKEY_ADDRESS":       "localhost:6380",
		"JWT_SECRET":           strings.Repeat("j", 32),
		"HMAC_SECRET_KEY":      strings.Repeat("h", 32),
		"CORS_ALLOWED_ORIGINS": "http://localhost:5174",
	}
	for k, v := range env {
		vars[k] = v
	}
	cfg, err := config.FromEnv(func(key string) string { return vars[key] })
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	return newHarnessFromConfig(t, cfg, nil, health.NewReadiness(time.Second))
}

// socketClient sends requests over a real loopback TCP connection, so the
// server sees genuine RemoteAddr and local socket addresses.
type socketClient struct {
	srv    *httptest.Server
	client *http.Client
	port   string
}

func serveHTTP(t *testing.T, h *harness) *socketClient {
	t.Helper()
	return newSocketClient(t, httptest.NewServer(h.handler))
}

func serveTLS(t *testing.T, h *harness) *socketClient {
	t.Helper()
	return newSocketClient(t, httptest.NewTLSServer(h.handler))
}

func newSocketClient(t *testing.T, srv *httptest.Server) *socketClient {
	t.Helper()
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return &socketClient{srv: srv, client: srv.Client(), port: u.Port()}
}

func (c *socketClient) do(t *testing.T, method, path, host, body string, opts ...requestOption) *response {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, c.srv.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if host != "" {
		req.Host = host
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, opt := range opts {
		opt(req)
	}
	res, err := c.client.Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer res.Body.Close()
	resBody, _ := io.ReadAll(res.Body)
	return &response{StatusCode: res.StatusCode, Header: res.Header, Body: string(resBody), cookies: res.Cookies()}
}

const loginBody = `{"email":"admin@example.com","password":"` + testPassword + `"}`

func (c *socketClient) login(t *testing.T, host string) *response {
	t.Helper()
	res := c.do(t, http.MethodPost, "/v1/auth/staff/login", host, loginBody, withXRW)
	if res.StatusCode != http.StatusOK {
		t.Fatalf("login failed: %d", res.StatusCode)
	}
	return res
}

// renamed returns a request cookie carrying c's value under another name.
func renamed(c *http.Cookie, name string) *http.Cookie {
	return &http.Cookie{Name: name, Value: c.Value}
}

// fromLoopback makes an in-process request look as if it arrived on a
// loopback socket: peer and local addresses as an http.Server would set them.
func fromLoopback(remote, local string) requestOption {
	return func(r *http.Request) {
		r.RemoteAddr = remote
		if local != "" {
			addr, err := net.ResolveTCPAddr("tcp", local)
			if err != nil {
				panic(err)
			}
			*r = *r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, addr))
		}
	}
}

func withHost(host string) requestOption { return func(r *http.Request) { r.Host = host } }

type cookieNames struct{ access, refresh string }

var (
	productionNames = cookieNames{auth.AccessTokenCookieName, auth.RefreshTokenCookieName}
	localNames      = cookieNames{localAccessCookie, localRefreshCookie}
)

// assertIssued checks that res set exactly the expected pair of session
// cookies with the expected attributes, and none of the other pair.
func assertIssued(t *testing.T, res *response, want cookieNames, secure bool) {
	t.Helper()
	other := localNames
	if want == localNames {
		other = productionNames
	}
	for _, name := range []string{other.access, other.refresh} {
		if cookieByName(res, name) != nil {
			t.Errorf("unexpected cookie %s", name)
		}
	}
	access, refresh := cookieByName(res, want.access), cookieByName(res, want.refresh)
	if access == nil || refresh == nil {
		names := []string{}
		for _, c := range res.Cookies() {
			names = append(names, c.Name)
		}
		t.Fatalf("expected cookies %s and %s, got %v", want.access, want.refresh, names)
	}
	for _, c := range []*http.Cookie{access, refresh} {
		if c.Secure != secure || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Domain != "" {
			t.Errorf("%s: expected Secure=%v HttpOnly SameSite=Lax host-only, got Secure=%v HttpOnly=%v SameSite=%v Domain=%q",
				c.Name, secure, c.Secure, c.HttpOnly, c.SameSite, c.Domain)
		}
	}
	if access.Path != "/" || refresh.Path != "/v1/auth" {
		t.Errorf("unexpected paths %q and %q", access.Path, refresh.Path)
	}
}

func assertCleared(t *testing.T, res *response, want cookieNames, secure bool) {
	t.Helper()
	assertIssued(t, res, want, secure)
	for _, name := range []string{want.access, want.refresh} {
		if c := cookieByName(res, name); c.MaxAge >= 0 || c.Value != "" {
			t.Errorf("expected %s to be cleared, got MaxAge=%d", name, c.MaxAge)
		}
	}
}

// assertProductionLifecycle runs login, userinfo, refresh and logout against
// host and requires the production cookies throughout; the same tokens under
// the local names must never be accepted.
func assertProductionLifecycle(t *testing.T, c *socketClient, host string, opts ...requestOption) {
	t.Helper()
	login := c.do(t, http.MethodPost, "/v1/auth/staff/login", host, loginBody, append([]requestOption{withXRW}, opts...)...)
	if login.StatusCode != http.StatusOK {
		t.Fatalf("login failed: %d", login.StatusCode)
	}
	assertIssued(t, login, productionNames, true)
	access := cookieByName(login, auth.AccessTokenCookieName)
	refresh := cookieByName(login, auth.RefreshTokenCookieName)

	userinfo := func(cookie *http.Cookie) int {
		return c.do(t, http.MethodGet, "/v1/auth/staff/userinfo", host, "", append([]requestOption{withCookies(cookie)}, opts...)...).StatusCode
	}
	if got := userinfo(renamed(access, localAccessCookie)); got != http.StatusUnauthorized {
		t.Errorf("local access cookie name must be rejected, got %d", got)
	}
	if got := userinfo(access); got != http.StatusOK {
		t.Errorf("production access cookie must be accepted, got %d", got)
	}

	refreshWith := func(cookie *http.Cookie) *response {
		return c.do(t, http.MethodPost, "/v1/auth/staff/refresh", host, "", append([]requestOption{withXRW, withCookies(cookie)}, opts...)...)
	}
	rejected := refreshWith(renamed(refresh, localRefreshCookie))
	if rejected.StatusCode != http.StatusUnauthorized {
		t.Errorf("local refresh cookie name must be rejected, got %d", rejected.StatusCode)
	}
	assertCleared(t, rejected, productionNames, true)

	refreshed := refreshWith(refresh)
	if refreshed.StatusCode != http.StatusOK {
		t.Fatalf("production refresh cookie must be accepted, got %d", refreshed.StatusCode)
	}
	assertIssued(t, refreshed, productionNames, true)

	logout := c.do(t, http.MethodPost, "/v1/auth/staff/logout", host, "",
		append([]requestOption{withXRW, withCookies(cookieByName(refreshed, auth.RefreshTokenCookieName))}, opts...)...)
	if logout.StatusCode != http.StatusNoContent {
		t.Fatalf("logout: %d", logout.StatusCode)
	}
	assertCleared(t, logout, productionNames, true)
}

func TestCookiePolicyWithoutExplicitDevelopmentIsProduction(t *testing.T) {
	// Every request is otherwise eligible: direct, plain HTTP, loopback peer
	// and socket, Host localhost. Unset ENV is the config default
	// "development" and must still be production.
	cases := map[string]map[string]string{
		"unset ENV":           {},
		"empty ENV":           {"ENV": ""},
		"production":          {"ENV": "production"},
		"staging":             {"ENV": "staging"},
		"capitalized":         {"ENV": "Development"},
		"leading space":       {"ENV": " development"},
		"trailing space":      {"ENV": "development "},
		"dev":                 {"ENV": "dev"},
		"local":               {"ENV": "local"},
		"development suffix":  {"ENV": "development2"},
		"development+prod":    {"ENV": "development,production"},
		"newline development": {"ENV": "development\n"},
	}
	for name, env := range cases {
		t.Run(name, func(t *testing.T) {
			c := serveHTTP(t, envHarness(t, env))
			assertProductionLifecycle(t, c, "localhost:"+c.port)
			assertProductionLifecycle(t, c, "127.0.0.1:"+c.port)
		})
	}
}

func TestCookiePolicyUnsetEnvKeepsConfigDefault(t *testing.T) {
	h := envHarness(t, nil)
	if h.cfg.Env != "development" {
		t.Fatalf("unset ENV must keep the config default, got %q", h.cfg.Env)
	}
}

func TestLocalCookiePolicyLifecycle(t *testing.T) {
	for _, hostFormat := range []string{"localhost:%s", "127.0.0.1:%s", "localhost", "127.0.0.1"} {
		t.Run(hostFormat, func(t *testing.T) {
			h := envHarness(t, map[string]string{"ENV": "development"})
			c := serveHTTP(t, h)
			host := strings.ReplaceAll(hostFormat, "%s", c.port)

			login := c.login(t, host)
			assertIssued(t, login, localNames, false)
			access, refresh := cookieByName(login, localAccessCookie), cookieByName(login, localRefreshCookie)
			if access.MaxAge != int(auth.DefaultAccessTokenExpiration.Seconds()) ||
				refresh.MaxAge != int(auth.DefaultRefreshTokenExpiration.Seconds()) {
				t.Errorf("unexpected lifetimes %d and %d", access.MaxAge, refresh.MaxAge)
			}

			userinfo := func(cookie *http.Cookie) int {
				return c.do(t, http.MethodGet, "/v1/auth/staff/userinfo", host, "", withCookies(cookie)).StatusCode
			}
			if got := userinfo(access); got != http.StatusOK {
				t.Fatalf("local access cookie must be accepted, got %d", got)
			}
			if got := userinfo(renamed(access, auth.AccessTokenCookieName)); got != http.StatusUnauthorized {
				t.Errorf("no fallback to the production access name, got %d", got)
			}

			refreshWith := func(cookie *http.Cookie) *response {
				return c.do(t, http.MethodPost, "/v1/auth/staff/refresh", host, "", withXRW, withCookies(cookie))
			}
			noFallback := refreshWith(renamed(refresh, auth.RefreshTokenCookieName))
			if noFallback.StatusCode != http.StatusUnauthorized {
				t.Errorf("no fallback to the production refresh name, got %d", noFallback.StatusCode)
			}
			assertCleared(t, noFallback, localNames, false)

			refreshed := refreshWith(refresh)
			if refreshed.StatusCode != http.StatusOK {
				t.Fatalf("local refresh cookie must be accepted, got %d", refreshed.StatusCode)
			}
			assertIssued(t, refreshed, localNames, false)
			if cookieByName(refreshed, localRefreshCookie).Value == refresh.Value {
				t.Error("expected a rotated refresh cookie")
			}

			changed := c.do(t, http.MethodPatch, "/v1/auth/staff/profile/password", host,
				`{"current_password":"`+testPassword+`","new_password":"another synthetic passphrase"}`,
				withXRW, withCookies(cookieByName(refreshed, localAccessCookie)))
			if changed.StatusCode != http.StatusOK {
				t.Fatalf("password change: %d", changed.StatusCode)
			}
			assertIssued(t, changed, localNames, false)

			reused := refreshWith(refresh)
			if reused.StatusCode != http.StatusUnauthorized {
				t.Fatalf("expected the rotated token to be rejected, got %d", reused.StatusCode)
			}
			assertCleared(t, reused, localNames, false)

			current := cookieByName(changed, localRefreshCookie)
			logout := c.do(t, http.MethodPost, "/v1/auth/staff/logout", host, "", withXRW, withCookies(current))
			if logout.StatusCode != http.StatusNoContent {
				t.Fatalf("logout: %d", logout.StatusCode)
			}
			assertCleared(t, logout, localNames, false)
			if res := refreshWith(current); res.StatusCode != http.StatusUnauthorized {
				t.Errorf("logout must revoke the family, got %d", res.StatusCode)
			}
		})
	}
}

func TestLocalCookiePolicyIgnoresProxyHeaders(t *testing.T) {
	headers := map[string]string{
		"Forwarded":           "for=127.0.0.1;proto=http;host=localhost",
		"X-Forwarded-For":     "127.0.0.1",
		"X-Forwarded-Proto":   "http",
		"X-Forwarded-Host":    "localhost",
		"X-Forwarded-Port":    "3001",
		"X-Forwarded-Scheme":  "http",
		"X-Forwarded-Ssl":     "off",
		"X-Real-Ip":           "127.0.0.1",
		"Via":                 "1.1 proxy",
		"True-Client-Ip":      "127.0.0.1",
		"Cf-Connecting-Ip":    "127.0.0.1",
		"X-Client-Ip":         "127.0.0.1",
		"X-Cluster-Client-Ip": "127.0.0.1",
	}
	for name, value := range headers {
		t.Run(name, func(t *testing.T) {
			c := serveHTTP(t, envHarness(t, map[string]string{"ENV": "development"}))
			assertProductionLifecycle(t, c, "localhost:"+c.port, func(r *http.Request) { r.Header.Set(name, value) })
		})
	}
}

func TestLocalCookiePolicyRequiresPlainHTTP(t *testing.T) {
	c := serveTLS(t, envHarness(t, map[string]string{"ENV": "development"}))
	assertProductionLifecycle(t, c, "localhost:"+c.port)
	assertProductionLifecycle(t, c, "127.0.0.1:"+c.port)
}

// loginIn performs an in-process login, letting tests control the peer and
// local socket addresses and the Host precisely.
func loginIn(h *harness, opts ...requestOption) *response {
	return h.do(http.MethodPost, "/v1/auth/staff/login", loginBody, append([]requestOption{withXRW}, opts...)...)
}

func TestLocalCookiePolicyEligibility(t *testing.T) {
	const (
		v4Peer  = "127.0.0.1:50000"
		v6Peer  = "[::1]:50000"
		v4Local = "127.0.0.1:3001"
		v6Local = "[::1]:3001"
	)
	eligible := []struct {
		name              string
		host, peer, local string
	}{
		{"localhost v4", "localhost:3001", v4Peer, v4Local},
		{"localhost v6 peer", "localhost:3001", v6Peer, v6Local},
		{"localhost without port", "localhost", v4Peer, v4Local},
		{"127.0.0.1", "127.0.0.1:3001", v4Peer, v4Local},
		{"127.0.0.1 without port", "127.0.0.1", v4Peer, v4Local},
		{"other loopback peer", "localhost:3001", "127.0.0.2:50000", v4Local},
	}
	for _, tc := range eligible {
		t.Run("eligible/"+tc.name, func(t *testing.T) {
			h := envHarness(t, map[string]string{"ENV": "development"})
			assertIssued(t, loginIn(h, withHost(tc.host), fromLoopback(tc.peer, tc.local)), localNames, false)
		})
	}

	ineligible := []struct {
		name              string
		host, peer, local string
		extra             requestOption
	}{
		{"empty host", "", v4Peer, v4Local, nil},
		{"uppercase host", "LOCALHOST:3001", v4Peer, v4Local, nil},
		{"trailing dot", "localhost.:3001", v4Peer, v4Local, nil},
		{"suffix", "localhost.example.com:3001", v4Peer, v4Local, nil},
		{"prefix", "evil-localhost:3001", v4Peer, v4Local, nil},
		{"subdomain", "app.localhost:3001", v4Peer, v4Local, nil},
		{"nip.io", "127.0.0.1.nip.io:3001", v4Peer, v4Local, nil},
		{"other loopback host", "127.0.0.2:3001", v4Peer, v4Local, nil},
		{"short IPv4", "127.1:3001", v4Peer, v4Local, nil},
		{"IPv6 host", "[::1]:3001", v6Peer, v6Local, nil},
		{"bare IPv6 host", "::1", v6Peer, v6Local, nil},
		{"empty port", "localhost:", v4Peer, v4Local, nil},
		{"named port", "localhost:http", v4Peer, v4Local, nil},
		{"zero port", "localhost:0", v4Peer, v4Local, nil},
		{"leading zero port", "localhost:03001", v4Peer, v4Local, nil},
		{"signed port", "localhost:+3001", v4Peer, v4Local, nil},
		{"port too large", "localhost:65536", v4Peer, v4Local, nil},
		{"double port", "localhost:3001:3002", v4Peer, v4Local, nil},
		{"userinfo", "user@localhost:3001", v4Peer, v4Local, nil},
		{"space", "localhost :3001", v4Peer, v4Local, nil},
		{"127 host with IPv6 peer", "127.0.0.1:3001", v6Peer, v6Local, nil},
		{"non-loopback peer", "localhost:3001", "203.0.113.7:50000", v4Local, nil},
		{"private peer", "localhost:3001", "192.168.1.20:50000", v4Local, nil},
		{"unspecified peer", "localhost:3001", "0.0.0.0:50000", v4Local, nil},
		{"malformed peer", "localhost:3001", "127.0.0.1", v4Local, nil},
		{"peer hostname", "localhost:3001", "localhost:50000", v4Local, nil},
		{"non-loopback local socket", "localhost:3001", v4Peer, "192.168.1.10:3001", nil},
		{"unspecified local socket", "localhost:3001", v4Peer, "0.0.0.0:3001", nil},
		{"missing local socket", "localhost:3001", v4Peer, "", nil},
		{"TLS", "localhost:3001", v4Peer, v4Local, func(r *http.Request) { r.TLS = &tls.ConnectionState{} }},
		{"empty X-Forwarded-For", "localhost:3001", v4Peer, v4Local, func(r *http.Request) { r.Header["X-Forwarded-For"] = []string{""} }},
		{"empty Forwarded", "localhost:3001", v4Peer, v4Local, func(r *http.Request) { r.Header["Forwarded"] = []string{""} }},
		{"Origin does not help", "evil.example.com", v4Peer, v4Local, func(r *http.Request) { r.Header.Set("Origin", "http://localhost:5174") }},
	}
	for _, tc := range ineligible {
		t.Run("ineligible/"+tc.name, func(t *testing.T) {
			h := envHarness(t, map[string]string{"ENV": "development"})
			opts := []requestOption{withHost(tc.host), fromLoopback(tc.peer, tc.local)}
			if tc.extra != nil {
				opts = append(opts, tc.extra)
			}
			res := loginIn(h, opts...)
			if res.StatusCode != http.StatusOK {
				t.Fatalf("login: %d", res.StatusCode)
			}
			assertIssued(t, res, productionNames, true)
		})
	}
}

func TestLocalCookiePolicyAppliesToMiddlewareReads(t *testing.T) {
	h := envHarness(t, map[string]string{"ENV": "development"})
	loopback := fromLoopback("127.0.0.1:50000", "127.0.0.1:3001")
	access := cookieByName(loginIn(h, withHost("localhost:3001"), loopback), localAccessCookie)
	if access == nil {
		t.Fatal("expected a local access cookie")
	}

	// The same local cookie is not honored on a request that is not eligible.
	for name, opts := range map[string][]requestOption{
		"proxied":      {withHost("localhost:3001"), loopback, func(r *http.Request) { r.Header.Set("X-Forwarded-For", "127.0.0.1") }},
		"remote peer":  {withHost("localhost:3001"), fromLoopback("203.0.113.7:50000", "127.0.0.1:3001")},
		"foreign host": {withHost("persefona.example.com"), loopback},
	} {
		res := h.do(http.MethodGet, "/v1/auth/staff/userinfo", "", append(opts, withCookies(access))...)
		if res.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s: local cookie must be ignored, got %d", name, res.StatusCode)
		}
	}
}
