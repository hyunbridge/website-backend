// Package config loads and validates environment-based configuration for the
// website backend, covering HTTP, PostgreSQL, JWT, object storage, and CORS
// settings.
package config

import (
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

const (
	minProductionSecretLength = 32
	minTurnstileSecretLength  = 16
)

type Config struct {
	AppEnv                      string
	HTTPAddr                    string
	HTTPBodyLimit               string
	LogLevel                    slog.Level
	PostgresDSN                 string
	PostgresSchema              string
	PostgresAutoMigrate         bool
	PostgresMaxOpenConns        int
	PostgresMaxIdleConns        int
	PostgresConnMaxLifetime     time.Duration
	JWTIssuer                   string
	JWTAudience                 string
	JWTSecret                   string
	AccessTokenTTL              time.Duration
	RefreshTokenTTL             time.Duration
	S3Bucket                    string
	S3Region                    string
	S3Endpoint                  string
	S3AccessKey                 string
	S3SecretKey                 string
	S3PublicBaseURL             string
	NotionCVPageID              string
	ProtectedEmail              string
	ProtectedEmailTokenSecret   string
	ProtectedEmailTokenIssuer   string
	ProtectedEmailTokenAudience string
	ProtectedEmailTokenTTL      time.Duration
	TurnstileSecret             string
	AssetGCInterval             time.Duration
	AssetGCBatchSize            int
	AssetGCMaxAttempts          int
	AssetMaxUploadBytes         int64
	AdminBridgeSecret           string
	CORSAllowedOrigins          []string
}

func Load() Config {
	loadEnv()
	appEnv := getEnv("APP_ENV", "development")
	autoMigrateDefault := !strings.EqualFold(strings.TrimSpace(appEnv), "production")
	// Note: we intentionally keep strings.EqualFold here because cfg is not
	// constructed yet; the IsProduction() method is available after return.

	return Config{
		AppEnv:                      appEnv,
		HTTPAddr:                    getEnv("HTTP_ADDR", ":8080"),
		HTTPBodyLimit:               getEnv("HTTP_BODY_LIMIT", "4M"),
		LogLevel:                    parseLogLevel(getEnv("LOG_LEVEL", "info")),
		PostgresDSN:                 getEnv("POSTGRES_DSN", ""),
		PostgresSchema:              getEnv("POSTGRES_SCHEMA", "app"),
		PostgresAutoMigrate:         getBoolEnv("POSTGRES_AUTO_MIGRATE", autoMigrateDefault),
		PostgresMaxOpenConns:        getIntEnv("POSTGRES_MAX_OPEN_CONNS", 10),
		PostgresMaxIdleConns:        getIntEnv("POSTGRES_MAX_IDLE_CONNS", 5),
		PostgresConnMaxLifetime:     getDurationEnv("POSTGRES_CONN_MAX_LIFETIME", 30*time.Minute),
		JWTIssuer:                   getEnv("JWT_ISSUER", "website-api"),
		JWTAudience:                 getEnv("JWT_AUDIENCE", "website-admin"),
		JWTSecret:                   getEnv("JWT_SECRET", ""),
		AccessTokenTTL:              getDurationEnv("ACCESS_TOKEN_TTL", 12*time.Hour),
		RefreshTokenTTL:             getDurationEnv("REFRESH_TOKEN_TTL", 7*24*time.Hour),
		S3Bucket:                    getEnv("S3_BUCKET", ""),
		S3Region:                    getEnv("S3_REGION", "auto"),
		S3Endpoint:                  getEnv("S3_ENDPOINT", ""),
		S3AccessKey:                 getEnv("S3_ACCESS_KEY", ""),
		S3SecretKey:                 getEnv("S3_SECRET_KEY", ""),
		S3PublicBaseURL:             getEnv("S3_PUBLIC_BASE_URL", ""),
		NotionCVPageID:              getEnv("NOTION_CV_PAGE_ID", ""),
		ProtectedEmail:              getEnv("PROTECTED_EMAIL", ""),
		ProtectedEmailTokenSecret:   getEnv("PROTECTED_EMAIL_TOKEN_SECRET", ""),
		ProtectedEmailTokenIssuer:   getEnv("PROTECTED_EMAIL_TOKEN_ISSUER", "website-protected-email"),
		ProtectedEmailTokenAudience: getEnv("PROTECTED_EMAIL_TOKEN_AUDIENCE", "protected-email"),
		ProtectedEmailTokenTTL:      getDurationEnv("PROTECTED_EMAIL_TOKEN_TTL", 30*time.Minute),
		TurnstileSecret:             getEnv("TURNSTILE_SECRET", ""),
		AssetGCInterval:             getDurationEnv("ASSET_GC_INTERVAL", 1*time.Minute),
		AssetGCBatchSize:            getIntEnv("ASSET_GC_BATCH_SIZE", 50),
		AssetGCMaxAttempts:          getIntEnv("ASSET_GC_MAX_ATTEMPTS", 20),
		AssetMaxUploadBytes:         getInt64Env("ASSET_MAX_UPLOAD_BYTES", 10*1024*1024),
		AdminBridgeSecret:           getEnv("ADMIN_BRIDGE_SECRET", ""),
		CORSAllowedOrigins:          getCSVEnv("CORS_ALLOWED_ORIGINS", []string{"http://localhost:3000", "http://localhost:3001", "http://localhost:4173", "http://localhost:4321"}),
	}
}

// IsProduction reports whether the application is running in production mode.
func (cfg Config) IsProduction() bool {
	return strings.EqualFold(strings.TrimSpace(cfg.AppEnv), "production")
}

func (cfg Config) ValidateForServer() error {
	if strings.TrimSpace(cfg.PostgresDSN) == "" {
		return fmt.Errorf("POSTGRES_DSN is required")
	}
	if cfg.PostgresMaxOpenConns < 0 {
		return fmt.Errorf("POSTGRES_MAX_OPEN_CONNS must be greater than or equal to 0")
	}
	if cfg.PostgresMaxIdleConns < 0 {
		return fmt.Errorf("POSTGRES_MAX_IDLE_CONNS must be greater than or equal to 0")
	}
	if cfg.PostgresMaxOpenConns > 0 && cfg.PostgresMaxIdleConns > cfg.PostgresMaxOpenConns {
		return fmt.Errorf("POSTGRES_MAX_IDLE_CONNS must be less than or equal to POSTGRES_MAX_OPEN_CONNS")
	}
	if cfg.PostgresConnMaxLifetime < 0 {
		return fmt.Errorf("POSTGRES_CONN_MAX_LIFETIME must be greater than or equal to 0")
	}
	if cfg.AccessTokenTTL <= 0 {
		return fmt.Errorf("ACCESS_TOKEN_TTL must be greater than 0")
	}
	if cfg.RefreshTokenTTL <= 0 {
		return fmt.Errorf("REFRESH_TOKEN_TTL must be greater than 0")
	}
	if cfg.ProtectedEmailTokenTTL <= 0 {
		return fmt.Errorf("PROTECTED_EMAIL_TOKEN_TTL must be greater than 0")
	}
	if strings.TrimSpace(cfg.JWTSecret) == "" {
		return fmt.Errorf("JWT_SECRET is required")
	}
	if strings.TrimSpace(cfg.ProtectedEmail) != "" && strings.TrimSpace(cfg.ProtectedEmailTokenSecret) == "" {
		return fmt.Errorf("PROTECTED_EMAIL_TOKEN_SECRET is required")
	}
	if cfg.IsProduction() {
		if err := validateRequiredSecret("JWT_SECRET", cfg.JWTSecret, minProductionSecretLength, "change-me"); err != nil {
			return err
		}
		if err := validateRequiredSecret("TURNSTILE_SECRET", cfg.TurnstileSecret, minTurnstileSecretLength, "1x0000000000000000000000000000000AA"); err != nil {
			return err
		}
		if cfg.AdminBridgeSecret != "" {
			if err := validateRequiredSecret("ADMIN_BRIDGE_SECRET", cfg.AdminBridgeSecret, minProductionSecretLength, "change-me"); err != nil {
				return err
			}
		}
		if strings.TrimSpace(cfg.ProtectedEmail) != "" {
			if err := validateRequiredSecret("PROTECTED_EMAIL_TOKEN_SECRET", cfg.ProtectedEmailTokenSecret, minProductionSecretLength, "change-me-protected-email"); err != nil {
				return err
			}
		}
	}
	if cfg.AssetGCInterval <= 0 {
		return fmt.Errorf("ASSET_GC_INTERVAL must be greater than 0")
	}
	if cfg.AssetGCBatchSize <= 0 {
		return fmt.Errorf("ASSET_GC_BATCH_SIZE must be greater than 0")
	}
	if cfg.AssetGCMaxAttempts <= 0 {
		return fmt.Errorf("ASSET_GC_MAX_ATTEMPTS must be greater than 0")
	}
	if cfg.AssetMaxUploadBytes <= 0 {
		return fmt.Errorf("ASSET_MAX_UPLOAD_BYTES must be greater than 0")
	}
	if err := validateObjectStorageConfig(cfg); err != nil {
		return err
	}
	if err := validateCORSOrigins(cfg.CORSAllowedOrigins, cfg.IsProduction()); err != nil {
		return err
	}

	return nil
}

func validateObjectStorageConfig(cfg Config) error {
	values := []string{cfg.S3Bucket, cfg.S3Endpoint, cfg.S3AccessKey, cfg.S3SecretKey}
	configuredCount := 0
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			configuredCount++
		}
	}
	if configuredCount > 0 && configuredCount < len(values) {
		return fmt.Errorf("S3_BUCKET, S3_ENDPOINT, S3_ACCESS_KEY, and S3_SECRET_KEY must be configured together")
	}
	if cfg.IsProduction() && configuredCount == len(values) && strings.TrimSpace(cfg.S3PublicBaseURL) == "" {
		return fmt.Errorf("S3_PUBLIC_BASE_URL is required when object storage is configured in production")
	}
	return nil
}

