package middleware

import (
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"

	"github.com/golang-jwt/jwt/v5"
	"github.com/hyunbridge/website/backend/internal/config"
	"github.com/labstack/echo/v4"
)

const adminActorContextKey = "admin_actor"

type AdminActor struct {
	UserID   string
	Email    string
	AuthType string
}

func RequireAdminJWT(cfg config.Config) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			claims, err := parseAdminJWT(cfg, c.Request().Header.Get("Authorization"))
			if err != nil {
				return c.JSON(http.StatusUnauthorized, map[string]string{"error": err.Error()})
			}

			c.Set("claims", claims)
			subject, _ := claims["sub"].(string)
			email, _ := claims["email"].(string)
			c.Set(adminActorContextKey, AdminActor{
				UserID:   strings.TrimSpace(subject),
				Email:    strings.TrimSpace(email),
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
					return c.JSON(http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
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

			claims, err := parseAdminJWT(cfg, request.Header.Get("Authorization"))
			if err != nil {
				return c.JSON(http.StatusUnauthorized, map[string]string{"error": err.Error()})
			}

			c.Set("claims", claims)
			subject, _ := claims["sub"].(string)
			email, _ := claims["email"].(string)
			c.Set(adminActorContextKey, AdminActor{
				UserID:   strings.TrimSpace(subject),
				Email:    strings.TrimSpace(email),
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

			claims, err := parseAdminJWT(cfg, request.Header.Get("Authorization"))
			if err == nil {
				c.Set("claims", claims)
				subject, _ := claims["sub"].(string)
				email, _ := claims["email"].(string)
				c.Set(adminActorContextKey, AdminActor{
					UserID:   strings.TrimSpace(subject),
					Email:    strings.TrimSpace(email),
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

func parseAdminJWT(cfg config.Config, authHeader string) (map[string]any, error) {
	if strings.TrimSpace(cfg.JWTSecret) == "" {
		return nil, errors.New("unauthorized")
	}
	tokenString, ok := bearerToken(authHeader)
	if !ok {
		return nil, errors.New("missing_or_invalid_authorization_header")
	}

	token, err := jwt.Parse(tokenString, func(token *jwt.Token) (interface{}, error) {
		return []byte(cfg.JWTSecret), nil
	},
		jwt.WithAudience(cfg.JWTAudience),
		jwt.WithIssuer(cfg.JWTIssuer),
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(),
	)
	if err != nil || !token.Valid {
		return nil, errors.New("unauthorized")
	}

	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return nil, errors.New("unauthorized")
	}
	role, _ := claims["role"].(string)
	subject, _ := claims["sub"].(string)
	if strings.TrimSpace(role) != "admin" || strings.TrimSpace(subject) == "" {
		return nil, errors.New("unauthorized")
	}

	return map[string]any(claims), nil
}

func bearerToken(authHeader string) (string, bool) {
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
