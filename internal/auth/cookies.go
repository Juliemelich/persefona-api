package auth

import (
	"net/http"
)

const (
	// AccessTokenCookieName uses the __Host- prefix: Secure, Path=/ and no
	// Domain are enforced by the browser.
	AccessTokenCookieName = "__Host-persefona_access"
	// RefreshTokenCookieName is scoped to the auth routes so it is only sent
	// to refresh and logout.
	RefreshTokenCookieName = "__Secure-persefona_refresh"

	accessTokenCookiePath  = "/"
	refreshTokenCookiePath = "/v1/auth"
)

func newAuthCookie(name, value, path string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     path,
		MaxAge:   maxAge,
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	}
}

func setSessionCookies(w http.ResponseWriter, session *Session) {
	http.SetCookie(w, newAuthCookie(
		AccessTokenCookieName,
		session.AccessToken,
		accessTokenCookiePath,
		int(session.AccessExpiresAt.Sub(session.IssuedAt).Seconds()),
	))
	http.SetCookie(w, newAuthCookie(
		RefreshTokenCookieName,
		session.RefreshToken,
		refreshTokenCookiePath,
		int(session.RefreshExpiresAt.Sub(session.IssuedAt).Seconds()),
	))
}

func clearSessionCookies(w http.ResponseWriter) {
	http.SetCookie(w, newAuthCookie(AccessTokenCookieName, "", accessTokenCookiePath, -1))
	http.SetCookie(w, newAuthCookie(RefreshTokenCookieName, "", refreshTokenCookiePath, -1))
}

func cookieValue(r *http.Request, name string) string {
	c, err := r.Cookie(name)
	if err != nil {
		return ""
	}
	return c.Value
}