func loadEnv() {
	// Prefer workdir .env first.
	candidates := []string{".env", filepath.Join("backend", ".env")}
	for _, candidate := range candidates {
		if err := godotenv.Load(candidate); err == nil {
			return
		}
	}
}

func getEnv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}

	return fallback
}

func parseLogLevel(value string) slog.Level {
	switch value {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

func getDurationEnv(key string, fallback time.Duration) time.Duration {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}

	parsed, err := time.ParseDuration(value)
	if err != nil {
		return fallback
	}

	return parsed
}

func getCSVEnv(key string, fallback []string) []string {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}

	parts := strings.Split(value, ",")
	items := make([]string, 0, len(parts))
	for _, part := range parts {
		item := strings.TrimSpace(part)
		if item == "" {
			continue
		}
		items = append(items, item)
	}

	if len(items) == 0 {
		return fallback
	}

	return items
}

func getIntEnv(key string, fallback int) int {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func getInt64Env(key string, fallback int64) int64 {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return fallback
	}
	return parsed
}

func getBoolEnv(key string, fallback bool) bool {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func validateRequiredSecret(key, value string, minLength int, placeholders ...string) error {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return fmt.Errorf("%s is required in production", key)
	}
	if len(trimmed) < minLength {
		return fmt.Errorf("%s must be at least %d characters in production", key, minLength)
	}
	for _, placeholder := range placeholders {
		if trimmed == strings.TrimSpace(placeholder) {
			return fmt.Errorf("%s must not use the default placeholder in production", key)
		}
	}
	return nil
}

