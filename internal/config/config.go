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

type Config struct {
	AppEnv                      string
	HTTPAddr                    string
	LogLevel                    slog.Level
	PostgresDSN                 string
	PostgresSchema              string
	JWTIssuer                   string
	JWTAudience                 string
	JWTSecret                   string
	AccessTokenTTL              time.Duration
	S3Bucket                    string
	S3Region                    string
	S3Endpoint                  string
	S3AccessKey                 string
	S3SecretKey                 string
	S3PublicBaseURL             string
	GotenbergURL                string
	GotenbergUsername           string
	GotenbergPassword           string
	PublicSiteURL               string
	CVSourceURL                 string
	NotionCVPageID              string
	ProtectedEmail              string
	ProtectedEmailTokenSecret   string
	ProtectedEmailTokenIssuer   string
	ProtectedEmailTokenAudience string
	ProtectedEmailTokenTTL      time.Duration
	TurnstileSecret             string
	AssetGCSecret               string
	AssetGCInterval             time.Duration
	AssetGCBatchSize            int
	AssetGCMaxAttempts          int
	AdminBridgeSecret           string
	CORSAllowedOrigins          []string
}

func Load() Config {
	loadEnv()

	return Config{
		AppEnv:                      getEnv("APP_ENV", "development"),
		HTTPAddr:                    getEnv("HTTP_ADDR", ":8080"),
		LogLevel:                    parseLogLevel(getEnv("LOG_LEVEL", "info")),
		PostgresDSN:                 getEnv("POSTGRES_DSN", ""),
		PostgresSchema:              getEnv("POSTGRES_SCHEMA", "app"),
		JWTIssuer:                   getEnv("JWT_ISSUER", "website-api"),
		JWTAudience:                 getEnv("JWT_AUDIENCE", "website-admin"),
		JWTSecret:                   getEnv("JWT_SECRET", ""),
		AccessTokenTTL:              getDurationEnv("ACCESS_TOKEN_TTL", 12*time.Hour),
		S3Bucket:                    getEnv("S3_BUCKET", ""),
		S3Region:                    getEnv("S3_REGION", "auto"),
		S3Endpoint:                  getEnv("S3_ENDPOINT", ""),
		S3AccessKey:                 getEnv("S3_ACCESS_KEY", ""),
		S3SecretKey:                 getEnv("S3_SECRET_KEY", ""),
		S3PublicBaseURL:             getEnv("S3_PUBLIC_BASE_URL", ""),
		GotenbergURL:                getEnv("GOTENBERG_URL", ""),
		GotenbergUsername:           getEnv("GOTENBERG_USERNAME", ""),
		GotenbergPassword:           getEnv("GOTENBERG_PASSWORD", ""),
		PublicSiteURL:               getEnv("PUBLIC_SITE_URL", ""),
		CVSourceURL:                 getEnv("CV_SOURCE_URL", ""),
		NotionCVPageID:              getEnv("NOTION_CV_PAGE_ID", ""),
		ProtectedEmail:              getEnv("PROTECTED_EMAIL", ""),
		ProtectedEmailTokenSecret:   getEnv("PROTECTED_EMAIL_TOKEN_SECRET", ""),
		ProtectedEmailTokenIssuer:   getEnv("PROTECTED_EMAIL_TOKEN_ISSUER", "website-protected-email"),
		ProtectedEmailTokenAudience: getEnv("PROTECTED_EMAIL_TOKEN_AUDIENCE", "protected-email"),
		ProtectedEmailTokenTTL:      getDurationEnv("PROTECTED_EMAIL_TOKEN_TTL", 30*time.Minute),
		TurnstileSecret:             getEnv("TURNSTILE_SECRET", ""),
		AssetGCSecret:               getEnv("ASSET_GC_SECRET", ""),
		AssetGCInterval:             getDurationEnv("ASSET_GC_INTERVAL", 1*time.Minute),
		AssetGCBatchSize:            getIntEnv("ASSET_GC_BATCH_SIZE", 50),
		AssetGCMaxAttempts:          getIntEnv("ASSET_GC_MAX_ATTEMPTS", 20),
		AdminBridgeSecret:           getEnv("ADMIN_BRIDGE_SECRET", ""),
		CORSAllowedOrigins:          getCSVEnv("CORS_ALLOWED_ORIGINS", []string{"http://localhost:3000", "http://localhost:3001", "http://localhost:4173", "http://localhost:4321"}),
	}
}

func (cfg Config) ValidateForServer() error {
	if strings.TrimSpace(cfg.PostgresDSN) == "" {
		return fmt.Errorf("POSTGRES_DSN is required")
	}
	if strings.EqualFold(strings.TrimSpace(cfg.AppEnv), "production") {
		if err := validateRequiredSecret("JWT_SECRET", cfg.JWTSecret, "change-me"); err != nil {
			return err
		}
		if cfg.AdminBridgeSecret != "" {
			if err := validateRequiredSecret("ADMIN_BRIDGE_SECRET", cfg.AdminBridgeSecret, "change-me"); err != nil {
				return err
			}
		}
		if cfg.ProtectedEmail != "" {
			if err := validateRequiredSecret("PROTECTED_EMAIL_TOKEN_SECRET", cfg.ProtectedEmailTokenSecret, "change-me-protected-email"); err != nil {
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
	if err := validateCORSOrigins(cfg.CORSAllowedOrigins, strings.EqualFold(strings.TrimSpace(cfg.AppEnv), "production")); err != nil {
		return err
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

func validateRequiredSecret(key, value string, placeholders ...string) error {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return fmt.Errorf("%s is required in production", key)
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
	for _, origin := range origins {
		trimmed := strings.TrimSpace(origin)
		if trimmed == "" {
			continue
		}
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
		if strings.TrimSpace(parsed.Host) == "" {
			return fmt.Errorf("invalid CORS origin host: %q", origin)
		}
	}
	return nil
}
