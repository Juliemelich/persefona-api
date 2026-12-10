package auth

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"

	"github.com/go-chi/render"

	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/staff"
)

type contextKey struct{}

var staffContextKey = contextKey{}

// StaffFromContext returns the staff member set by AuthMiddleware.Authenticate.
func StaffFromContext(ctx context.Context) (*staff.Staff, bool) {
	s, ok := ctx.Value(staffContextKey).(*staff.Staff)
	return s, ok
}

// ContextWithStaff returns a copy of ctx carrying the authenticated staff
// member, as AuthMiddleware.Authenticate does.
func ContextWithStaff(ctx context.Context, s *staff.Staff) context.Context {
	return context.WithValue(ctx, staffContextKey, s)
}

type AuthMiddleware struct {
	service *Service
}

func NewAuthMiddleware(service *Service) *AuthMiddleware {
	return &AuthMiddleware{
		service: service,
	}
}

// Authenticate authenticates staff using the access-token cookie. Bearer
// headers are intentionally not accepted.
func (m *AuthMiddleware) Authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s, err := m.service.AuthenticateAccessToken(r.Context(), cookiePolicyFor(m.service.config, r).accessToken(r))
		if err != nil {
			if errors.Is(err, ErrUnauthorized) {
				logUnauthorized(r, "request unauthorized", err)
				render.Status(r, http.StatusUnauthorized)
				render.JSON(w, r, domain.ErrorResponse{Message: "Unauthorized."})
				return
			}

			slog.With("service", "auth").With("error", err).Error("failed to authenticate access token")
			render.Status(r, http.StatusInternalServerError)
			render.JSON(w, r, domain.ErrorResponse{Message: "Internal server error."})
			return
		}

		next.ServeHTTP(w, r.WithContext(ContextWithStaff(r.Context(), s)))
	})
}

// RequireXRequestedWith rejects state-changing requests that lack the
// X-Requested-With header. Browsers cannot attach it cross-origin without a
// CORS preflight, which the origin allowlist then gates (CSRF protection).
func RequireXRequestedWith(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodTrace:
		default:
			if r.Header.Get("X-Requested-With") == "" {
				render.Status(r, http.StatusForbidden)
				render.JSON(w, r, domain.ErrorResponse{Message: "Missing X-Requested-With header."})
				return
			}
		}

		next.ServeHTTP(w, r)
	})
}

// NoStore marks responses as non-cacheable.
func NoStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// ClientIP returns the IP of the direct peer. Forwarding headers such as
// X-Forwarded-For are ignored because clients can forge them to evade the
// login throttle.
func ClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
