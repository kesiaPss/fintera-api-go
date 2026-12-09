package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds all application configuration
type Config struct {
	// Server
	Port        string
	Environment string

	// Database
	DatabaseURL string

	// JWT
	JWTSecret          string
	JWTExpirationHours int

	// Storage
	StoragePath string

	// IdentityDocumentsRequired enforces that a contract is created only when
	// the applicant has a DNI and an RTN on file. It is off during the
	// rollout, while the two frontends are still being deployed.
	IdentityDocumentsRequired bool

	// IdentityDocumentsRequiredSet reports whether IDENTITY_DOCUMENTS_REQUIRED
	// was explicitly configured. When it was, the flag overrides the
	// per-document settings for the DNI and the RTN.
	IdentityDocumentsRequiredSet bool

	// Request limits
	// MaxJSONBodyBytes caps the JSON request bodies accepted by the API.
	// Multipart uploads are exempt; they enforce their own per-endpoint size
	// limits in the handlers.
	MaxJSONBodyBytes int64

	// Background Workers
	WorkerCount int
	// JobTimeout bounds each background job. A job still running at the
	// deadline is cancelled through its context and counted as failed.
	JobTimeout time.Duration
	// AsyncQueueSize bounds the pending fire-and-forget jobs. When the queue is
	// full, new jobs are dropped with a warning instead of spawning unbounded
	// goroutines.
	AsyncQueueSize int

	// CORS
	AllowedOrigins []string

	// TrustedProxies lists the proxy CIDRs/addresses in front of the API
	// (comma-separated TRUSTED_PROXIES). Gin derives ClientIP() from
	// X-Forwarded-For only for peers in this list; when empty, the TCP peer is
	// the client identity, so per-IP rate limits cannot be spoofed by forged
	// headers. Deployments behind a proxy (e.g. Railway) must set it, or every
	// client shares the proxy's bucket.
	TrustedProxies []string

	// General
	AppURL    string
	PortalURL string

	// Email (Resend)
	ResendAPIKey             string
	FromEmail                string
	EmailOverrideTo          string
	EnableEmailNotifications bool

	// Rollbar
	RollbarToken       string
	RollbarEnvironment string
	RollbarCodeVersion string
	RollbarServerRoot  string

	// Default Login (Development only)
	DefaultEmail    string
	DefaultPassword string
}

// Load reads configuration from environment variables
func Load() (*Config, error) {
	environment := getEnv("ENVIRONMENT", "development")

	cfg := &Config{
		Port:                      getEnv("PORT", "8080"),
		Environment:               environment,
		DatabaseURL:               getEnv("DATABASE_URL", ""),
		JWTSecret:                 getEnv("JWT_SECRET", ""),
		JWTExpirationHours:        getEnvAsInt("JWT_EXPIRATION_HOURS", 24),
		StoragePath:               getEnv("STORAGE_PATH", "./storage"),
		IdentityDocumentsRequired: getEnvAsBool("IDENTITY_DOCUMENTS_REQUIRED", false),
		// The flag only overrides the per-document settings when it is
		// explicitly configured; an unset variable leaves the settings in charge.
		IdentityDocumentsRequiredSet: getEnv("IDENTITY_DOCUMENTS_REQUIRED", "") != "",
		MaxJSONBodyBytes:             getEnvAsInt64("MAX_JSON_BODY_BYTES", 2097152), // 2 MiB
		WorkerCount:                  getEnvAsInt("WORKER_COUNT", 5),
		JobTimeout:                   getEnvAsDuration("JOB_TIMEOUT", 15*time.Minute),
		AsyncQueueSize:               getEnvAsInt("ASYNC_QUEUE_SIZE", 200),
		AllowedOrigins:               getEnvAsSlice("ALLOWED_ORIGINS", []string{"*"}),
		TrustedProxies:               getEnvAsList("TRUSTED_PROXIES"),
		AppURL:                       getEnv("APP_URL", "https://fintera.securexapp.com"),
		PortalURL:                    getEnv("PORTAL_URL", "https://portal.fintera.app"),
		ResendAPIKey:                 getEnv("RESEND_API_KEY", ""),
		FromEmail:                    getEnv("FROM_EMAIL", "noreply@fintera.app"),
		EmailOverrideTo:              getEnv("EMAIL_OVERRIDE_TO", ""),
		EnableEmailNotifications:     getEnvAsBool("ENABLE_EMAIL_NOTIFICATIONS", false),
		RollbarToken:                 getEnv("ROLLBAR_TOKEN", ""),
		RollbarEnvironment:           getEnv("ROLLBAR_ENVIRONMENT", environment),
		RollbarCodeVersion:           getEnv("ROLLBAR_CODE_VERSION", ""),
		RollbarServerRoot:            getEnv("ROLLBAR_SERVER_ROOT", "github.com/sjperalta/fintera-api"),
		DefaultEmail:                 getEnv("DEFAULT_EMAIL", ""),
		DefaultPassword:              getEnv("DEFAULT_PASSWORD", ""),
	}

	// Validate required configuration
	if cfg.DatabaseURL == "" {
		return nil, fmt.Errorf("DATABASE_URL is required")
	}

	if cfg.JWTSecret == "" && cfg.Environment == "production" {
		return nil, fmt.Errorf("JWT_SECRET is required in production")
	}

	// Set default JWT secret for development
	if cfg.JWTSecret == "" {
		cfg.JWTSecret = "dev-secret-change-in-production"
	}

	// A zero or negative duration would disable the job deadline; keep the
	// documented default instead. The queue needs room for at least one job.
	if cfg.JobTimeout <= 0 {
		cfg.JobTimeout = 15 * time.Minute
	}
	if cfg.AsyncQueueSize <= 0 {
		cfg.AsyncQueueSize = 200
	}

	return cfg, nil
}

