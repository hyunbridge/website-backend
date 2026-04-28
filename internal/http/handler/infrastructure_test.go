package handler

import (
	"context"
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

type fakeAssetAdminStore struct {
	keys map[string]bool
}

func (s fakeAssetAdminStore) AddPostAsset(ctx context.Context, id, objectKey string) error {
	return nil
}

func (s fakeAssetAdminStore) AddProjectAsset(ctx context.Context, id, objectKey string) error {
	return nil
}

func (s fakeAssetAdminStore) AssetKeyExists(ctx context.Context, objectKey string) (bool, error) {
	return s.keys[objectKey], nil
}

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

func TestFilterAllowedDeleteKeysRequiresKnownAssetOrActorAvatar(t *testing.T) {
	e := echo.New()
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)
	c.Set("admin_actor", custommiddleware.AdminActor{UserID: "admin-1"})
	h := InfrastructureHandler{
		assets: fakeAssetAdminStore{keys: map[string]bool{
			"assets/post-1/known.webp": true,
		}},
	}

	keys, err := h.filterAllowedDeleteKeys(c, []string{
		"assets/post-1/known.webp",
		"assets/post-1/unknown.webp",
		"avatars/admin-1/me.png",
		"avatars/other-user/avatar.png",
		"misc/file.png",
		"/assets/post-1/known.webp",
	})
	if err != nil {
		t.Fatalf("filterAllowedDeleteKeys() error = %v", err)
	}

	want := []string{"assets/post-1/known.webp", "avatars/admin-1/me.png"}
	if len(keys) != len(want) {
		t.Fatalf("filterAllowedDeleteKeys() = %#v, want %#v", keys, want)
	}
	for index := range want {
		if keys[index] != want[index] {
			t.Fatalf("filterAllowedDeleteKeys() = %#v, want %#v", keys, want)
		}
	}
}

func TestTokenFromAuthorization(t *testing.T) {
	e := echo.New()
	req := httptest.NewRequest(http.MethodGet, "/?token=query-token", nil)
	req.Header.Set(echo.HeaderAuthorization, "Bearer header-token")
	rec := httptest.NewRecorder()
	c := e.NewContext(req, rec)

	if got := tokenFromAuthorization(c); got != "header-token" {
		t.Fatalf("tokenFromAuthorization() = %q, want %q", got, "header-token")
	}

	req = httptest.NewRequest(http.MethodGet, "/?token=query-token", nil)
	rec = httptest.NewRecorder()
	c = e.NewContext(req, rec)
	if got := tokenFromAuthorization(c); got != "" {
		t.Fatalf("tokenFromAuthorization() = %q, want empty token from query string", got)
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
	if err := verifyTurnstile(cfg, "", ""); err != nil {
		t.Fatalf("verifyTurnstile() error = %v, want nil", err)
	}
}
