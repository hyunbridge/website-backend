// Package http provides the Echo router, middleware configuration, and HTTP
// request handlers for the website backend API.
package http

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/hyunbridge/website/backend/internal/config"
	"github.com/hyunbridge/website/backend/internal/http/handler"
	custommiddleware "github.com/hyunbridge/website/backend/internal/http/middleware"
	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
	"golang.org/x/time/rate"
)

type RouterDependencies struct {
	HealthHandler           handler.HealthHandler
	ContentHandler          handler.ContentHandler
	AuthHandler             handler.AuthHandler
	AdminContentHandler     handler.AdminContentHandler
	AdminHomeHandler        handler.AdminHomeHandler
	PublicHomeHandler       handler.PublicHomeHandler
	PublicSiteExportHandler handler.PublicSiteExportHandler
	AdminProfileHandler     handler.AdminProfileHandler
	InfrastructureHandler   handler.InfrastructureHandler
}

func NewRouter(cfg config.Config, logger *slog.Logger, deps RouterDependencies) *echo.Echo {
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
	e.Use(middleware.BodyLimit(cfg.HTTPBodyLimit))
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

	adminJWT := custommiddleware.RequireAdminJWT(cfg)
	adminProfileAccess := custommiddleware.RequireAdminJWTOrBridge(cfg)
	optionalAdminAccess := custommiddleware.OptionalAdminJWTOrBridge(cfg)

	e.GET("/healthz", deps.HealthHandler.Readiness)
	e.GET("/api/v1/healthz", deps.HealthHandler.Readiness)

	api := e.Group("/api/v1")
	api.GET("/system/info", deps.HealthHandler.Info)
	api.GET("/site/export", deps.PublicSiteExportHandler.GetExport)
	// Snapshot query access is limited to admins so public routes cannot expose
	// unpublished drafts simply by guessing version parameters.
	api.GET("/site/home", deps.PublicHomeHandler.GetHome, optionalAdminAccess, custommiddleware.RequireAdminForSnapshotQuery("at"))
	api.GET("/posts", deps.ContentHandler.ListPosts, optionalAdminAccess, custommiddleware.RequireAdminForSnapshotQuery("at"))
	api.GET("/posts/:slug", deps.ContentHandler.GetPost, optionalAdminAccess, custommiddleware.RequireAdminForSnapshotQuery("at"))
	api.GET("/posts/versions/:versionId", deps.ContentHandler.GetPublishedPostVersion)
	api.GET("/tags", deps.ContentHandler.ListTags, optionalAdminAccess, custommiddleware.RequireAdminForSnapshotQuery("at"))
	api.GET("/projects", deps.ContentHandler.ListProjects, optionalAdminAccess, custommiddleware.RequireAdminForSnapshotQuery("at"))
	api.GET("/projects/:slug", deps.ContentHandler.GetProject, optionalAdminAccess, custommiddleware.RequireAdminForSnapshotQuery("at"))
	api.GET("/projects/versions/:versionId", deps.ContentHandler.GetPublishedProjectVersion)
	api.POST("/contact/verify-turnstile", deps.InfrastructureHandler.VerifyProtectedEmail, publicChallengeRateLimit)
	api.GET("/contact/email-status", deps.InfrastructureHandler.CheckProtectedEmail, publicChallengeRateLimit)
	api.GET("/cv/content", deps.InfrastructureHandler.GetCVContent)
	api.POST("/admin/login", deps.AuthHandler.Login, loginRateLimit)
	api.POST("/admin/token/refresh", deps.AuthHandler.Refresh)
	api.POST("/admin/logout", deps.AuthHandler.Logout, adminJWT)
	api.GET("/admin/me", deps.AuthHandler.Me, adminJWT)
	api.POST("/assets/presign", deps.InfrastructureHandler.CreatePresignedUpload, adminJWT)
	api.POST("/assets/complete", deps.InfrastructureHandler.CompleteAssetUpload, adminJWT)
	api.POST("/assets/delete", deps.InfrastructureHandler.DeleteObjects, adminJWT)
	api.GET("/admin/dashboard", deps.AdminContentHandler.GetCounts, adminJWT)
	api.GET("/admin/posts", deps.AdminContentHandler.ListPosts, adminJWT)
	api.GET("/admin/posts/:id", deps.AdminContentHandler.GetPostByID, adminJWT)
	api.POST("/admin/posts", deps.AdminContentHandler.CreatePost, adminJWT)
	api.PATCH("/admin/posts/:id", deps.AdminContentHandler.PatchPost, adminJWT)
	api.DELETE("/admin/posts/:id", deps.AdminContentHandler.DeletePost, adminJWT)
	api.GET("/admin/posts/:id/version-state", deps.AdminContentHandler.GetPostVersionState, adminJWT)
	api.POST("/admin/posts/versions", deps.AdminContentHandler.CreatePostVersion, adminJWT)
	api.GET("/admin/posts/versions/:versionId", deps.AdminContentHandler.GetPostVersion, adminJWT)
	api.PATCH("/admin/posts/versions/:versionId", deps.AdminContentHandler.UpdatePostVersion, adminJWT)
	api.POST("/admin/posts/:id/current-version", deps.AdminContentHandler.SetPostCurrentVersion, adminJWT)
	api.POST("/admin/posts/:id/publish", deps.AdminContentHandler.PublishPostCurrentVersion, adminJWT)
	api.POST("/admin/posts/:id/unpublish", deps.AdminContentHandler.UnpublishPost, adminJWT)
	api.GET("/admin/posts/:id/versions", deps.AdminContentHandler.ListPostVersions, adminJWT)
	api.POST("/admin/posts/:id/restore", deps.AdminContentHandler.RestorePostVersion, adminJWT)
	api.GET("/admin/projects", deps.AdminContentHandler.ListProjects, adminJWT)
	api.GET("/admin/projects/:id", deps.AdminContentHandler.GetProjectByID, adminJWT)
	api.POST("/admin/projects", deps.AdminContentHandler.CreateProject, adminJWT)
	api.PATCH("/admin/projects/:id", deps.AdminContentHandler.PatchProject, adminJWT)
	api.DELETE("/admin/projects/:id", deps.AdminContentHandler.DeleteProject, adminJWT)
	api.GET("/admin/projects/:id/version-state", deps.AdminContentHandler.GetProjectVersionState, adminJWT)
	api.POST("/admin/projects/versions", deps.AdminContentHandler.CreateProjectVersion, adminJWT)
	api.GET("/admin/projects/versions/:versionId", deps.AdminContentHandler.GetProjectVersion, adminJWT)
	api.PATCH("/admin/projects/versions/:versionId", deps.AdminContentHandler.UpdateProjectVersion, adminJWT)
	api.POST("/admin/projects/:id/current-version", deps.AdminContentHandler.SetProjectCurrentVersion, adminJWT)
	api.POST("/admin/projects/:id/publish", deps.AdminContentHandler.PublishProjectCurrentVersion, adminJWT)
	api.POST("/admin/projects/:id/unpublish", deps.AdminContentHandler.UnpublishProject, adminJWT)
	api.GET("/admin/projects/:id/versions", deps.AdminContentHandler.ListProjectVersions, adminJWT)
	api.POST("/admin/projects/:id/restore", deps.AdminContentHandler.RestoreProjectVersion, adminJWT)
	api.GET("/admin/tags", deps.AdminContentHandler.ListTags, adminJWT)
	api.POST("/admin/tags", deps.AdminContentHandler.CreateTag, adminJWT)
	api.PATCH("/admin/tags/:id", deps.AdminContentHandler.UpdateTag, adminJWT)
	api.DELETE("/admin/tags/:id", deps.AdminContentHandler.DeleteTag, adminJWT)
	api.GET("/admin/home", deps.AdminHomeHandler.GetHome, adminJWT)
	api.POST("/admin/home/save", deps.AdminHomeHandler.SaveHome, adminJWT)
	api.POST("/admin/home/current-version", deps.AdminHomeHandler.SaveHomeVersion, adminJWT)
	api.POST("/admin/home/publish", deps.AdminHomeHandler.PublishHomeVersion, adminJWT)
	api.GET("/admin/home/versions", deps.AdminHomeHandler.ListVersions, adminJWT)
	api.POST("/admin/home/restore", deps.AdminHomeHandler.RestoreVersion, adminJWT)
	api.GET("/admin/profile", deps.AdminProfileHandler.GetProfile, adminProfileAccess)
	api.PATCH("/admin/profile", deps.AdminProfileHandler.UpdateProfile, adminProfileAccess)
	api.POST("/admin/profile/password", deps.AdminProfileHandler.UpdatePassword, adminJWT)

	return e
}

type customValidator struct {
	validator *validator.Validate
}

func (cv *customValidator) Validate(i interface{}) error {
	return cv.validator.Struct(i)
}
