package handler

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/hyunbridge/website/backend/internal/config"
	"github.com/labstack/echo/v4"
)

type readinessChecker interface {
	Ping(ctx context.Context) error
}

type HealthHandler struct {
	cfg config.Config
	db  readinessChecker
}

func NewHealthHandler(cfg config.Config, db readinessChecker) HealthHandler {
	return HealthHandler{cfg: cfg, db: db}
}

func (h HealthHandler) Readiness(c echo.Context) error {
	if h.db != nil {
		ctx, cancel := context.WithTimeout(c.Request().Context(), 2*time.Second)
		defer cancel()

		if err := h.db.Ping(ctx); err != nil {
			return c.JSON(http.StatusServiceUnavailable, map[string]string{
				"status": "degraded",
				"error":  "database_unavailable",
			})
		}
	}

	return c.JSON(http.StatusOK, map[string]string{"status": "ok"})
}

func (h HealthHandler) Info(c echo.Context) error {
	payload := map[string]any{
		"service": "website-api",
		"version": "0.1.0",
		"targets": []string{
			"admin-auth",
			"content-api",
			"asset-api",
			"cv-content",
		},
	}
	if strings.ToLower(strings.TrimSpace(h.cfg.AppEnv)) != "production" {
		payload["env"] = h.cfg.AppEnv
	}
	return c.JSON(http.StatusOK, payload)
}
