package server

import (
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/go-chi/chi/v5"
	chiMiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"

	"github.com/Juliemelich/persefona-api/internal/aboutpage"
	"github.com/Juliemelich/persefona-api/internal/annualreports"
	"github.com/Juliemelich/persefona-api/internal/articles"
	"github.com/Juliemelich/persefona-api/internal/auth"
	"github.com/Juliemelich/persefona-api/internal/config"
	"github.com/Juliemelich/persefona-api/internal/contactspage"
	"github.com/Juliemelich/persefona-api/internal/coursefeedbacks"
	"github.com/Juliemelich/persefona-api/internal/courses"
	"github.com/Juliemelich/persefona-api/internal/educationpage"
	"github.com/Juliemelich/persefona-api/internal/files"
	"github.com/Juliemelich/persefona-api/internal/health"
	"github.com/Juliemelich/persefona-api/internal/images"
	"github.com/Juliemelich/persefona-api/internal/mediaitems"
	"github.com/Juliemelich/persefona-api/internal/pages"
	"github.com/Juliemelich/persefona-api/internal/services"
	"github.com/Juliemelich/persefona-api/internal/support"
)

// Upload route timeouts: images are at most 10 MiB, PDFs at most 30 MiB and
// may come over a slow connection.
const (
	imageUploadTimeout = 120 * time.Second
	pdfUploadTimeout   = 300 * time.Second
)

// uploadTimeout extends deadlines only for upload requests. The
// server-wide read/write deadlines remain short for every other route.
func uploadTimeout(timeout time.Duration) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			deadline := time.Now().Add(timeout)
			controller := http.NewResponseController(w)
			_ = controller.SetReadDeadline(deadline)
			_ = controller.SetWriteDeadline(deadline)
			http.TimeoutHandler(next, timeout, "request timed out").ServeHTTP(w, r)
		})
	}
}

