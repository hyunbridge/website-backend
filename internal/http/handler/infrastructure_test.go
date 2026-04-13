package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/hyunbridge/website/backend/internal/config"
	custommiddleware "github.com/hyunbridge/website/backend/internal/http/middleware"
	"github.com/labstack/echo/v4"
)

func TestResolveAssetUploadContentType(t *testing.T) {
	tests := []struct {
		name        string
		contentType string
		filename    string
		wantType    string
		wantExt     string
		wantErr     bool
	}{
		{
			name:        "jpeg with parameters",
			contentType: "image/jpeg; charset=binary",
			filename:    "photo.JPG",
			wantType:    "image/jpeg",
			wantExt:     ".jpg",
		},
		{
			name:        "png",
			contentType: "image/png",
			filename:    "image.png",
			wantType:    "image/png",
			wantExt:     ".png",
		},
		{
			name:        "invalid extension",
			contentType: "image/png",
			filename:    "image.jpg",
			wantErr:     true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotType, gotExt, err := resolveAssetUploadContentType(tc.contentType, tc.filename)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("resolveAssetUploadContentType() error = nil, want non-nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("resolveAssetUploadContentType() error = %v", err)
			}
			if gotType != tc.wantType || gotExt != tc.wantExt {
				t.Fatalf("resolveAssetUploadContentType() = (%q, %q), want (%q, %q)", gotType, gotExt, tc.wantType, tc.wantExt)
			}
		})
	}
}

func TestBuildAssetObjectKey(t *testing.T) {
	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	c.Set("admin_actor", custommiddleware.AdminActor{UserID: "admin-1"})

	key, err := buildAssetObjectKey(c, "avatar", "", ".png")
	if err != nil {
		t.Fatalf("buildAssetObjectKey() error = %v", err)
	}
	if !strings.HasPrefix(key, "avatars/") {
		t.Fatalf("buildAssetObjectKey() = %q, want avatar prefix", key)
	}

	key, err = buildAssetObjectKey(c, "post", "post-1", ".jpg")
	if err != nil {
		t.Fatalf("buildAssetObjectKey() error = %v", err)
	}
	if !strings.HasPrefix(key, "assets/") {
		t.Fatalf("buildAssetObjectKey() = %q, want asset prefix", key)
	}

	if _, err := buildAssetObjectKey(c, "unknown", "id", ".png"); err == nil {
		t.Fatalf("buildAssetObjectKey() error = nil, want non-nil")
	}
}

func TestTokenFromAuthorizationOrQuery(t *testing.T) {
	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/?token=query-token", nil)
	req.Header.Set(echo.HeaderAuthorization, "Bearer header-token")
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	if got := tokenFromAuthorizationOrQuery(c, "token"); got != "header-token" {
		t.Fatalf("tokenFromAuthorizationOrQuery() = %q, want %q", got, "header-token")
	}

	req = httptest.NewRequest(http.MethodGet, "/?token=query-token", nil)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	if got := tokenFromAuthorizationOrQuery(c, "token"); got != "query-token" {
		t.Fatalf("tokenFromAuthorizationOrQuery() = %q, want %q", got, "query-token")
	}
}

func TestCVPDFHelpers(t *testing.T) {
	if got := buildCVPDFObjectKey(""); got != cvPDFFallbackKey {
		t.Fatalf("buildCVPDFObjectKey() = %q, want fallback %q", got, cvPDFFallbackKey)
	}
	if got := buildCVPDFObjectKey("2024/04/01 12:00:00 +0000"); got == cvPDFFallbackKey || got == "" {
		t.Fatalf("buildCVPDFObjectKey() = %q, want sanitized object key", got)
	}
	if got := getCVPDFCacheControl(""); got != "public, max-age=60, stale-while-revalidate=86400" {
		t.Fatalf("getCVPDFCacheControl() = %q, want fallback cache-control", got)
	}
	if got := getCVPDFCacheControl("2024-04-01T12:00:00Z"); got != "public, max-age=31536000, immutable" {
		t.Fatalf("getCVPDFCacheControl() = %q, want immutable cache-control", got)
	}
}

func TestCVRenderTarget(t *testing.T) {
	h := InfrastructureHandler{cfg: config.Config{CVSourceURL: "https://cv.example.com/view"}}
	got, err := h.cvRenderTarget()
	if err != nil {
		t.Fatalf("cvRenderTarget() error = %v", err)
	}
	if got != "https://cv.example.com/view" {
		t.Fatalf("cvRenderTarget() = %q, want direct source url", got)
	}

	h = InfrastructureHandler{cfg: config.Config{PublicSiteURL: "https://example.com/"}}
	got, err = h.cvRenderTarget()
	if err != nil {
		t.Fatalf("cvRenderTarget() error = %v", err)
	}
	if got != "https://example.com/cv/print" {
		t.Fatalf("cvRenderTarget() = %q, want print route", got)
	}

	h = InfrastructureHandler{cfg: config.Config{PublicSiteURL: "://invalid"}}
	if _, err := h.cvRenderTarget(); err == nil {
		t.Fatalf("cvRenderTarget() error = nil, want non-nil")
	}
}

func TestIssueProtectedEmailToken(t *testing.T) {
	cfg := config.Config{
		ProtectedEmailTokenSecret:   "protected-secret",
		ProtectedEmailTokenIssuer:   "issuer",
		ProtectedEmailTokenAudience: "audience",
		ProtectedEmailTokenTTL:      time.Hour,
		ProtectedEmail:              "hidden@example.com",
	}
	h := InfrastructureHandler{cfg: cfg}
	token, err := h.issueProtectedEmailToken()
	if err != nil {
		t.Fatalf("issueProtectedEmailToken() error = %v", err)
	}

	parsed, err := jwt.Parse(token, func(token *jwt.Token) (interface{}, error) {
		return []byte(cfg.ProtectedEmailTokenSecret), nil
	}, jwt.WithAudience(cfg.ProtectedEmailTokenAudience), jwt.WithIssuer(cfg.ProtectedEmailTokenIssuer), jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithExpirationRequired())
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if !parsed.Valid {
		t.Fatalf("parsed token is invalid")
	}
	claims, ok := parsed.Claims.(jwt.MapClaims)
	if !ok {
		t.Fatalf("claims type = %T, want jwt.MapClaims", parsed.Claims)
	}
	if claims["verified"] != true {
		t.Fatalf("verified = %v, want true", claims["verified"])
	}
	if claims["email"] != "hidden@example.com" {
		t.Fatalf("email = %v, want hidden@example.com", claims["email"])
	}
	if claims["sub"] != "protected-email" {
		t.Fatalf("sub = %v, want protected-email", claims["sub"])
	}
}

func TestTurnstileBypassInDevelopment(t *testing.T) {
	cfg := config.Config{AppEnv: "development"}
	if !shouldBypassTurnstile(cfg) {
		t.Fatalf("shouldBypassTurnstile() = false, want true")
	}
	if err := verifyTurnstile(cfg, ""); err != nil {
		t.Fatalf("verifyTurnstile() error = %v, want nil", err)
	}
}
