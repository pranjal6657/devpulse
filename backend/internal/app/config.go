
package app

import (
	"os"
	"strconv"
	"strings"
)

// Config holds every setting. All of it comes from environment variables.
type Config struct {
	Port            string
	DatabaseURL     string
	AdminUsername   string
	AdminEmail      string
	AdminPassword   string
	PublicURL       string
	SMTPHost        string
	SMTPPort        string
	SMTPUsername    string
	SMTPPassword    string
	SMTPFrom        string
	IngestKey       string
	CookieSecure    bool
	SessionHours    int
	WebhookURL      string
	SeedDemo        bool
	AllowPrivate    bool
	SlowMS          int
	RetentionDays   int
	RateLimit       int
	AIProvider      string
	AIBaseURL       string
	AIModel         string
	AIKey           string
	MetricsUsername string
	MetricsPassword string
}

func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func envInt(k string, d int) int {
	if n, err := strconv.Atoi(os.Getenv(k)); err == nil && n > 0 {
		return n
	}
	return d
}

func LoadConfig() Config {
	return Config{
		Port:            env("PORT", "8080"),
		DatabaseURL:     env("DATABASE_URL", "postgres://devpulse:devpulse@localhost:5432/devpulse"),
		AdminUsername:   strings.ToLower(strings.TrimSpace(env("ADMIN_USERNAME", "admin"))),
		AdminEmail:      strings.ToLower(strings.TrimSpace(os.Getenv("ADMIN_EMAIL"))),
		AdminPassword:   os.Getenv("ADMIN_PASSWORD"),
		PublicURL:       strings.TrimRight(env("PUBLIC_URL", "http://localhost"), "/"),
		SMTPHost:        strings.TrimSpace(os.Getenv("SMTP_HOST")),
		SMTPPort:        env("SMTP_PORT", "587"),
		SMTPUsername:    os.Getenv("SMTP_USERNAME"),
		SMTPPassword:    os.Getenv("SMTP_PASSWORD"),
		SMTPFrom:        strings.TrimSpace(os.Getenv("SMTP_FROM")),
		IngestKey:       os.Getenv("INGEST_KEY"),
		CookieSecure:    env("COOKIE_SECURE", "false") == "true",
		SessionHours:    envInt("SESSION_HOURS", 12),
		WebhookURL:      os.Getenv("WEBHOOK_URL"),
		SeedDemo:        env("SEED_DEMO", "true") == "true",
		AllowPrivate:    env("ALLOW_PRIVATE_TARGETS", "true") == "true",
		SlowMS:          envInt("SLOW_MS", 1500),
		RetentionDays:   envInt("RETENTION_DAYS", 7),
		RateLimit:       envInt("RATE_LIMIT", 300),
		AIProvider:      env("AI_PROVIDER", "rules"),
		AIBaseURL:       os.Getenv("AI_BASE_URL"),
		AIModel:         os.Getenv("AI_MODEL"),
		AIKey:           os.Getenv("AI_API_KEY"),
		MetricsUsername: os.Getenv("METRICS_USERNAME"),
		MetricsPassword: os.Getenv("METRICS_PASSWORD"),
	}
}