// NewRouter wires middleware and routes. cfg.CorsAllowedOrigins must already
// be validated (see config.ParseAllowedOrigins); wildcards are never used.
// objectStore is nil when object storage is not configured. readiness serves
// GET /ready; GET /health is liveness only and checks no dependency.
func NewRouter(cfg *config.Config, authSvc *auth.Service, articlesSvc *articles.Service, coursesSvc *courses.Service, aboutSvc *aboutpage.Service, contactsSvc *contactspage.Service, reportsSvc *annualreports.Service, supportSvc *support.Service, pagesSvc *pages.Service, servicesSvc *services.Service, educationSvc *educationpage.Service, feedbacksSvc *coursefeedbacks.Service, mediaSvc *mediaitems.Service, objectStore images.ObjectReader, readiness *health.Readiness) http.Handler {
	authMiddleware := auth.NewAuthMiddleware(authSvc)
	authHandlers := auth.NewHandlers(authSvc)
	articlesHandlers := articles.NewHandlers(articlesSvc, images.NewURLBuilder(cfg.PublicImagesBaseURL))
	coursesHandlers := courses.NewHandlers(coursesSvc)
	aboutHandlers := aboutpage.NewHandlers(aboutSvc, images.NewURLBuilder(cfg.PublicImagesBaseURL))
	contactsHandlers := contactspage.NewHandlers(contactsSvc)
	reportsHandlers := annualreports.NewHandlers(reportsSvc, files.NewURLBuilder(cfg.PublicFilesBaseURL), cfg.UploadTempDir, objectStore)
	supportHandlers := support.NewHandlers(supportSvc, images.NewURLBuilder(cfg.PublicImagesBaseURL))
	pagesHandlers := pages.NewHandlers(pagesSvc, files.NewURLBuilder(cfg.PublicFilesBaseURL), cfg.UploadTempDir, objectStore)
	servicesHandlers := services.NewHandlers(servicesSvc)
	educationHandlers := educationpage.NewHandlers(educationSvc, images.NewURLBuilder(cfg.PublicImagesBaseURL))
	feedbacksHandlers := coursefeedbacks.NewHandlers(feedbacksSvc)
	mediaHandlers := mediaitems.NewHandlers(mediaSvc)
	imagesHandlers := images.NewHandlers(objectStore)
	filesHandlers := files.NewHandlers(objectStore, files.LookupByPrefix{"annual-reports": reportsSvc, "documents": pagesSvc})

	r := chi.NewRouter()

	r.Use(chiMiddleware.RequestID)
	r.Use(requestLogger(slog.New(slog.NewTextHandler(os.Stdout, nil))))
	r.Use(chiMiddleware.Recoverer)
	if cfg.Staging {
		r.Use(noIndex)
	}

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

	// Readiness for the deployment platform (Railway): unauthenticated, 200
	// only when the required dependencies answer.
	r.Method(http.MethodGet, "/ready", readiness)

	// Public cover images. PUBLIC_IMAGES_BASE_URL must point at this route
	// (e.g. https://api.persefona.cz/images) so built cover URLs resolve here.
	r.Get("/images/*", imagesHandlers.Get)

	// Public PDFs (annual reports and the document library). PUBLIC_FILES_BASE_URL must
	// point at this route (e.g. https://api.persefona.cz/files).
	r.Get("/files/*", filesHandlers.Get)

	r.Route("/v1", func(r chi.Router) {
		r.Route("/auth/staff", func(r chi.Router) {
			r.Use(auth.NoStore)

			r.Post("/login", authHandlers.Login)
			r.Post("/refresh", authHandlers.Refresh)
			r.Post("/logout", authHandlers.Logout)
			r.With(authMiddleware.Authenticate).Get("/userinfo", authHandlers.UserInfo)

			// Own profile: the account comes only from the session cookie.
			r.With(authMiddleware.Authenticate).Patch("/profile/email", authHandlers.ChangeEmail)
			r.With(authMiddleware.Authenticate).Patch("/profile/password", authHandlers.ChangePassword)
		})

		r.Route("/articles", func(r chi.Router) {
			r.Get("/", articlesHandlers.ListPublished)
			r.Get("/{slug}", articlesHandlers.GetPublished)
		})

		r.Route("/courses", func(r chi.Router) {
			r.Get("/", coursesHandlers.ListPublished)
			r.Get("/{slug}", coursesHandlers.GetPublished)
		})

		r.Get("/about-page", aboutHandlers.GetPublic)

		r.Get("/contacts-page", contactsHandlers.GetPublic)

		r.Get("/annual-reports", reportsHandlers.ListPublished)

		r.Get("/support-years", supportHandlers.ListPublishedYears)

		r.Get("/pages", pagesHandlers.ListPublishedPages)
		r.Get("/pages/{slug}", pagesHandlers.GetPublishedPage)
		r.Get("/placements/{placement}", pagesHandlers.GetPublishedPlacement)

		r.Get("/services", servicesHandlers.ListPublic)

		r.Get("/education-page", educationHandlers.GetPublic)

		// Never cached, so a quote is gone once its consent is withdrawn.
		r.With(auth.NoStore).Get("/course-feedbacks", feedbacksHandlers.ListPublic)

		r.Get("/media", mediaHandlers.ListPublished)

		r.Route("/admin", func(r chi.Router) {
			r.Use(auth.NoStore)
			r.Use(authMiddleware.Authenticate)

			r.Route("/articles", func(r chi.Router) {
				r.Get("/", articlesHandlers.List)
				r.Post("/", articlesHandlers.Create)
				r.Get("/{id}", articlesHandlers.Get)
				r.Put("/{id}", articlesHandlers.Update)
				r.Delete("/{id}", articlesHandlers.Delete)
				r.Post("/{id}/publish", articlesHandlers.Publish)
				r.Post("/{id}/unpublish", articlesHandlers.Unpublish)
				r.With(uploadTimeout(imageUploadTimeout)).Put("/{id}/cover", articlesHandlers.UploadCover)
				r.Delete("/{id}/cover", articlesHandlers.RemoveCover)
			})

			r.Route("/courses", func(r chi.Router) {
				r.Get("/", coursesHandlers.List)
				r.Post("/", coursesHandlers.Create)
				r.Put("/order", coursesHandlers.Reorder)
				r.Get("/{id}", coursesHandlers.Get)
				r.Put("/{id}", coursesHandlers.Update)
				r.Delete("/{id}", coursesHandlers.Delete)
				r.Post("/{id}/publish", coursesHandlers.Publish)
				r.Post("/{id}/unpublish", coursesHandlers.Unpublish)
			})

			r.Route("/about-page", func(r chi.Router) {
				r.Get("/", aboutHandlers.GetAdmin)
				r.Patch("/", aboutHandlers.Update)
				r.With(uploadTimeout(imageUploadTimeout)).Put("/image", aboutHandlers.UploadPhoto)
				r.Delete("/image", aboutHandlers.RemovePhoto)
				r.Put("/translations/{lang}", aboutHandlers.UpdateTranslation)
				r.Delete("/translations/{lang}", aboutHandlers.DeleteTranslation)
				r.Post("/translations/{lang}/publish", aboutHandlers.PublishTranslation)
				r.Post("/translations/{lang}/unpublish", aboutHandlers.UnpublishTranslation)
			})

			r.Route("/contacts-page", func(r chi.Router) {
				r.Get("/", contactsHandlers.GetAdmin)
				r.Patch("/", contactsHandlers.Update)
				r.Put("/translations/{lang}", contactsHandlers.UpdateTranslation)
				r.Delete("/translations/{lang}", contactsHandlers.DeleteTranslation)
				r.Post("/translations/{lang}/publish", contactsHandlers.PublishTranslation)
				r.Post("/translations/{lang}/unpublish", contactsHandlers.UnpublishTranslation)
			})

			r.Route("/annual-reports", func(r chi.Router) {
				r.Get("/", reportsHandlers.List)
				r.Post("/", reportsHandlers.Create)
				r.Get("/{id}", reportsHandlers.Get)
				r.Get("/{id}/file", reportsHandlers.GetFile)
				r.Patch("/{id}", reportsHandlers.Update)
				r.Delete("/{id}", reportsHandlers.Delete)
				r.Post("/{id}/publish", reportsHandlers.Publish)
				r.Post("/{id}/unpublish", reportsHandlers.Unpublish)
				r.With(uploadTimeout(pdfUploadTimeout)).Put("/{id}/file", reportsHandlers.UploadFile)
			})

			r.Route("/funders", func(r chi.Router) {
				r.Get("/", supportHandlers.ListFunders)
				r.Post("/", supportHandlers.CreateFunder)
				r.Get("/{id}", supportHandlers.GetFunder)
				r.Patch("/{id}", supportHandlers.UpdateFunder)
				r.Delete("/{id}", supportHandlers.DeleteFunder)
				r.With(uploadTimeout(imageUploadTimeout)).Put("/{id}/logo", supportHandlers.UploadLogo)
				r.Delete("/{id}/logo", supportHandlers.RemoveLogo)
			})

			r.Route("/projects", func(r chi.Router) {
				r.Get("/", supportHandlers.ListProjects)
				r.Post("/", supportHandlers.CreateProject)
				r.Get("/{id}", supportHandlers.GetProject)
				r.Patch("/{id}", supportHandlers.UpdateProject)
				r.Delete("/{id}", supportHandlers.DeleteProject)
			})

			r.Route("/support-years", func(r chi.Router) {
				r.Get("/", supportHandlers.ListYears)
				r.Post("/", supportHandlers.CreateYear)
				r.Get("/{id}", supportHandlers.GetYear)
				r.Patch("/{id}", supportHandlers.UpdateYear)
				r.Delete("/{id}", supportHandlers.DeleteYear)
				r.Put("/{id}/projects", supportHandlers.SetYearProjects)
				r.Post("/{id}/publish", supportHandlers.PublishYear)
				r.Post("/{id}/unpublish", supportHandlers.UnpublishYear)
			})

			r.Route("/pages", func(r chi.Router) {
				r.Get("/", pagesHandlers.ListPages)
				r.Post("/", pagesHandlers.CreatePage)
				r.Get("/{id}", pagesHandlers.GetPage)
				r.Put("/{id}", pagesHandlers.UpdatePage)
				r.Delete("/{id}", pagesHandlers.DeletePage)
				r.Put("/{id}/documents", pagesHandlers.SetPageDocuments)
				r.Put("/{id}/placements", pagesHandlers.SetPagePlacements)
				r.Post("/{id}/publish", pagesHandlers.PublishPage)
				r.Post("/{id}/unpublish", pagesHandlers.UnpublishPage)
			})

			r.Route("/services", func(r chi.Router) {
				r.Get("/", servicesHandlers.List)
				r.Post("/", servicesHandlers.Create)
				r.Put("/order", servicesHandlers.Reorder)
				r.Get("/{id}", servicesHandlers.Get)
				r.Put("/{id}", servicesHandlers.Update)
				r.Delete("/{id}", servicesHandlers.Delete)
				r.Post("/{id}/publish", servicesHandlers.Publish)
				r.Post("/{id}/unpublish", servicesHandlers.Unpublish)
				r.Put("/{id}/translations/{lang}", servicesHandlers.UpdateTranslation)
				r.Delete("/{id}/translations/{lang}", servicesHandlers.DeleteTranslation)
				r.Post("/{id}/translations/{lang}/publish", servicesHandlers.PublishTranslation)
				r.Post("/{id}/translations/{lang}/unpublish", servicesHandlers.UnpublishTranslation)
			})

			r.Route("/education-page", func(r chi.Router) {
				r.Get("/", educationHandlers.GetAdmin)
				r.Patch("/", educationHandlers.Update)
				r.Post("/publish", educationHandlers.Publish)
				r.Post("/unpublish", educationHandlers.Unpublish)
				r.With(uploadTimeout(imageUploadTimeout)).Put("/image", educationHandlers.UploadPhoto)
				r.Delete("/image", educationHandlers.RemovePhoto)
			})

			r.Route("/course-feedbacks", func(r chi.Router) {
				r.Get("/", feedbacksHandlers.List)
				r.Post("/", feedbacksHandlers.Create)
				r.Put("/order", feedbacksHandlers.Reorder)
				r.Get("/{id}", feedbacksHandlers.Get)
				r.Put("/{id}", feedbacksHandlers.Update)
				r.Delete("/{id}", feedbacksHandlers.Delete)
				r.Post("/{id}/publish", feedbacksHandlers.Publish)
				r.Post("/{id}/unpublish", feedbacksHandlers.Unpublish)
			})

			r.Route("/media", func(r chi.Router) {
				r.Get("/", mediaHandlers.List)
				r.Post("/", mediaHandlers.Create)
				r.Get("/{id}", mediaHandlers.Get)
				r.Put("/{id}", mediaHandlers.Update)
				r.Delete("/{id}", mediaHandlers.Delete)
				r.Post("/{id}/publish", mediaHandlers.Publish)
				r.Post("/{id}/unpublish", mediaHandlers.Unpublish)
			})

			r.Route("/documents", func(r chi.Router) {
				r.Get("/", pagesHandlers.ListDocuments)
				r.Post("/", pagesHandlers.CreateDocument)
				r.Get("/{id}", pagesHandlers.GetDocument)
				r.Get("/{id}/file", pagesHandlers.GetDocumentFile)
				r.Put("/{id}", pagesHandlers.UpdateDocument)
				r.Delete("/{id}", pagesHandlers.DeleteDocument)
				r.Put("/{id}/placements", pagesHandlers.SetDocumentPlacements)
				r.Post("/{id}/publish", pagesHandlers.PublishDocument)
				r.Post("/{id}/unpublish", pagesHandlers.UnpublishDocument)
				r.With(uploadTimeout(pdfUploadTimeout)).Put("/{id}/file", pagesHandlers.UploadDocumentFile)
			})

			r.Get("/placements/{placement}", pagesHandlers.GetPlacement)
			r.Put("/placements/{placement}", pagesHandlers.SetPlacement)
		})
	})

	return r
}
