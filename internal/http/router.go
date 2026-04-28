package http

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/hyunbridge/website/backend/internal/auth"
	"github.com/hyunbridge/website/backend/internal/config"
	"github.com/hyunbridge/website/backend/internal/http/handler"
	custommiddleware "github.com/hyunbridge/website/backend/internal/http/middleware"
	"github.com/hyunbridge/website/backend/internal/platform/objectstorage"
	"github.com/hyunbridge/website/backend/internal/publiccontent"
	"github.com/hyunbridge/website/backend/internal/store"
	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
	"golang.org/x/time/rate"
)

func NewRouter(cfg config.Config, logger *slog.Logger) (*echo.Echo, func() error, error) {
	e := echo.New()
	e.HideBanner = true
	e.HidePort = true
	e.Validator = &customValidator{validator: validator.New()}

	e.HTTPErrorHandler = func(err error, c echo.Context) {
		if c.Response().Committed {
			return
		}

		var httpErr *echo.HTTPError
		if errors.As(err, &httpErr) {
			status := httpErr.Code
			message := strings.TrimSpace(http.StatusText(status))
			if raw, ok := httpErr.Message.(string); ok && strings.TrimSpace(raw) != "" {
				message = strings.TrimSpace(raw)
			}
			logger.Warn("request failed", "error", err, "status", status, "path", c.Path(), "method", c.Request().Method)
			_ = c.JSON(status, map[string]string{"error": message})
			return
		}

		logger.Error("request failed", "error", err, "path", c.Path(), "method", c.Request().Method)
		_ = c.JSON(http.StatusInternalServerError, map[string]string{"error": "internal_server_error"})
	}

	e.Use(middleware.RequestID())
	e.Use(middleware.Recover())
	e.Use(middleware.BodyLimit("4M"))
	e.Use(middleware.SecureWithConfig(middleware.SecureConfig{
		XSSProtection:         "1; mode=block",
		ContentTypeNosniff:    "nosniff",
		XFrameOptions:         "DENY",
		ContentSecurityPolicy: "default-src 'none'; frame-ancestors 'none'; base-uri 'none'",
		ReferrerPolicy:        "no-referrer",
		HSTSMaxAge:            31536000,
	}))
	e.Use(middleware.Gzip())
	e.Use(middleware.CORSWithConfig(middleware.CORSConfig{
		AllowOrigins: cfg.CORSAllowedOrigins,
		AllowMethods: []string{http.MethodGet, http.MethodHead, http.MethodPut, http.MethodPatch, http.MethodPost, http.MethodDelete},
		AllowHeaders: []string{echo.HeaderOrigin, echo.HeaderContentType, echo.HeaderAccept, echo.HeaderAuthorization, "X-Admin-Bridge-Secret", "X-Admin-User-Id", "X-Admin-User-Email"},
	}))
	ipIdentifier := func(c echo.Context) (string, error) {
		ip := strings.TrimSpace(c.RealIP())
		if ip == "" {
			return "", errors.New("missing_real_ip")
		}
		return ip, nil
	}
	loginRateLimit := middleware.RateLimiterWithConfig(middleware.RateLimiterConfig{
		IdentifierExtractor: ipIdentifier,
		Store: middleware.NewRateLimiterMemoryStoreWithConfig(middleware.RateLimiterMemoryStoreConfig{
			Rate:      rate.Limit(0.5),
			Burst:     5,
			ExpiresIn: 5 * time.Minute,
		}),
		DenyHandler: func(c echo.Context, identifier string, err error) error {
			return c.JSON(http.StatusTooManyRequests, map[string]string{"error": "too_many_login_attempts"})
		},
	})
	publicChallengeRateLimit := middleware.RateLimiterWithConfig(middleware.RateLimiterConfig{
		IdentifierExtractor: ipIdentifier,
		Store: middleware.NewRateLimiterMemoryStoreWithConfig(middleware.RateLimiterMemoryStoreConfig{
			Rate:      rate.Limit(2),
			Burst:     10,
			ExpiresIn: 3 * time.Minute,
		}),
		DenyHandler: func(c echo.Context, identifier string, err error) error {
			return c.JSON(http.StatusTooManyRequests, map[string]string{"error": "too_many_requests"})
		},
	})

	postgresStore, err := store.NewPostgresStoreWithOptions(
		context.Background(),
		cfg.PostgresDSN,
		cfg.PostgresSchema,
		store.PostgresOptions{
			AutoMigrate:     cfg.PostgresAutoMigrate,
			MaxOpenConns:    cfg.PostgresMaxOpenConns,
			MaxIdleConns:    cfg.PostgresMaxIdleConns,
			ConnMaxLifetime: cfg.PostgresConnMaxLifetime,
		},
	)
	if err != nil {
		return nil, nil, err
	}
	healthHandler := handler.NewHealthHandler(cfg, postgresStore)

	var workspaceStore store.WorkspaceStore = postgresStore
	publicService := publiccontent.NewService(workspaceStore, nil, nil)

	contentHandler := handler.NewContentHandler(publicService)
	tokenService := auth.NewTokenService(cfg)
	authHandler := handler.NewAuthHandler(cfg, tokenService, workspaceStore)
	storageClient := objectstorage.New(cfg)
	adminContentHandler := handler.NewAdminContentHandler(workspaceStore)
	adminHomeHandler := handler.NewAdminHomeHandler(workspaceStore)
	publicHomeHandler := handler.NewPublicHomeHandler(publicService)
	publicSiteExportHandler := handler.NewPublicSiteExportHandler(publicService)
	var identityProfileStore store.IdentityProfileStore
	if typedStore, ok := workspaceStore.(store.IdentityProfileStore); ok {
		identityProfileStore = typedStore
	}
	var assetAdminStore store.AssetAdminStore
	if typedStore, ok := workspaceStore.(store.AssetAdminStore); ok {
		assetAdminStore = typedStore
	}
	adminProfileHandler := handler.NewAdminProfileHandler(workspaceStore, identityProfileStore)
	infrastructureHandler := handler.NewInfrastructureHandler(cfg, assetAdminStore)
	stopAssetDeleteGCWorker := startAssetDeleteGCWorker(cfg, logger, postgresStore, storageClient)
	adminJWT := custommiddleware.RequireAdminJWT(cfg)
	adminProfileAccess := custommiddleware.RequireAdminJWTOrBridge(cfg)
	optionalAdminAccess := custommiddleware.OptionalAdminJWTOrBridge(cfg)

	e.GET("/healthz", healthHandler.Readiness)
	e.GET("/api/v1/healthz", healthHandler.Readiness)

	api := e.Group("/api/v1")
	api.GET("/system/info", healthHandler.Info)
	api.GET("/site/export", publicSiteExportHandler.GetExport)
	// Snapshot query access is limited to admins so public routes cannot expose
	// unpublished drafts simply by guessing version parameters.
	api.GET("/site/home", publicHomeHandler.GetHome, optionalAdminAccess, custommiddleware.RequireAdminForSnapshotQuery("at"))
	api.GET("/posts", contentHandler.ListPosts, optionalAdminAccess, custommiddleware.RequireAdminForSnapshotQuery("at"))
	api.GET("/posts/:slug", contentHandler.GetPost, optionalAdminAccess, custommiddleware.RequireAdminForSnapshotQuery("at"))
	api.GET("/posts/versions/:versionId", contentHandler.GetPublishedPostVersion)
	api.GET("/tags", contentHandler.ListTags, optionalAdminAccess, custommiddleware.RequireAdminForSnapshotQuery("at"))
	api.GET("/projects", contentHandler.ListProjects, optionalAdminAccess, custommiddleware.RequireAdminForSnapshotQuery("at"))
	api.GET("/projects/:slug", contentHandler.GetProject, optionalAdminAccess, custommiddleware.RequireAdminForSnapshotQuery("at"))
	api.GET("/projects/versions/:versionId", contentHandler.GetPublishedProjectVersion)
	api.POST("/contact/verify-turnstile", infrastructureHandler.VerifyProtectedEmail, publicChallengeRateLimit)
	api.GET("/contact/email-status", infrastructureHandler.CheckProtectedEmail, publicChallengeRateLimit)
	api.GET("/cv/content", infrastructureHandler.GetCVContent)
	api.POST("/admin/login", authHandler.Login, loginRateLimit)
	api.GET("/admin/me", authHandler.Me, adminJWT)
	api.POST("/assets/presign", infrastructureHandler.CreatePresignedUpload, adminJWT)
	api.POST("/assets/complete", infrastructureHandler.CompleteAssetUpload, adminJWT)
	api.POST("/assets/delete", infrastructureHandler.DeleteObjects, adminJWT)
	api.GET("/admin/dashboard", adminContentHandler.GetCounts, adminJWT)
	api.GET("/admin/posts", adminContentHandler.ListPosts, adminJWT)
	api.GET("/admin/posts/:id", adminContentHandler.GetPostByID, adminJWT)
	api.POST("/admin/posts", adminContentHandler.CreatePost, adminJWT)
	api.PATCH("/admin/posts/:id", adminContentHandler.PatchPost, adminJWT)
	api.DELETE("/admin/posts/:id", adminContentHandler.DeletePost, adminJWT)
	api.GET("/admin/posts/:id/version-state", adminContentHandler.GetPostVersionState, adminJWT)
	api.POST("/admin/posts/versions", adminContentHandler.CreatePostVersion, adminJWT)
	api.GET("/admin/posts/versions/:versionId", adminContentHandler.GetPostVersion, adminJWT)
	api.PATCH("/admin/posts/versions/:versionId", adminContentHandler.UpdatePostVersion, adminJWT)
	api.POST("/admin/posts/:id/current-version", adminContentHandler.SetPostCurrentVersion, adminJWT)
	api.POST("/admin/posts/:id/publish", adminContentHandler.PublishPostCurrentVersion, adminJWT)
	api.POST("/admin/posts/:id/unpublish", adminContentHandler.UnpublishPost, adminJWT)
	api.GET("/admin/posts/:id/versions", adminContentHandler.ListPostVersions, adminJWT)
	api.POST("/admin/posts/:id/restore", adminContentHandler.RestorePostVersion, adminJWT)
	api.GET("/admin/projects", adminContentHandler.ListProjects, adminJWT)
	api.GET("/admin/projects/:id", adminContentHandler.GetProjectByID, adminJWT)
	api.POST("/admin/projects", adminContentHandler.CreateProject, adminJWT)
	api.PATCH("/admin/projects/:id", adminContentHandler.PatchProject, adminJWT)
	api.DELETE("/admin/projects/:id", adminContentHandler.DeleteProject, adminJWT)
	api.GET("/admin/projects/:id/version-state", adminContentHandler.GetProjectVersionState, adminJWT)
	api.POST("/admin/projects/versions", adminContentHandler.CreateProjectVersion, adminJWT)
	api.GET("/admin/projects/versions/:versionId", adminContentHandler.GetProjectVersion, adminJWT)
	api.PATCH("/admin/projects/versions/:versionId", adminContentHandler.UpdateProjectVersion, adminJWT)
	api.POST("/admin/projects/:id/current-version", adminContentHandler.SetProjectCurrentVersion, adminJWT)
	api.POST("/admin/projects/:id/publish", adminContentHandler.PublishProjectCurrentVersion, adminJWT)
	api.POST("/admin/projects/:id/unpublish", adminContentHandler.UnpublishProject, adminJWT)
	api.GET("/admin/projects/:id/versions", adminContentHandler.ListProjectVersions, adminJWT)
	api.POST("/admin/projects/:id/restore", adminContentHandler.RestoreProjectVersion, adminJWT)
	api.GET("/admin/tags", adminContentHandler.ListTags, adminJWT)
	api.POST("/admin/tags", adminContentHandler.CreateTag, adminJWT)
	api.PATCH("/admin/tags/:id", adminContentHandler.UpdateTag, adminJWT)
	api.DELETE("/admin/tags/:id", adminContentHandler.DeleteTag, adminJWT)
	api.GET("/admin/home", adminHomeHandler.GetHome, adminJWT)
	api.POST("/admin/home/save", adminHomeHandler.SaveHome, adminJWT)
	api.POST("/admin/home/current-version", adminHomeHandler.SaveHomeVersion, adminJWT)
	api.POST("/admin/home/publish", adminHomeHandler.PublishHomeVersion, adminJWT)
	api.GET("/admin/home/versions", adminHomeHandler.ListVersions, adminJWT)
	api.POST("/admin/home/restore", adminHomeHandler.RestoreVersion, adminJWT)
	api.GET("/admin/profile", adminProfileHandler.GetProfile, adminProfileAccess)
	api.PATCH("/admin/profile", adminProfileHandler.UpdateProfile, adminProfileAccess)
	api.POST("/admin/profile/password", adminProfileHandler.UpdatePassword, adminJWT)

	shutdown := func() error {
		stopAssetDeleteGCWorker()
		postgresStore.Close()
		return nil
	}

	return e, shutdown, nil
}

