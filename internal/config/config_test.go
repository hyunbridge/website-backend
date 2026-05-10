package config

import (
	"testing"
	"time"
)

const (
	testJWTSecret       = "0123456789abcdef0123456789abcdef"
	testBridgeSecret    = "bridge-secret-0123456789abcdef012"
	testTurnstileSecret = "turnstile-secret-0123456789abcdef"
	testProtectedSecret = "protected-secret-0123456789abcdef"
	testPostgresDSN     = "postgres://user:pass@localhost:5432/db"
)

func TestValidateForServerRequiresPostgresDSN(t *testing.T) {
	cfg := Config{}

	if err := cfg.ValidateForServer(); err == nil {
		t.Fatalf("ValidateForServer() error = nil, want non-nil")
	}
}

func TestValidateForServerRejectsPlaceholderSecretsInProduction(t *testing.T) {
	cfg := Config{
		PostgresDSN:            testPostgresDSN,
		AppEnv:                 "production",
		JWTSecret:              "change-me",
		AdminBridgeSecret:      "change-me",
		AccessTokenTTL:         time.Hour,
		RefreshTokenTTL:        time.Hour,
		ProtectedEmailTokenTTL: 30 * time.Minute,
	}

	if err := cfg.ValidateForServer(); err == nil {
		t.Fatalf("ValidateForServer() error = nil, want non-nil")
	}
}

func TestValidateForServerRequiresJWTSecretInAllEnvironments(t *testing.T) {
	cfg := Config{
		PostgresDSN:            testPostgresDSN,
		AppEnv:                 "development",
		AccessTokenTTL:         time.Hour,
		RefreshTokenTTL:        time.Hour,
		ProtectedEmailTokenTTL: 30 * time.Minute,
		AssetGCInterval:        time.Minute,
		AssetGCBatchSize:       1,
		AssetGCMaxAttempts:     1,
		AssetMaxUploadBytes:    1024,
	}

	if err := cfg.ValidateForServer(); err == nil {
		t.Fatalf("ValidateForServer() error = nil, want non-nil")
	}
}

func TestValidateForServerRequiresProtectedEmailTokenSecretWhenProtectedEmailConfigured(t *testing.T) {
	cfg := Config{
		PostgresDSN:            testPostgresDSN,
		AppEnv:                 "development",
		JWTSecret:              testJWTSecret,
		AccessTokenTTL:         time.Hour,
		RefreshTokenTTL:        time.Hour,
		ProtectedEmail:         "admin@example.com",
		ProtectedEmailTokenTTL: 30 * time.Minute,
		AssetGCInterval:        time.Minute,
		AssetGCBatchSize:       1,
		AssetGCMaxAttempts:     1,
		AssetMaxUploadBytes:    1024,
	}

	if err := cfg.ValidateForServer(); err == nil {
		t.Fatalf("ValidateForServer() error = nil, want non-nil")
	}
}

func TestValidateForServerRejectsIdleConnsGreaterThanOpenConns(t *testing.T) {
	cfg := Config{
		PostgresDSN:            testPostgresDSN,
		AppEnv:                 "development",
		JWTSecret:              testJWTSecret,
		AccessTokenTTL:         time.Hour,
		RefreshTokenTTL:        time.Hour,
		ProtectedEmailTokenTTL: 30 * time.Minute,
		PostgresMaxOpenConns:   2,
		PostgresMaxIdleConns:   3,
		AssetGCInterval:        time.Minute,
		AssetGCBatchSize:       1,
		AssetGCMaxAttempts:     1,
		AssetMaxUploadBytes:    1024,
		CORSAllowedOrigins:     []string{"http://localhost:3000"},
	}

	if err := cfg.ValidateForServer(); err == nil {
		t.Fatalf("ValidateForServer() error = nil, want non-nil")
	}
}

func TestValidateForServerTrimsProtectedEmailBeforeRequiringTokenSecret(t *testing.T) {
	cfg := Config{
		PostgresDSN:            testPostgresDSN,
		AppEnv:                 "development",
		JWTSecret:              testJWTSecret,
		AccessTokenTTL:         time.Hour,
		RefreshTokenTTL:        time.Hour,
		ProtectedEmail:         "   ",
		ProtectedEmailTokenTTL: 30 * time.Minute,
		CORSAllowedOrigins:     []string{"http://localhost:3000"},
		AssetGCInterval:        time.Minute,
		AssetGCBatchSize:       1,
		AssetGCMaxAttempts:     1,
		AssetMaxUploadBytes:    1024,
	}

	if err := cfg.ValidateForServer(); err != nil {
		t.Fatalf("ValidateForServer() error = %v, want nil", err)
	}
}

func TestValidateForServerRejectsWildcardCorsInProduction(t *testing.T) {
	cfg := Config{
		PostgresDSN:            testPostgresDSN,
		AppEnv:                 "production",
		JWTSecret:              testJWTSecret,
		TurnstileSecret:        testTurnstileSecret,
		AdminBridgeSecret:      testBridgeSecret,
		CORSAllowedOrigins:     []string{"*"},
		AccessTokenTTL:         time.Hour,
		RefreshTokenTTL:        time.Hour,
		ProtectedEmailTokenTTL: 30 * time.Minute,
		AssetGCInterval:        time.Minute,
		AssetGCBatchSize:       1,
		AssetGCMaxAttempts:     1,
	}

	if err := cfg.ValidateForServer(); err == nil {
		t.Fatalf("ValidateForServer() error = nil, want non-nil")
	}
}

