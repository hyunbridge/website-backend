package auth

import (
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/hyunbridge/website/backend/internal/config"
	"github.com/hyunbridge/website/backend/internal/store"
)

func TestIssueAdminToken(t *testing.T) {
	cfg := config.Config{
		JWTSecret:      "test-secret",
		JWTIssuer:      "issuer",
		JWTAudience:    "audience",
		AccessTokenTTL: 2 * time.Hour,
	}
	service := NewTokenService(cfg)
	fullName := "Admin User"
	token, err := service.IssueAdminToken(store.AdminProfile{
		ID:       "admin-1",
		Email:    "admin@example.com",
		Username: "admin",
		FullName: &fullName,
	})
	if err != nil {
		t.Fatalf("IssueAdminToken() error = %v", err)
	}

	parsed, err := jwt.Parse(token.AccessToken, func(token *jwt.Token) (interface{}, error) {
		return []byte(cfg.JWTSecret), nil
	}, jwt.WithAudience(cfg.JWTAudience), jwt.WithIssuer(cfg.JWTIssuer), jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithExpirationRequired(), jwt.WithIssuedAt())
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
	if got := claims["sub"]; got != "admin-1" {
		t.Fatalf("sub = %v, want %q", got, "admin-1")
	}
	if got := claims["role"]; got != "admin" {
		t.Fatalf("role = %v, want %q", got, "admin")
	}
	if got := claims["email"]; got != "admin@example.com" {
		t.Fatalf("email = %v, want %q", got, "admin@example.com")
	}
	if got := claims["username"]; got != "admin" {
		t.Fatalf("username = %v, want %q", got, "admin")
	}
	if got := claims["name"]; got != "Admin User" {
		t.Fatalf("name = %v, want %q", got, "Admin User")
	}
	if got := token.ExpiresIn; got != int64(2*time.Hour/time.Second) {
		t.Fatalf("ExpiresIn = %d, want %d", got, int64(2*time.Hour/time.Second))
	}

	typedClaims, err := ParseAdminToken(cfg, token.AccessToken)
	if err != nil {
		t.Fatalf("ParseAdminToken() error = %v", err)
	}
	if typedClaims.Subject != "admin-1" || typedClaims.Role != "admin" || typedClaims.Email != "admin@example.com" {
		t.Fatalf("ParseAdminToken() = %#v, want admin claims", typedClaims)
	}
	if strings.TrimSpace(typedClaims.ID) == "" {
		t.Fatalf("ParseAdminToken() ID is empty, want jwt id")
	}
}

func TestIssueTokenPairGeneratesDistinctTokensAtSameIssuedAt(t *testing.T) {
	cfg := config.Config{
		JWTSecret:       "test-secret",
		JWTIssuer:       "issuer",
		JWTAudience:     "audience",
		AccessTokenTTL:  time.Hour,
		RefreshTokenTTL: 24 * time.Hour,
	}
	fixedNow := time.Date(2026, 5, 10, 12, 0, 0, 0, time.UTC)
	service := TokenService{
		cfg: cfg,
		now: func() time.Time {
			return fixedNow
		},
	}
	profile := store.AdminProfile{
		ID:       "admin-1",
		Email:    "admin@example.com",
		Username: "admin",
	}

	first, err := service.IssueTokenPair(profile)
	if err != nil {
		t.Fatalf("IssueTokenPair() first error = %v", err)
	}
	second, err := service.IssueTokenPair(profile)
	if err != nil {
		t.Fatalf("IssueTokenPair() second error = %v", err)
	}

	if first.AccessToken == second.AccessToken {
		t.Fatalf("access tokens are identical for same issued-at timestamp")
	}
	if first.RefreshToken == second.RefreshToken {
		t.Fatalf("refresh tokens are identical for same issued-at timestamp")
	}
}

func TestIssueAdminTokenRequiresSecretAndSubject(t *testing.T) {
	tests := []struct {
		name    string
		cfg     config.Config
		profile store.AdminProfile
	}{
		{
			name:    "missing secret",
			cfg:     config.Config{},
			profile: store.AdminProfile{ID: "admin-1"},
		},
		{
			name: "missing subject",
			cfg:  config.Config{JWTSecret: "test-secret"},
			profile: store.AdminProfile{
				ID: "",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			token, err := NewTokenService(tc.cfg).IssueAdminToken(tc.profile)
			if err == nil {
				t.Fatalf("IssueAdminToken() error = nil, want non-nil")
			}
			if token.AccessToken != "" || token.ExpiresIn != 0 {
				t.Fatalf("IssueAdminToken() = %#v, want zero value", token)
			}
			if !strings.Contains(err.Error(), "secret") && !strings.Contains(err.Error(), "required") {
				t.Fatalf("IssueAdminToken() error = %v, want a validation error", err)
			}
		})
	}
}
