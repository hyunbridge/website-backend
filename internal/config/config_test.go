package config

import (
	"testing"
	"time"
)

func TestValidateForServerRequiresPostgresDSN(t *testing.T) {
	cfg := Config{}

	if err := cfg.ValidateForServer(); err == nil {
		t.Fatalf("ValidateForServer() error = nil, want non-nil")
	}
}

func TestValidateForServerRejectsPlaceholderSecretsInProduction(t *testing.T) {
	cfg := Config{
		PostgresDSN:       "postgres://user:pass@localhost:5432/db",
		AppEnv:            "production",
		JWTSecret:         "change-me",
		AdminBridgeSecret: "change-me",
	}

	if err := cfg.ValidateForServer(); err == nil {
		t.Fatalf("ValidateForServer() error = nil, want non-nil")
	}
}

func TestValidateForServerRejectsWildcardCorsInProduction(t *testing.T) {
	cfg := Config{
		PostgresDSN:        "postgres://user:pass@localhost:5432/db",
		AppEnv:             "production",
		JWTSecret:          "super-secret",
		AdminBridgeSecret:  "another-secret",
		CORSAllowedOrigins: []string{"*"},
		AssetGCInterval:    time.Minute,
		AssetGCBatchSize:   1,
		AssetGCMaxAttempts: 1,
	}

	if err := cfg.ValidateForServer(); err == nil {
		t.Fatalf("ValidateForServer() error = nil, want non-nil")
	}
}

func TestValidateForServerAcceptsProductionConfig(t *testing.T) {
	cfg := Config{
		PostgresDSN:        "postgres://user:pass@localhost:5432/db",
		AppEnv:             "production",
		JWTSecret:          "super-secret",
		AdminBridgeSecret:  "bridge-secret",
		CORSAllowedOrigins: []string{"https://example.com"},
		AssetGCInterval:    time.Minute,
		AssetGCBatchSize:   1,
		AssetGCMaxAttempts: 1,
	}

	if err := cfg.ValidateForServer(); err != nil {
		t.Fatalf("ValidateForServer() error = %v, want nil", err)
	}
}
