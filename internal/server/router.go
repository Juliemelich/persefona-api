package server

import (
	"log/slog"
	"net/http"

	"github.com/go-chi/chi"
	chiMiddleware "github.com/go-chi/chi/middleware"
	"github.com/go-chi/cors"

	"github.com/Juliemelich/persefona-api/internal/auth"
	"github.com/Juliemelich/persefona-api/internal/config"
)

// NewRouter wires middleware and routes. cfg.CorsAllowedOrigins must already
// be validated (see config.ParseAllowedOrigins); wildcards are never used.
func NewRouter(cfg *config.Config, authSvc *auth.Service) http.Handler {
	authMiddleware := auth.NewAuthMiddleware(authSvc)
	authHandlers := auth.NewHandlers(authSvc)

	r := chi.NewRouter()

	r.Use(chiMiddleware.RequestID)
	r.Use(chiMiddleware.Logger)
	r.Use(chiMiddleware.Recoverer)

	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   cfg.CorsAllowedOrigins,
		AllowedMethods:   []string{"GET", "POST", "PATCH", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Content-Type", "X-Requested-With"},
		AllowCredentials: true,
		MaxAge:           300,
	}))

	r.Use(auth.RequireXRequestedWith)

	r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		if _, err := w.Write([]byte("OK")); err != nil {
			slog.Error("Failed to write health response", slog.Any("error", err))
		}
	})

	r.Route("/v1", func(r chi.Router) {
		r.Route("/auth/staff", func(r chi.Router) {
			r.Use(auth.NoStore)

			r.Post("/login", authHandlers.Login)
			r.Post("/refresh", authHandlers.Refresh)
			r.Post("/logout", authHandlers.Logout)
			r.With(authMiddleware.Authenticate).Get("/userinfo", authHandlers.UserInfo)
		})
	})

	return r
}
