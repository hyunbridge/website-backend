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
)

type AdminActor struct {
	UserID   string
	Email    string
	AuthType string
}

func RequireAdminJWT(cfg config.Config) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			claims, err := parseAdminClaims(cfg, c.Request().Header.Get("Authorization"))
			if err != nil {
				return c.JSON(http.StatusUnauthorized, map[string]string{"error": err.Error()})
			}

			c.Set(adminClaimsContextKey, claims)
			c.Set(adminActorContextKey, AdminActor{
				UserID:   strings.TrimSpace(claims.Subject),
				Email:    strings.TrimSpace(claims.Email),
				AuthType: "jwt",
			})
			return next(c)
		}
	}
}

func RequireAdminJWTOrBridge(cfg config.Config) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			request := c.Request()
			bridgeSecret := strings.TrimSpace(request.Header.Get("X-Admin-Bridge-Secret"))
			if bridgeSecret != "" {
				if !secretsEqual(cfg.AdminBridgeSecret, bridgeSecret) {
					claims, err := parseAdminClaims(cfg, request.Header.Get("Authorization"))
					if err != nil {
						return c.JSON(http.StatusUnauthorized, map[string]string{"error": err.Error()})
					}

					c.Set(adminClaimsContextKey, claims)
					c.Set(adminActorContextKey, AdminActor{
						UserID:   strings.TrimSpace(claims.Subject),
						Email:    strings.TrimSpace(claims.Email),
						AuthType: "jwt",
					})
					return next(c)
				}

				userID := strings.TrimSpace(request.Header.Get("X-Admin-User-Id"))
				email := strings.TrimSpace(request.Header.Get("X-Admin-User-Email"))
				if userID == "" {
					return c.JSON(http.StatusUnauthorized, map[string]string{"error": "missing_bridge_user"})
				}

				c.Set(adminActorContextKey, AdminActor{
					UserID:   userID,
					Email:    email,
					AuthType: "bridge",
				})
				return next(c)
			}

			claims, err := parseAdminClaims(cfg, request.Header.Get("Authorization"))
			if err != nil {
				return c.JSON(http.StatusUnauthorized, map[string]string{"error": err.Error()})
			}

			c.Set(adminClaimsContextKey, claims)
			c.Set(adminActorContextKey, AdminActor{
				UserID:   strings.TrimSpace(claims.Subject),
				Email:    strings.TrimSpace(claims.Email),
				AuthType: "jwt",
			})
			return next(c)
		}
	}
}

func OptionalAdminJWTOrBridge(cfg config.Config) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			request := c.Request()
			bridgeSecret := strings.TrimSpace(request.Header.Get("X-Admin-Bridge-Secret"))
			if bridgeSecret != "" {
				if !secretsEqual(cfg.AdminBridgeSecret, bridgeSecret) {
					claims, err := parseAdminClaims(cfg, request.Header.Get("Authorization"))
					if err == nil {
						c.Set(adminClaimsContextKey, claims)
						c.Set(adminActorContextKey, AdminActor{
							UserID:   strings.TrimSpace(claims.Subject),
							Email:    strings.TrimSpace(claims.Email),
							AuthType: "jwt",
						})
					}
					return next(c)
				}

				userID := strings.TrimSpace(request.Header.Get("X-Admin-User-Id"))
				email := strings.TrimSpace(request.Header.Get("X-Admin-User-Email"))
				if userID != "" {
					c.Set(adminActorContextKey, AdminActor{
						UserID:   userID,
						Email:    email,
						AuthType: "bridge",
					})
				}
				return next(c)
			}

			claims, err := parseAdminClaims(cfg, request.Header.Get("Authorization"))
			if err == nil {
				c.Set(adminClaimsContextKey, claims)
				c.Set(adminActorContextKey, AdminActor{
					UserID:   strings.TrimSpace(claims.Subject),
					Email:    strings.TrimSpace(claims.Email),
					AuthType: "jwt",
				})
			}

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
			return c.JSON(http.StatusUnauthorized, map[string]string{"error": "snapshot_auth_required"})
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
		return auth.AdminClaims{}, errors.New("missing_or_invalid_authorization_header")
	}
	return auth.ParseAdminToken(cfg, tokenString)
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
