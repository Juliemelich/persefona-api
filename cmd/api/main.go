package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/Juliemelich/persefona-api/internal/aboutpage"
	"github.com/Juliemelich/persefona-api/internal/annualreports"
	"github.com/Juliemelich/persefona-api/internal/articles"
	"github.com/Juliemelich/persefona-api/internal/audit"
	"github.com/Juliemelich/persefona-api/internal/auth"
	"github.com/Juliemelich/persefona-api/internal/config"
	"github.com/Juliemelich/persefona-api/internal/contactspage"
	"github.com/Juliemelich/persefona-api/internal/coursefeedbacks"
	"github.com/Juliemelich/persefona-api/internal/courses"
	"github.com/Juliemelich/persefona-api/internal/database"
	"github.com/Juliemelich/persefona-api/internal/dbmigrate"
	"github.com/Juliemelich/persefona-api/internal/educationpage"
	"github.com/Juliemelich/persefona-api/internal/health"
	"github.com/Juliemelich/persefona-api/internal/images"
	"github.com/Juliemelich/persefona-api/internal/mediaitems"
	"github.com/Juliemelich/persefona-api/internal/pages"
	"github.com/Juliemelich/persefona-api/internal/server"
	"github.com/Juliemelich/persefona-api/internal/services"
	"github.com/Juliemelich/persefona-api/internal/staff"
	"github.com/Juliemelich/persefona-api/internal/storage"
	"github.com/Juliemelich/persefona-api/internal/support"
	"github.com/Juliemelich/persefona-api/internal/valkey"
)

//	@title			Persefona API
//	@version		1.0
//	@description	Persefona Go REST API documentation.

//	@servers.url	http://localhost:3001

// @securityDefinitions.apikey	CookieAuth
// @in							cookie
// @name						__Host-persefona_access
// @description				Staff session cookie set by POST /v1/auth/staff/login. Mutating requests must also send X-Requested-With.
func main() {
	if len(os.Args) > 1 && os.Args[1] == "migrate" {
		os.Exit(migrateCommand(os.Args[2:]))
	}
	if len(os.Args) > 1 && os.Args[1] == "bootstrap-admin" {
		os.Exit(bootstrapAdminCommand(os.Args[2:]))
	}
	startServer()
}

func migrateCommand(args []string) int {
	logger := slog.Default().With("command", "migrate")
	status := len(args) == 1 && args[0] == "status"
	if len(args) != 0 && !status {
		logger.Error("migrate takes no arguments except status")
		return 2
	}
	dsn := os.Getenv("DB_CONNECTION_STRING")
	if strings.TrimSpace(dsn) == "" {
		logger.Error("DB_CONNECTION_STRING is not set")
		return 1
	}
	if status {
		if err := dbmigrate.Status(dsn, os.Stdout, logger); err != nil {
			return 1
		}
		return 0
	}
	if err := dbmigrate.Run(dsn, logger); err != nil {
		return 1
	}
	return 0
}

func startServer() {
	cfg := config.LoadConfig()

	db := database.Connect(cfg.DbConnectionString)
	defer db.Close()

	valkeyClient := valkey.NewClient(cfg)
	defer valkeyClient.Close()

	// Services
	auditSvc := audit.NewService(db)
	staffSvc := staff.NewService(db).WithAudit(auditSvc)
	authSvc := auth.NewService(
		cfg,
		staffSvc,
		auth.NewValkeyRefreshTokenStore(valkeyClient),
		auth.NewValkeyLoginThrottle(valkeyClient),
	)
	articlesSvc := articles.NewService(db, auditSvc)
	coursesSvc := courses.NewService(db, auditSvc)
	aboutSvc := aboutpage.NewService(db, auditSvc)
	contactsSvc := contactspage.NewService(db, auditSvc)
	reportsSvc := annualreports.NewService(db, auditSvc)
	supportSvc := support.NewService(db, auditSvc)
	pagesSvc := pages.NewService(db, auditSvc)
	servicesSvc := services.NewService(db, auditSvc)
	educationSvc := educationpage.NewService(db, auditSvc)
	feedbacksSvc := coursefeedbacks.NewService(db, auditSvc)
	mediaSvc := mediaitems.NewService(db, auditSvc)

	// Object storage is optional: without any S3_* variable the API runs and
	// uploads, images and files answer 503. Partial configuration fails closed.
	// LoadConfig has already loaded .env into the environment.
	var imageStore images.ObjectReader
	var bucketProbe health.Probe
	coverStore, err := storage.NewFromEnv(os.Getenv)
	switch {
	case err != nil:
		slog.Error("invalid object storage configuration", slog.Any("error", err))
		os.Exit(1)
	case coverStore == nil:
		slog.Warn("S3 storage is not configured; uploads, images and files are unavailable")
	default:
		articlesSvc.WithCoverStore(coverStore)
		aboutSvc.WithPhotoStore(coverStore)
		reportsSvc.WithFileStore(coverStore)
		supportSvc.WithLogoStore(coverStore)
		pagesSvc.WithFileStore(coverStore)
		educationSvc.WithPhotoStore(coverStore)
		imageStore = coverStore
		bucketProbe = coverStore.CheckBucket
	}

	// Readiness probes the existing clients; startup is unchanged. Missing
	// storage is tolerated only for the exact ENV value "development" in the
	// environment, so an unset ENV fails closed (config's default is not used).
	readyChecks := []health.Check{
		{Name: "database", Probe: db.PingContext},
		{Name: "valkey", Probe: func(ctx context.Context) error { return valkey.Ping(ctx, valkeyClient) }},
	}
	if storageCheck, ok := health.StorageCheck(bucketProbe, os.Getenv("ENV")); ok {
		readyChecks = append(readyChecks, storageCheck)
	}
	readiness := health.NewReadiness(health.DefaultTimeout, readyChecks...)

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           server.NewRouter(cfg, authSvc, articlesSvc, coursesSvc, aboutSvc, contactsSvc, reportsSvc, supportSvc, pagesSvc, servicesSvc, educationSvc, feedbacksSvc, mediaSvc, imageStore, readiness),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		slog.Info("Starting server on port", slog.String("port", cfg.Port))
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("Failed to start server", slog.Any("error", err))
			os.Exit(1)
		}
	}()

	<-ctx.Done()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		slog.Error("Graceful shutdown failed", slog.Any("error", err))
	}
}
