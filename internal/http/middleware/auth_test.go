package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/hyunbridge/website/backend/internal/auth"
	"github.com/hyunbridge/website/backend/internal/config"
	"github.com/hyunbridge/website/backend/internal/store"
	"github.com/labstack/echo/v4"
)

func TestRequireAdminJWTAllowsValidToken(t *testing.T) {
	cfg := config.Config{
		JWTSecret:      "test-secret",
		JWTIssuer:      "issuer",
		JWTAudience:    "audience",
		AccessTokenTTL: time.Hour,
	}
	token, err := auth.NewTokenService(cfg).IssueAdminToken(store.AdminProfile{
		ID:       "admin-1",
		Email:    "admin@example.com",
		Username: "admin",
	})
	if err != nil {
		t.Fatalf("IssueAdminToken() error = %v", err)
	}

	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set(echo.HeaderAuthorization, "Bearer "+token.AccessToken)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	called := false
	next := RequireAdminJWT(cfg)(func(c echo.Context) error {
		called = true
		actor, ok := AdminActorFromContext(c)
		if !ok {
			t.Fatalf("AdminActorFromContext() ok = false, want true")
		}
		if actor.UserID != "admin-1" || actor.Email != "admin@example.com" || actor.AuthType != "jwt" {
			t.Fatalf("AdminActorFromContext() = %#v, want jwt actor", actor)
		}
		claims, ok := AdminClaimsFromContext(c)
		if !ok {
			t.Fatalf("AdminClaimsFromContext() ok = false, want true")
		}
		if claims.Subject != "admin-1" || claims.Email != "admin@example.com" || claims.Role != "admin" {
			t.Fatalf("AdminClaimsFromContext() = %#v, want admin claims", claims)
		}
		return c.String(http.StatusOK, "ok")
	})

	if err := next(c); err != nil {
		t.Fatalf("middleware returned error: %v", err)
	}
	if !called {
		t.Fatalf("next handler was not called")
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
}

func TestRequireAdminJWTRejectsMissingToken(t *testing.T) {
	cfg := config.Config{JWTSecret: "test-secret", JWTIssuer: "issuer", JWTAudience: "audience", AccessTokenTTL: time.Hour}
	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	next := RequireAdminJWT(cfg)(func(c echo.Context) error {
		t.Fatalf("next handler should not be called")
		return nil
	})

	if err := next(c); err != nil {
		t.Fatalf("middleware returned error: %v", err)
	}
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
}

func TestBearerTokenAcceptsCaseInsensitiveScheme(t *testing.T) {
	token, ok := BearerToken("bearer token-value")
	if !ok || token != "token-value" {
		t.Fatalf("BearerToken() = %q, %v, want token-value, true", token, ok)
	}
}

func TestBearerTokenRejectsMalformedHeader(t *testing.T) {
	for _, header := range []string{"", "Bearer", "Bearer ", "Basic token", "Bearer token extra"} {
		if token, ok := BearerToken(header); ok {
			t.Fatalf("BearerToken(%q) = %q, true, want false", header, token)
		}
	}
}

func TestRequireAdminJWTOrBridgeAllowsBridgeSecret(t *testing.T) {
	cfg := config.Config{AdminBridgeSecret: "bridge-secret", JWTSecret: "test-secret", JWTIssuer: "issuer", JWTAudience: "audience", AccessTokenTTL: time.Hour}
	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Admin-Bridge-Secret", "bridge-secret")
	req.Header.Set("X-Admin-User-Id", "user-1")
	req.Header.Set("X-Admin-User-Email", "user@example.com")
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	next := RequireAdminJWTOrBridge(cfg)(func(c echo.Context) error {
		actor, ok := AdminActorFromContext(c)
		if !ok {
			t.Fatalf("AdminActorFromContext() ok = false, want true")
		}
		if actor.UserID != "user-1" || actor.Email != "user@example.com" || actor.AuthType != "bridge" {
			t.Fatalf("AdminActorFromContext() = %#v, want bridge actor", actor)
		}
		return c.NoContent(http.StatusOK)
	})

	if err := next(c); err != nil {
		t.Fatalf("middleware returned error: %v", err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
}

func TestRequireAdminJWTOrBridgeFallsBackToJWTWhenBridgeSecretIsInvalid(t *testing.T) {
	cfg := config.Config{
		AdminBridgeSecret: "bridge-secret",
		JWTSecret:         "test-secret",
		JWTIssuer:         "issuer",
		JWTAudience:       "audience",
		AccessTokenTTL:    time.Hour,
	}
	token, err := auth.NewTokenService(cfg).IssueAdminToken(store.AdminProfile{
		ID:       "admin-2",
		Email:    "admin2@example.com",
		Username: "admin",
	})
	if err != nil {
		t.Fatalf("IssueAdminToken() error = %v", err)
	}

	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Admin-Bridge-Secret", "invalid-bridge-secret")
	req.Header.Set(echo.HeaderAuthorization, "Bearer "+token.AccessToken)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	next := RequireAdminJWTOrBridge(cfg)(func(c echo.Context) error {
		actor, ok := AdminActorFromContext(c)
		if !ok {
			t.Fatalf("AdminActorFromContext() ok = false, want true")
		}
		if actor.UserID != "admin-2" || actor.Email != "admin2@example.com" || actor.AuthType != "jwt" {
			t.Fatalf("AdminActorFromContext() = %#v, want jwt actor", actor)
		}
		return c.NoContent(http.StatusOK)
	})

	if err := next(c); err != nil {
		t.Fatalf("middleware returned error: %v", err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
}

func TestOptionalAdminJWTOrBridgeFallsBackToJWTWhenBridgeSecretIsInvalid(t *testing.T) {
	cfg := config.Config{
		AdminBridgeSecret: "bridge-secret",
		JWTSecret:         "test-secret",
		JWTIssuer:         "issuer",
		JWTAudience:       "audience",
		AccessTokenTTL:    time.Hour,
	}
	token, err := auth.NewTokenService(cfg).IssueAdminToken(store.AdminProfile{
		ID:       "admin-3",
		Email:    "admin3@example.com",
		Username: "admin",
	})
	if err != nil {
		t.Fatalf("IssueAdminToken() error = %v", err)
	}

	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Admin-Bridge-Secret", "invalid-bridge-secret")
	req.Header.Set(echo.HeaderAuthorization, "Bearer "+token.AccessToken)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	next := OptionalAdminJWTOrBridge(cfg)(func(c echo.Context) error {
		actor, ok := AdminActorFromContext(c)
		if !ok {
			t.Fatalf("AdminActorFromContext() ok = false, want true")
		}
		if actor.UserID != "admin-3" || actor.Email != "admin3@example.com" || actor.AuthType != "jwt" {
			t.Fatalf("AdminActorFromContext() = %#v, want jwt actor", actor)
		}
		return c.NoContent(http.StatusOK)
	})

	if err := next(c); err != nil {
		t.Fatalf("middleware returned error: %v", err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
}

func TestRequireAdminForSnapshotQueryRequiresActor(t *testing.T) {
	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/?at=commit-sha", nil)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	next := RequireAdminForSnapshotQuery("at")(func(c echo.Context) error {
		return c.NoContent(http.StatusOK)
	})

	if err := next(c); err != nil {
		t.Fatalf("middleware returned error: %v", err)
	}
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}

	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	c.Set(adminActorContextKey, AdminActor{UserID: "admin-1", AuthType: "jwt"})
	if err := next(c); err != nil {
		t.Fatalf("middleware returned error: %v", err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
}