// getEnv reads an environment variable or returns a default value
func getEnv(key, defaultValue string) string {
	if value, exists := os.LookupEnv(key); exists {
		return value
	}
	return defaultValue
}

// getEnvAsInt reads an environment variable as integer
func getEnvAsInt(key string, defaultValue int) int {
	valueStr := getEnv(key, "")
	if valueStr == "" {
		return defaultValue
	}
	value, err := strconv.Atoi(valueStr)
	if err != nil {
		return defaultValue
	}
	return value
}

// getEnvAsInt64 reads an environment variable as a 64-bit integer
func getEnvAsInt64(key string, defaultValue int64) int64 {
	valueStr := getEnv(key, "")
	if valueStr == "" {
		return defaultValue
	}
	value, err := strconv.ParseInt(valueStr, 10, 64)
	if err != nil {
		return defaultValue
	}
	return value
}

// getEnvAsBool reads an environment variable as boolean
func getEnvAsBool(key string, defaultValue bool) bool {
	valueStr := getEnv(key, "")
	if valueStr == "" {
		return defaultValue
	}
	value, err := strconv.ParseBool(valueStr)
	if err != nil {
		return defaultValue
	}
	return value
}

// getEnvAsDuration reads an environment variable as a Go duration string
// (for example "15m", "30s"). Unset or invalid values keep the default.
func getEnvAsDuration(key string, defaultValue time.Duration) time.Duration {
	valueStr := getEnv(key, "")
	if valueStr == "" {
		return defaultValue
	}
	value, err := time.ParseDuration(valueStr)
	if err != nil {
		return defaultValue
	}
	return value
}

// getEnvAsSlice reads an environment variable as comma-separated slice
func getEnvAsSlice(key string, defaultValue []string) []string {
	valueStr := getEnv(key, "")
	if valueStr == "" {
		return defaultValue
	}
	return strings.Split(valueStr, ",")
}

// getEnvAsList reads an environment variable as a comma-separated list,
// trimming each entry and dropping empty ones. An unset or empty variable
// yields nil.
func getEnvAsList(key string) []string {
	valueStr := getEnv(key, "")
	if valueStr == "" {
		return nil
	}
	parts := strings.Split(valueStr, ",")
	list := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			list = append(list, trimmed)
		}
	}
	if len(list) == 0 {
		return nil
	}
	return list
}
