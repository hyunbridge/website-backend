// Package middleware provides Echo middleware for admin JWT authentication,
// bridge-secret-based access, and snapshot query authorization.
package middleware

import (
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"

	"github.com/hyunbridge/website/backend/internal/auth"
	"github.com/hyunbridge/website/backend/internal/config"
	"github.com/labstack/echo/v4"
)

const (
	adminActorContextKey  = "admin_actor"
	adminClaimsContextKey = "admin_claims"
	authTypeJWT           = "jwt"
	authTypeBridge        = "bridge"
)

const (
	ErrMsgMissingAuthHeader    = "missing_or_invalid_authorization_header"
	ErrMsgMissingBridgeUser    = "missing_bridge_user"
	ErrMsgSnapshotAuthRequired = "snapshot_auth_required"
)

type AdminActor struct {
	UserID   string
	Email    string
	AuthType string
}

func RequireAdminJWT(cfg config.Config) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			if err := setJWTAdminActor(c, cfg); err != nil {
				return unauthorized(c, err)
			}
			return next(c)
		}
	}
}

func RequireAdminJWTOrBridge(cfg config.Config) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			request := c.Request()
			bridgeSecret := strings.TrimSpace(request.Header.Get("X-Admin-Bridge-Secret"))
			if bridgeSecret != "" && secretsEqual(cfg.AdminBridgeSecret, bridgeSecret) {
				if err := setBridgeAdminActor(c, true); err != nil {
					return unauthorized(c, err)
				}
				return next(c)
			}

			if err := setJWTAdminActor(c, cfg); err != nil {
				return unauthorized(c, err)
			}
			return next(c)
		}
	}
}

func OptionalAdminJWTOrBridge(cfg config.Config) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			request := c.Request()
			bridgeSecret := strings.TrimSpace(request.Header.Get("X-Admin-Bridge-Secret"))
			if bridgeSecret != "" && secretsEqual(cfg.AdminBridgeSecret, bridgeSecret) {
				_ = setBridgeAdminActor(c, false)
				return next(c)
			}

			_ = setJWTAdminActor(c, cfg)
			return next(c)
		}
	}
}

func RequireAdminForSnapshotQuery(param string) echo.MiddlewareFunc {
	queryKey := strings.TrimSpace(param)
	if queryKey == "" {
		queryKey = "at"
	}

	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			if strings.TrimSpace(c.QueryParam(queryKey)) == "" {
				return next(c)
			}
			if _, ok := AdminActorFromContext(c); ok {
				return next(c)
			}
			return c.JSON(http.StatusUnauthorized, map[string]string{"error": ErrMsgSnapshotAuthRequired})
		}
	}
}

func AdminActorFromContext(c echo.Context) (AdminActor, bool) {
	actor, ok := c.Get(adminActorContextKey).(AdminActor)
	return actor, ok
}

func AdminClaimsFromContext(c echo.Context) (auth.AdminClaims, bool) {
	claims, ok := c.Get(adminClaimsContextKey).(auth.AdminClaims)
	return claims, ok
}

func parseAdminClaims(cfg config.Config, authHeader string) (auth.AdminClaims, error) {
	tokenString, ok := BearerToken(authHeader)
	if !ok {
		return auth.AdminClaims{}, errors.New(ErrMsgMissingAuthHeader)
	}
	return auth.ParseAdminToken(cfg, tokenString)
}

func setJWTAdminActor(c echo.Context, cfg config.Config) error {
	claims, err := parseAdminClaims(cfg, c.Request().Header.Get(echo.HeaderAuthorization))
	if err != nil {
		return err
	}
	c.Set(adminClaimsContextKey, claims)
	c.Set(adminActorContextKey, AdminActor{
		UserID:   strings.TrimSpace(claims.Subject),
		Email:    strings.TrimSpace(claims.Email),
		AuthType: authTypeJWT,
	})
	return nil
}

func setBridgeAdminActor(c echo.Context, requireUser bool) error {
	request := c.Request()
	userID := strings.TrimSpace(request.Header.Get("X-Admin-User-Id"))
	if userID == "" {
		if requireUser {
			return errors.New(ErrMsgMissingBridgeUser)
		}
		return nil
	}
	c.Set(adminActorContextKey, AdminActor{
		UserID:   userID,
		Email:    strings.TrimSpace(request.Header.Get("X-Admin-User-Email")),
		AuthType: authTypeBridge,
	})
	return nil
}

func unauthorized(c echo.Context, err error) error {
	return c.JSON(http.StatusUnauthorized, map[string]string{"error": err.Error()})
}

func BearerToken(authHeader string) (string, bool) {
	scheme, token, ok := strings.Cut(strings.TrimSpace(authHeader), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(token)
	if token == "" || strings.ContainsAny(token, " \t\r\n") {
		return "", false
	}
	return token, true
}

func secretsEqual(expected string, provided string) bool {
	expected = strings.TrimSpace(expected)
	provided = strings.TrimSpace(provided)
	if expected == "" || provided == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(expected), []byte(provided)) == 1
}
