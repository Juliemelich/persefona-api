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

	session, err := h.service.Login(r.Context(), body.Email, body.Password, ClientIP(r))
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

	setSessionCookies(w, session)
	render.Status(r, http.StatusOK)
	render.JSON(w, r, &domain.Response[domain.Session]{Data: toDomainSession(session)})
}

// Refresh rotates the refresh-token cookie and issues a new access token.
func (h *Handlers) Refresh(w http.ResponseWriter, r *http.Request) {
	session, err := h.service.Refresh(r.Context(), cookieValue(r, RefreshTokenCookieName), ClientIP(r))
	if err != nil {
		clearSessionCookies(w)
		if errors.Is(err, ErrRefreshTokenNotFound) ||
			errors.Is(err, ErrRefreshTokenExpired) ||
			errors.Is(err, ErrRefreshTokenRevoked) ||
			errors.Is(err, ErrRefreshTokenReused) {
			render.Status(r, http.StatusUnauthorized)
			render.JSON(w, r, domain.ErrorResponse{Message: "Session is invalid or expired."})
			return
		}

		slog.With("service", "auth").With("error", err).Error("failed to refresh session")
		render.Status(r, http.StatusInternalServerError)
		render.JSON(w, r, domain.ErrorResponse{Message: "Internal server error."})
		return
	}

	setSessionCookies(w, session)
	render.Status(r, http.StatusOK)
	render.JSON(w, r, &domain.Response[domain.Session]{Data: toDomainSession(session)})
}

// Logout revokes the refresh-token family and clears the session cookies.
func (h *Handlers) Logout(w http.ResponseWriter, r *http.Request) {
	clearSessionCookies(w)

	if err := h.service.Logout(r.Context(), cookieValue(r, RefreshTokenCookieName)); err != nil {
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