func TestValidateForServerRejectsShortProductionSecrets(t *testing.T) {
	cfg := Config{
		PostgresDSN:            testPostgresDSN,
		AppEnv:                 "production",
		JWTSecret:              "short-secret",
		TurnstileSecret:        testTurnstileSecret,
		CORSAllowedOrigins:     []string{"https://example.com"},
		AccessTokenTTL:         time.Hour,
		RefreshTokenTTL:        time.Hour,
		ProtectedEmailTokenTTL: 30 * time.Minute,
		AssetGCInterval:        time.Minute,
		AssetGCBatchSize:       1,
		AssetGCMaxAttempts:     1,
	}

	if err := cfg.ValidateForServer(); err == nil {
		t.Fatalf("ValidateForServer() error = nil, want non-nil")
	}
}

func TestValidateForServerRequiresTurnstileSecretInProduction(t *testing.T) {
	cfg := Config{
		PostgresDSN:            testPostgresDSN,
		AppEnv:                 "production",
		JWTSecret:              testJWTSecret,
		CORSAllowedOrigins:     []string{"https://example.com"},
		AccessTokenTTL:         time.Hour,
		RefreshTokenTTL:        time.Hour,
		ProtectedEmailTokenTTL: 30 * time.Minute,
		AssetGCInterval:        time.Minute,
		AssetGCBatchSize:       1,
		AssetGCMaxAttempts:     1,
	}

	if err := cfg.ValidateForServer(); err == nil {
		t.Fatalf("ValidateForServer() error = nil, want non-nil")
	}
}

func TestValidateForServerRejectsInsecureProductionCorsOrigin(t *testing.T) {
	cfg := Config{
		PostgresDSN:            testPostgresDSN,
		AppEnv:                 "production",
		JWTSecret:              testJWTSecret,
		TurnstileSecret:        testTurnstileSecret,
		CORSAllowedOrigins:     []string{"http://example.com"},
		AccessTokenTTL:         time.Hour,
		RefreshTokenTTL:        time.Hour,
		ProtectedEmailTokenTTL: 30 * time.Minute,
		AssetGCInterval:        time.Minute,
		AssetGCBatchSize:       1,
		AssetGCMaxAttempts:     1,
	}

	if err := cfg.ValidateForServer(); err == nil {
		t.Fatalf("ValidateForServer() error = nil, want non-nil")
	}
}

func TestValidateForServerRejectsCorsOriginWithPath(t *testing.T) {
	cfg := Config{
		PostgresDSN:            testPostgresDSN,
		AppEnv:                 "production",
		JWTSecret:              testJWTSecret,
		TurnstileSecret:        testTurnstileSecret,
		CORSAllowedOrigins:     []string{"https://example.com/admin"},
		AccessTokenTTL:         time.Hour,
		RefreshTokenTTL:        time.Hour,
		ProtectedEmailTokenTTL: 30 * time.Minute,
		AssetGCInterval:        time.Minute,
		AssetGCBatchSize:       1,
		AssetGCMaxAttempts:     1,
	}

	if err := cfg.ValidateForServer(); err == nil {
		t.Fatalf("ValidateForServer() error = nil, want non-nil")
	}
}

func TestValidateForServerRejectsBlankCorsOrigins(t *testing.T) {
	cfg := Config{
		PostgresDSN:            testPostgresDSN,
		AppEnv:                 "development",
		CORSAllowedOrigins:     []string{" ", "\t"},
		AccessTokenTTL:         time.Hour,
		RefreshTokenTTL:        time.Hour,
		ProtectedEmailTokenTTL: 30 * time.Minute,
		AssetGCInterval:        time.Minute,
		AssetGCBatchSize:       1,
		AssetGCMaxAttempts:     1,
		AssetMaxUploadBytes:    1024,
	}

	if err := cfg.ValidateForServer(); err == nil {
		t.Fatalf("ValidateForServer() error = nil, want non-nil")
	}
}

func TestValidateForServerAcceptsProductionConfig(t *testing.T) {
	cfg := Config{
		PostgresDSN:               testPostgresDSN,
		AppEnv:                    "production",
		JWTSecret:                 testJWTSecret,
		TurnstileSecret:           testTurnstileSecret,
		AdminBridgeSecret:         testBridgeSecret,
		ProtectedEmail:            "admin@example.com",
		ProtectedEmailTokenSecret: testProtectedSecret,
		ProtectedEmailTokenTTL:    30 * time.Minute,
		AccessTokenTTL:            time.Hour,
		RefreshTokenTTL:           time.Hour,
		CORSAllowedOrigins:        []string{"https://example.com"},
		AssetGCInterval:           time.Minute,
		AssetGCBatchSize:          1,
		AssetGCMaxAttempts:        1,
		AssetMaxUploadBytes:       1024,
	}

	if err := cfg.ValidateForServer(); err != nil {
		t.Fatalf("ValidateForServer() error = %v, want nil", err)
	}
}
