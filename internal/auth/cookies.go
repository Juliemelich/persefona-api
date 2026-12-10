package auth

import (
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"

	"github.com/Juliemelich/persefona-api/internal/config"
)

const (
	// AccessTokenCookieName uses the __Host- prefix: Secure, Path=/ and no
	// Domain are enforced by the browser.
	AccessTokenCookieName = "__Host-persefona_access"
	// RefreshTokenCookieName is scoped to the auth routes so it is only sent
	// to refresh and logout.
	RefreshTokenCookieName = "__Secure-persefona_refresh"

	// LocalAccessTokenCookieName and LocalRefreshTokenCookieName are the
	// unprefixed, non-Secure names used only for direct plain-HTTP loopback
	// requests in explicit development (see cookiePolicyFor). They are
	// distinct so a local cookie is never read as a production one.
	LocalAccessTokenCookieName  = "persefona_local_access"
	LocalRefreshTokenCookieName = "persefona_local_refresh"

	accessTokenCookiePath  = "/"
	refreshTokenCookiePath = "/v1/auth"
)

// cookiePolicy names the session cookies and their Secure attribute. One
// policy is chosen per request and used for issuing, reading and clearing.
type cookiePolicy struct {
	accessName  string
	refreshName string
	secure      bool
}

var (
	productionCookiePolicy = cookiePolicy{AccessTokenCookieName, RefreshTokenCookieName, true}
	localCookiePolicy      = cookiePolicy{LocalAccessTokenCookieName, LocalRefreshTokenCookieName, false}
)

// cookiePolicyFor returns the production policy unless the local exception
// applies. Some browsers (Safari) never send Secure cookies over plain
// http://localhost, so local development needs non-Secure cookies. The
// exception requires all of:
//
//   - the ENV variable explicitly set to exactly "development" (the config
//     default for an unset ENV does not count);
//   - a plain-HTTP request (no TLS) without any proxy/forwarding header;
//   - Host exactly "localhost" or "127.0.0.1", optionally with a numeric port;
//   - a loopback peer address (RemoteAddr) and a loopback local socket
//     address (http.LocalAddrContextKey), both set by net/http from the
//     connection, never from headers.
//
// Anything else, including a missing or unparsable address, fails secure.
func cookiePolicyFor(cfg *config.Config, r *http.Request) cookiePolicy {
	if cfg == nil || !cfg.ExplicitDevelopment || !isDirectLoopbackHTTP(r) {
		return productionCookiePolicy
	}
	return localCookiePolicy
}

// proxyHeaders indicate that the request passed through a proxy or claims
// another origin. Their mere presence (even empty) disables the exception.
var proxyHeaders = []string{
	"Forwarded",
	"Via",
	"X-Forwarded-For",
	"X-Forwarded-Host",
	"X-Forwarded-Proto",
	"X-Forwarded-Port",
	"X-Forwarded-Scheme",
	"X-Forwarded-Ssl",
	"X-Forwarded-Server",
	"X-Original-Forwarded-For",
	"X-Real-Ip",
	"X-Client-Ip",
	"X-Cluster-Client-Ip",
	"X-Url-Scheme",
	"Front-End-Https",
	"True-Client-Ip",
	"Cf-Connecting-Ip",
	"Cf-Visitor",
	"Fastly-Client-Ip",
}

func isDirectLoopbackHTTP(r *http.Request) bool {
	if r.TLS != nil {
		return false
	}
	for _, name := range proxyHeaders {
		if _, ok := r.Header[name]; ok {
			return false
		}
	}

	host, ok := parseLocalHost(r.Host)
	if !ok {
		return false
	}

	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	peerAddr := peer.Addr().Unmap()
	if !peerAddr.IsLoopback() {
		return false
	}
	// 127.0.0.1 is only reachable over IPv4; localhost may resolve to ::1.
	if host == "127.0.0.1" && !peerAddr.Is4() {
		return false
	}

	local, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
	if !ok || local == nil {
		return false
	}
	localAddr, err := netip.ParseAddrPort(local.String())
	if err != nil {
		return false
	}
	return localAddr.Addr().Unmap().IsLoopback()
}

// parseLocalHost accepts exactly "localhost" or "127.0.0.1", optionally
// followed by ":" and a decimal port 1-65535 without sign or leading zero.
func parseLocalHost(hostport string) (string, bool) {
	host, port, hasPort := strings.Cut(hostport, ":")
	if host != "localhost" && host != "127.0.0.1" {
		return "", false
	}
	if !hasPort {
		return host, true
	}
	if port == "" || port[0] == '0' || len(port) > 5 {
		return "", false
	}
	for _, c := range port {
		if c < '0' || c > '9' {
			return "", false
		}
	}
	if n, err := strconv.Atoi(port); err != nil || n > 65535 {
		return "", false
	}
	return host, true
}

func (p cookiePolicy) newCookie(name, value, path string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     path,
		MaxAge:   maxAge,
		Secure:   p.secure,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	}
}

func (p cookiePolicy) setSession(w http.ResponseWriter, session *Session) {
	http.SetCookie(w, p.newCookie(
		p.accessName,
		session.AccessToken,
		accessTokenCookiePath,
		int(session.AccessExpiresAt.Sub(session.IssuedAt).Seconds()),
	))
	http.SetCookie(w, p.newCookie(
		p.refreshName,
		session.RefreshToken,
		refreshTokenCookiePath,
		int(session.RefreshExpiresAt.Sub(session.IssuedAt).Seconds()),
	))
}

func (p cookiePolicy) clearSession(w http.ResponseWriter) {
	http.SetCookie(w, p.newCookie(p.accessName, "", accessTokenCookiePath, -1))
	http.SetCookie(w, p.newCookie(p.refreshName, "", refreshTokenCookiePath, -1))
}

func (p cookiePolicy) accessToken(r *http.Request) string {
	return cookieValue(r, p.accessName)
}

func (p cookiePolicy) refreshToken(r *http.Request) string {
	return cookieValue(r, p.refreshName)
}

func cookieValue(r *http.Request, name string) string {
	c, err := r.Cookie(name)
	if err != nil {
		return ""
	}
	return c.Value
}
