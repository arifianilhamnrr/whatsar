package config

import (
	"os"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

type Config struct {
	Host                 string
	Port                 int
	DBPath               string
	APIKey               string
	AdminPassword        string
	MaxSessions          int
	LogLevel             string
	PublicURL            string
	RateLimitPerMin      int
	LoginRateLimitPerMin int
	AllowPrivateURLs     bool
	MediaMaxMB           int
	MediaRetentionDays   int
}

func Load() (*Config, error) {
	envFile := os.Getenv("WHATSAR_ENV_FILE")
	if envFile == "" {
		envFile = ".env"
	}
	_ = godotenv.Load(envFile)

	return &Config{
		Host:                 envOr("WHATSAR_HOST", "127.0.0.1"),
		Port:                 envInt("WHATSAR_PORT", 8080),
		DBPath:               envOr("WHATSAR_DB_PATH", "./data/whatsar.db"),
		APIKey:               envOr("WHATSAR_API_KEY", "dev-api-key"),
		AdminPassword:        envOr("WHATSAR_ADMIN_PASSWORD", "admin"),
		MaxSessions:          envInt("WHATSAR_MAX_SESSIONS", 5),
		LogLevel:             envOr("WHATSAR_LOG_LEVEL", "info"),
		PublicURL:            envOr("WHATSAR_PUBLIC_URL", ""),
		RateLimitPerMin:      envInt("WHATSAR_RATE_LIMIT", 60),
		LoginRateLimitPerMin: envInt("WHATSAR_LOGIN_RATE_LIMIT", 10),
		AllowPrivateURLs:     envBool("WHATSAR_ALLOW_PRIVATE_URLS", false),
		MediaMaxMB:           envInt("WHATSAR_MEDIA_MAX_MB", 25),
		MediaRetentionDays:   envInt("WHATSAR_MEDIA_RETENTION_DAYS", 30),
	}, nil
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}

func envBool(key string, fallback bool) bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	switch v {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}