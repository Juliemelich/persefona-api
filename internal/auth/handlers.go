package auth

import (
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/render"

	"github.com/Juliemelich/persefona-api/internal/domain"
	"github.com/Juliemelich/persefona-api/internal/staff"
)

const maxRequestBodyBytes = 1 << 20

type Handlers struct {
	service *Service
}

func NewHandlers(service *Service) *Handlers {
	return &Handlers{service: service}
}

type LoginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// Login authenticates a staff member and sets the session cookies.
// Unknown accounts and wrong passwords get the same 401 response.
func (h *Handlers) Login(w http.ResponseWriter, r *http.Request) {
	body := &LoginRequest{}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)).Decode(body); err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, domain.ErrorResponse{Message: "Invalid request body."})
		return
	}

	validationErrors := []domain.ValidationError{}
	if strings.TrimSpace(body.Email) == "" {
		validationErrors = append(validationErrors, domain.ValidationError{Field: "email", Message: "Email is required."})
	}
	if body.Password == "" {
		validationErrors = append(validationErrors, domain.ValidationError{Field: "password", Message: "Password is required."})
	}
	if len(body.Password) > MaxPasswordBytes {
		validationErrors = append(validationErrors, domain.ValidationError{Field: "password", Message: "Password must not exceed 72 bytes."})
	}
	if len(validationErrors) > 0 {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, domain.ValidationErrorResponse{Message: "Invalid request body.", Errors: validationErrors})
		return
	}

	session, err := h.service.Login(r.Context(), body.Email, body.Password, ClientIP(r, h.service.config.TrustProxy))
	if err != nil {
		var tooMany *TooManyAttemptsError
		switch {
		case errors.Is(err, ErrInvalidCredentials):
			render.Status(r, http.StatusUnauthorized)
			render.JSON(w, r, domain.ErrorResponse{Message: "Invalid email or password."})
		case errors.As(err, &tooMany):
			w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(tooMany.RetryAfter.Seconds()))))
			render.Status(r, http.StatusTooManyRequests)
			render.JSON(w, r, domain.ErrorResponse{Message: "Too many login attempts. Try again later."})
		default:
			slog.With("service", "auth").With("error", err).Error("failed to login staff")
			render.Status(r, http.StatusInternalServerError)
			render.JSON(w, r, domain.ErrorResponse{Message: "Internal server error."})
		}
		return
	}

	cookiePolicyFor(h.service.config, r).setSession(w, session)
	render.Status(r, http.StatusOK)
	render.JSON(w, r, &domain.Response[domain.Session]{Data: toDomainSession(session)})
}

// Refresh rotates the refresh-token cookie and issues a new access token.
func (h *Handlers) Refresh(w http.ResponseWriter, r *http.Request) {
	cookies := cookiePolicyFor(h.service.config, r)
	session, err := h.service.Refresh(r.Context(), cookies.refreshToken(r), ClientIP(r, h.service.config.TrustProxy))
	if err != nil {
		cookies.clearSession(w)
		if errors.Is(err, ErrRefreshTokenNotFound) ||
			errors.Is(err, ErrRefreshTokenExpired) ||
			errors.Is(err, ErrRefreshTokenRevoked) ||
			errors.Is(err, ErrRefreshTokenReused) {
			// Reuse is already logged by the service when it revokes the family.
			if !errors.Is(err, ErrRefreshTokenReused) {
				logUnauthorized(r, "session refresh rejected", err)
			}
			render.Status(r, http.StatusUnauthorized)
			render.JSON(w, r, domain.ErrorResponse{Message: "Session is invalid or expired."})
			return
		}

		slog.With("service", "auth").With("error", err).Error("failed to refresh session")
		render.Status(r, http.StatusInternalServerError)
		render.JSON(w, r, domain.ErrorResponse{Message: "Internal server error."})
		return
	}

	cookies.setSession(w, session)
	render.Status(r, http.StatusOK)
	render.JSON(w, r, &domain.Response[domain.Session]{Data: toDomainSession(session)})
}

