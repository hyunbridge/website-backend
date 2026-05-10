// Package handler implements HTTP request handlers for the website backend,
// including authentication, content management, asset handling, and public
// content endpoints.
package handler

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/hyunbridge/website/backend/internal/auth"
	"github.com/hyunbridge/website/backend/internal/config"
	custommiddleware "github.com/hyunbridge/website/backend/internal/http/middleware"
	"github.com/hyunbridge/website/backend/internal/store"
	"github.com/labstack/echo/v4"
)

type AuthHandler struct {
	cfg               config.Config
	tokenService      auth.TokenService
	validator         *validator.Validate
	authStore         store.AdminAuthStore
	refreshTokenStore store.RefreshTokenStore
}

type LoginRequest struct {
	Email        string `json:"email" validate:"required,email"`
	Password     string `json:"password" validate:"required,min=8"`
	CaptchaToken string `json:"captchaToken"`
}

type RefreshRequest struct {
	RefreshToken string `json:"refreshToken" validate:"required,min=1"`
}

func NewAuthHandler(cfg config.Config, tokenService auth.TokenService, authStore store.AdminAuthStore, refreshTokenStore store.RefreshTokenStore) AuthHandler {
	return AuthHandler{
		cfg:               cfg,
		tokenService:      tokenService,
		validator:         validator.New(),
		authStore:         authStore,
		refreshTokenStore: refreshTokenStore,
	}
}

func (h AuthHandler) Login(c echo.Context) error {
	var req LoginRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_request"})
	}
	if err := h.validator.Struct(req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_credentials_shape"})
	}
	if !shouldBypassTurnstile(h.cfg) && strings.TrimSpace(req.CaptchaToken) == "" {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "captcha_required"})
	}
	if err := verifyTurnstile(c.Request().Context(), h.cfg, req.CaptchaToken, c.RealIP()); err != nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "captcha_verification_failed"})
	}

	profile, ok := h.authStore.AuthenticateAdmin(c.Request().Context(), req.Email, req.Password)
	if !ok {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "invalid_credentials"})
	}

	tokenPair, err := h.tokenService.IssueTokenPair(profile)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "failed_to_issue_token"})
	}

	refreshTokenHash := hashToken(tokenPair.RefreshToken)
	if err := h.refreshTokenStore.CreateRefreshToken(c.Request().Context(), profile.ID, refreshTokenHash, time.Now().UTC().Add(h.cfg.RefreshTokenTTL)); err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "failed_to_issue_token"})
	}

	return c.JSON(http.StatusOK, tokenPair)
}

func (h AuthHandler) Refresh(c echo.Context) error {
	var req RefreshRequest
	if err := c.Bind(&req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_request"})
	}
	if err := h.validator.Struct(req); err != nil {
		return c.JSON(http.StatusBadRequest, map[string]string{"error": "invalid_credentials_shape"})
	}

	claims, err := auth.ParseRefreshToken(h.cfg, req.RefreshToken)
	if err != nil {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "invalid_refresh_token"})
	}

	tokenHash := hashToken(req.RefreshToken)
	record, err := h.refreshTokenStore.FindRefreshTokenByHash(c.Request().Context(), tokenHash)
	if err != nil || !isActiveRefreshTokenRecord(record, claims.Subject, time.Now().UTC()) {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "invalid_refresh_token"})
	}

	if err := h.refreshTokenStore.RevokeRefreshToken(c.Request().Context(), claims.Subject, tokenHash); err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "failed_to_refresh_token"})
	}

	profile := store.AdminProfile{
		ID:       claims.Subject,
		Email:    claims.Email,
		Username: claims.Username,
	}
	if claims.Name != "" {
		name := claims.Name
		profile.FullName = &name
	}
	tokenPair, err := h.tokenService.IssueTokenPair(profile)
	if err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "failed_to_issue_token"})
	}

	newTokenHash := hashToken(tokenPair.RefreshToken)
	if err := h.refreshTokenStore.CreateRefreshToken(c.Request().Context(), claims.Subject, newTokenHash, time.Now().UTC().Add(h.cfg.RefreshTokenTTL)); err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "failed_to_issue_token"})
	}

	return c.JSON(http.StatusOK, tokenPair)
}

func (h AuthHandler) Logout(c echo.Context) error {
	claims, ok := custommiddleware.AdminClaimsFromContext(c)
	if !ok {
		return c.JSON(http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
	}

	if err := h.refreshTokenStore.RevokeAllRefreshTokens(c.Request().Context(), claims.Subject); err != nil {
		return c.JSON(http.StatusInternalServerError, map[string]string{"error": "failed_to_logout"})
	}

	return c.JSON(http.StatusOK, map[string]string{"ok": "true"})
}

func hashToken(token string) string {
	hash := sha256.Sum256([]byte(token))
	return hex.EncodeToString(hash[:])
}

func isActiveRefreshTokenRecord(record *store.RefreshTokenRecord, subject string, now time.Time) bool {
	if record == nil || record.Revoked {
		return false
	}
	if strings.TrimSpace(record.AdminID) == "" || strings.TrimSpace(record.AdminID) != strings.TrimSpace(subject) {
		return false
	}
	if record.ExpiresAt.IsZero() || !record.ExpiresAt.After(now) {
		return false
	}
	return true
}