func validateCORSOrigins(origins []string, production bool) error {
	if len(origins) == 0 {
		return fmt.Errorf("CORS_ALLOWED_ORIGINS must include at least one origin")
	}
	validOrigins := 0
	for _, origin := range origins {
		trimmed := strings.TrimSpace(origin)
		if trimmed == "" {
			continue
		}
		validOrigins++
		if trimmed == "*" {
			if production {
				return fmt.Errorf("CORS_ALLOWED_ORIGINS must not contain wildcard (*) in production")
			}
			continue
		}

		parsed, err := url.Parse(trimmed)
		if err != nil || parsed == nil {
			return fmt.Errorf("invalid CORS_ALLOWED_ORIGINS entry: %q", origin)
		}
		if parsed.Scheme != "http" && parsed.Scheme != "https" {
			return fmt.Errorf("invalid CORS origin scheme for %q: must be http or https", origin)
		}
		if production && parsed.Scheme != "https" {
			return fmt.Errorf("invalid CORS origin scheme for %q: production origins must use https", origin)
		}
		if strings.TrimSpace(parsed.Host) == "" {
			return fmt.Errorf("invalid CORS origin host: %q", origin)
		}
		if parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
			return fmt.Errorf("invalid CORS origin %q: origin must not include path, query, or fragment", origin)
		}
	}
	if validOrigins == 0 {
		return fmt.Errorf("CORS_ALLOWED_ORIGINS must include at least one origin")
	}
	return nil
}