// Logout revokes the refresh-token family and clears the session cookies.
func (h *Handlers) Logout(w http.ResponseWriter, r *http.Request) {
	cookies := cookiePolicyFor(h.service.config, r)
	cookies.clearSession(w)

	if err := h.service.Logout(r.Context(), cookies.refreshToken(r)); err != nil {
		slog.With("service", "auth").With("error", err).Error("failed to revoke session")
		render.Status(r, http.StatusInternalServerError)
		render.JSON(w, r, domain.ErrorResponse{Message: "Internal server error."})
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// UserInfo returns the authenticated staff member.
func (h *Handlers) UserInfo(w http.ResponseWriter, r *http.Request) {
	s, ok := StaffFromContext(r.Context())
	if !ok {
		render.Status(r, http.StatusUnauthorized)
		render.JSON(w, r, domain.ErrorResponse{Message: "Unauthorized."})
		return
	}

	render.Status(r, http.StatusOK)
	render.JSON(w, r, &domain.Response[domain.StaffMember]{Data: toStaffMember(s)})
}

// ChangeEmailRequest changes the authenticated staff member's email.
type ChangeEmailRequest struct {
	Email           string `json:"email" example:"new.admin@example.com"`
	CurrentPassword string `json:"current_password"`
} // @name ChangeEmailRequest

// ChangePasswordRequest changes the authenticated staff member's password.
type ChangePasswordRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
} // @name ChangePasswordRequest

// ChangeEmail changes the email of the authenticated staff member.
//
//	@Summary		Change own email
//	@Description	Changes the email of the staff member identified by the session cookie; no account ID is accepted. The address is trimmed and lowercased. The current password is required, also when the address is unchanged (nothing is then written). Wrong current passwords answer 403 and count towards the login throttle of the account's current email and client IP (shared with login and the password change). No verification email is sent; existing sessions stay valid. The change and its staff_email_changed audit event are written in one transaction.
//	@Tags			auth
//	@Accept			json
//	@Produce		json
//	@Param			X-Requested-With	header		string									true	"Any non-empty value (CSRF protection)"
//	@Param			request				body		ChangeEmailRequest						true	"New email and current password"
//	@Success		200					{object}	domain.Response[domain.StaffMember]		"Email changed (userinfo-compatible body)"
//	@Failure		400					{object}	domain.ValidationErrorResponse			"Invalid request body"
//	@Failure		401					{object}	domain.ErrorResponse					"Missing or invalid session"
//	@Failure		403					{object}	domain.ErrorResponse					"Wrong current password or missing X-Requested-With"
//	@Failure		409					{object}	domain.ErrorResponse					"Email already in use, or the account changed concurrently"
//	@Failure		429					{object}	domain.ErrorResponse					"Too many failed attempts; see Retry-After"
//	@Header			429					{integer}	Retry-After								"Seconds until the block ends"
//	@Failure		500					{object}	domain.ErrorResponse					"Internal server error"
//	@Router			/v1/auth/staff/profile/email [patch]
//	@Security		CookieAuth
func (h *Handlers) ChangeEmail(w http.ResponseWriter, r *http.Request) {
	member, ok := StaffFromContext(r.Context())
	if !ok {
		render.Status(r, http.StatusUnauthorized)
		render.JSON(w, r, domain.ErrorResponse{Message: "Unauthorized."})
		return
	}

	body := &ChangeEmailRequest{}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)).Decode(body); err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, domain.ErrorResponse{Message: "Invalid request body."})
		return
	}

	validationErrors := []domain.ValidationError{}
	switch email := staff.NormalizeEmail(body.Email); {
	case email == "":
		validationErrors = append(validationErrors, domain.ValidationError{Field: "email", Message: "Email is required."})
	case !staff.IsValidEmail(email):
		validationErrors = append(validationErrors, domain.ValidationError{Field: "email", Message: "Email is invalid."})
	}
	validationErrors = append(validationErrors, validateCurrentPassword(body.CurrentPassword)...)
	if len(validationErrors) > 0 {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, domain.ValidationErrorResponse{Message: "Invalid request body.", Errors: validationErrors})
		return
	}

	updated, err := h.service.ChangeEmail(r.Context(), member, body.Email, body.CurrentPassword, ClientIP(r, h.service.config.TrustProxy))
	if err != nil {
		if errors.Is(err, staff.ErrEmailTaken) {
			render.Status(r, http.StatusConflict)
			render.JSON(w, r, domain.ErrorResponse{Message: "Email is already in use."})
			return
		}
		renderProfileError(w, r, err, "failed to change staff email")
		return
	}

	render.Status(r, http.StatusOK)
	render.JSON(w, r, &domain.Response[domain.StaffMember]{Data: toStaffMember(updated)})
}