func startAssetDeleteGCWorker(cfg config.Config, logger *slog.Logger, postgresStore *store.PostgresStore, storage objectstorage.Client) func() {
	if postgresStore == nil {
		return func() {}
	}
	if !storage.IsConfigured() {
		logger.Info("asset gc worker disabled: object storage not configured")
		return func() {}
	}
	workerCtx, stop := context.WithCancel(context.Background())

	runCycle := func() {
		ctx, cancel := context.WithTimeout(workerCtx, 30*time.Second)
		defer cancel()

		result, err := postgresStore.ProcessAssetDeleteJobs(ctx, storage, cfg.AssetGCBatchSize, cfg.AssetGCMaxAttempts)
		if err != nil {
			logger.Warn("asset gc cycle failed", "error", err)
			return
		}
		if result.Attempted == 0 {
			return
		}
		logger.Info("asset gc cycle completed",
			"attempted", result.Attempted,
			"succeeded", result.Succeeded,
			"failed", result.Failed,
			"abandoned", result.Abandoned,
		)
	}

	go func() {
		runCycle()

		ticker := time.NewTicker(cfg.AssetGCInterval)
		defer ticker.Stop()
		for {
			select {
			case <-workerCtx.Done():
				return
			case <-ticker.C:
				// Deletions are retried out of band so request handlers can record intent
				// without blocking on object-storage availability.
				runCycle()
			}
		}
	}()

	return stop
}

type customValidator struct {
	validator *validator.Validate
}

func (cv *customValidator) Validate(i interface{}) error {
	return cv.validator.Struct(i)
}
