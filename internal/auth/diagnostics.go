package auth

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	chiMiddleware "github.com/go-chi/chi/v5/middleware"
)

// unauthorized wraps a typed cause in ErrUnauthorized.
func unauthorized(cause error) error {
	return fmt.Errorf("%w: %w", ErrUnauthorized, cause)
}

// unauthorizedReason maps an authentication failure to a fixed, allowlisted
// label. Only the label is logged, never the error text, a token, cookie,
// token hash or account data. Wrapped causes are checked before the refresh
// errors that carry them.
func unauthorizedReason(err error) string {
	switch {
	case errors.Is(err, ErrAccessTokenMissing):
		return "access_cookie_missing"
	case errors.Is(err, ErrRefreshTokenMissing):
		return "refresh_cookie_missing"
	case errors.Is(err, ErrAccessTokenSignature):
		return "access_token_bad_signature"
	case errors.Is(err, ErrAccessTokenExpired):
		return "access_token_expired"
	case errors.Is(err, ErrAccessTokenMalformed):
		return "access_token_malformed"
	case errors.Is(err, ErrAccessTokenInvalid):
		return "access_token_invalid"
	case errors.Is(err, ErrSessionVersionMismatch):
		return "session_version_mismatch"
	case errors.Is(err, ErrSubjectNotFound):
		return "subject_not_found"
	case errors.Is(err, ErrRefreshTokenReused):
		return "refresh_token_reused"
	case errors.Is(err, ErrRefreshTokenExpired):
		return "refresh_token_expired"
	case errors.Is(err, ErrRefreshTokenRevoked):
		return "refresh_token_revoked"
	case errors.Is(err, ErrRefreshTokenNotFound):
		return "refresh_token_not_found"
	default:
		return "unknown"
	}
}

// logUnauthorized records why a request was answered 401, with the request
// ID set by the chi RequestID middleware when present.
func logUnauthorized(r *http.Request, msg string, err error) {
	logger := slog.With("service", "auth").With("reason", unauthorizedReason(err))
	if id := chiMiddleware.GetReqID(r.Context()); id != "" {
		logger = logger.With("request_id", id)
	}
	logger.Info(msg)
}