// ChangePassword changes the password of the authenticated staff member.
//
//	@Summary		Change own password
//	@Description	Changes the password of the staff member identified by the session cookie; no account ID is accepted. The new password needs at least 12 Unicode code points and at most 72 bytes and is not trimmed. Wrong current passwords answer 403 and count towards the login throttle of the account's current email and client IP (shared with login and the email change). Every other session (access and refresh tokens) is rejected immediately afterwards; the caller receives new access and refresh cookies from a fresh refresh-token family. The change and its staff_password_changed audit event are written in one transaction.
//	@Tags			auth
//	@Accept			json
//	@Produce		json
//	@Param			X-Requested-With	header		string							true	"Any non-empty value (CSRF protection)"
//	@Param			request				body		ChangePasswordRequest			true	"Current and new password"
//	@Success		200					{object}	domain.Response[domain.Session]	"Password changed; session cookies rotated"
//	@Header			200					{string}	Set-Cookie						"New __Host-persefona_access and __Secure-persefona_refresh cookies"
//	@Failure		400					{object}	domain.ValidationErrorResponse	"Invalid request body"
//	@Failure		401					{object}	domain.ErrorResponse			"Missing or invalid session"
//	@Failure		403					{object}	domain.ErrorResponse			"Wrong current password or missing X-Requested-With"
//	@Failure		409					{object}	domain.ErrorResponse			"The account changed concurrently"
//	@Failure		429					{object}	domain.ErrorResponse			"Too many failed attempts; see Retry-After"
//	@Header			429					{integer}	Retry-After						"Seconds until the block ends"
//	@Failure		500					{object}	domain.ErrorResponse			"Internal server error"
//	@Router			/v1/auth/staff/profile/password [patch]
//	@Security		CookieAuth
func (h *Handlers) ChangePassword(w http.ResponseWriter, r *http.Request) {
	member, ok := StaffFromContext(r.Context())
	if !ok {
		render.Status(r, http.StatusUnauthorized)
		render.JSON(w, r, domain.ErrorResponse{Message: "Unauthorized."})
		return
	}

	body := &ChangePasswordRequest{}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)).Decode(body); err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, domain.ErrorResponse{Message: "Invalid request body."})
		return
	}

	validationErrors := validateCurrentPassword(body.CurrentPassword)
	switch err := ValidateNewPassword(body.NewPassword); {
	case body.NewPassword == "":
		validationErrors = append(validationErrors, domain.ValidationError{Field: "new_password", Message: "New password is required."})
	case errors.Is(err, ErrPasswordTooShort):
		validationErrors = append(validationErrors, domain.ValidationError{Field: "new_password", Message: "New password must have at least 12 characters."})
	case errors.Is(err, ErrPasswordTooLong):
		validationErrors = append(validationErrors, domain.ValidationError{Field: "new_password", Message: "New password must not exceed 72 bytes."})
	case body.NewPassword == body.CurrentPassword:
		validationErrors = append(validationErrors, domain.ValidationError{Field: "new_password", Message: "New password must differ from the current password."})
	}
	if len(validationErrors) > 0 {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, domain.ValidationErrorResponse{Message: "Invalid request body.", Errors: validationErrors})
		return
	}

	session, err := h.service.ChangePassword(r.Context(), member, body.CurrentPassword, body.NewPassword, ClientIP(r, h.service.config.TrustProxy))
	if err != nil {
		renderProfileError(w, r, err, "failed to change staff password")
		return
	}

	cookiePolicyFor(h.service.config, r).setSession(w, session)
	render.Status(r, http.StatusOK)
	render.JSON(w, r, &domain.Response[domain.Session]{Data: toDomainSession(session)})
}

func validateCurrentPassword(password string) []domain.ValidationError {
	switch {
	case password == "":
		return []domain.ValidationError{{Field: "current_password", Message: "Current password is required."}}
	case len(password) > MaxPasswordBytes:
		return []domain.ValidationError{{Field: "current_password", Message: "Current password must not exceed 72 bytes."}}
	}
	return []domain.ValidationError{}
}

// renderProfileError maps the shared profile-change failures. A wrong current
// password is 403, not 401, so clients do not treat it as an expired session.
// Only the error (never the request body) is logged; storage layers reduce
// database errors to their SQLSTATE.
func renderProfileError(w http.ResponseWriter, r *http.Request, err error, logMessage string) {
	var tooMany *TooManyAttemptsError
	switch {
	case errors.Is(err, ErrCurrentPasswordInvalid):
		render.Status(r, http.StatusForbidden)
		render.JSON(w, r, domain.ErrorResponse{Message: "Current password is incorrect."})
	case errors.As(err, &tooMany):
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(tooMany.RetryAfter.Seconds()))))
		render.Status(r, http.StatusTooManyRequests)
		render.JSON(w, r, domain.ErrorResponse{Message: "Too many failed attempts. Try again later."})
	case errors.Is(err, staff.ErrCredentialsChanged):
		render.Status(r, http.StatusConflict)
		render.JSON(w, r, domain.ErrorResponse{Message: "Your account was changed by another request. Reload and try again."})
	default:
		slog.With("service", "auth").With("error", err).Error(logMessage)
		render.Status(r, http.StatusInternalServerError)
		render.JSON(w, r, domain.ErrorResponse{Message: "Internal server error."})
	}
}

func toStaffMember(s *staff.Staff) domain.StaffMember {
	return domain.StaffMember{ID: s.ID, FullName: s.FullName, Email: s.Email}
}

func toDomainSession(session *Session) domain.Session {
	return domain.Session{
		Staff:            toStaffMember(session.Staff),
		AccessExpiresIn:  session.AccessExpiresAt.Sub(session.IssuedAt).Seconds(),
		RefreshExpiresIn: session.RefreshExpiresAt.Sub(session.IssuedAt).Seconds(),
	}
}
