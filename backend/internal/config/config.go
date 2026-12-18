// Package config reads Orbit's runtime configuration from the environment.
package config

import (
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	HTTPAddr     string
	DatabaseURL  string
	StaticDir    string // optional: serve the built web UI from here
	PublicURL    string // base URL shown in integration snippets
	CookieSecure bool
	AllowSignup  bool
	LogLevel     slog.Level
	SessionTTL   time.Duration

	MaxEventBytes int64 // request body limit for POST /events
	MaxBatchBytes int64 // request body limit for POST /events/batch
	MaxBatchSize  int   // max events in one batch

	IngestRatePerSec float64 // per-credential sustained rate
	IngestBurst      int     // per-credential burst
}

func Load() (Config, error) {
	c := Config{
		HTTPAddr:         env("ORBIT_HTTP_ADDR", ":8080"),
		DatabaseURL:      env("ORBIT_DATABASE_URL", "postgres://orbit:orbit@localhost:5432/orbit?sslmode=disable"),
		StaticDir:        env("ORBIT_STATIC_DIR", ""),
		PublicURL:        strings.TrimRight(env("ORBIT_PUBLIC_URL", "http://localhost:8080"), "/"),
		CookieSecure:     envBool("ORBIT_COOKIE_SECURE", false),
		AllowSignup:      envBool("ORBIT_ALLOW_SIGNUP", true),
		SessionTTL:       envDuration("ORBIT_SESSION_TTL", 7*24*time.Hour),
		MaxEventBytes:    int64(envInt("ORBIT_MAX_EVENT_BYTES", 256<<10)),
		MaxBatchBytes:    int64(envInt("ORBIT_MAX_BATCH_BYTES", 4<<20)),
		MaxBatchSize:     envInt("ORBIT_MAX_BATCH_SIZE", 100),
		IngestRatePerSec: float64(envInt("ORBIT_INGEST_RATE_PER_SEC", 50)),
		IngestBurst:      envInt("ORBIT_INGEST_BURST", 200),
	}
	switch strings.ToLower(env("ORBIT_LOG_LEVEL", "info")) {
	case "debug":
		c.LogLevel = slog.LevelDebug
	case "warn":
		c.LogLevel = slog.LevelWarn
	case "error":
		c.LogLevel = slog.LevelError
	default:
		c.LogLevel = slog.LevelInfo
	}
	if c.DatabaseURL == "" {
		return c, fmt.Errorf("ORBIT_DATABASE_URL is required")
	}
	return c, nil
}

func env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func envBool(key string, def bool) bool {
	v, err := strconv.ParseBool(env(key, ""))
	if err != nil {
		return def
	}
	return v
}

func envInt(key string, def int) int {
	v, err := strconv.Atoi(env(key, ""))
	if err != nil {
		return def
	}
	return v
}

func envDuration(key string, def time.Duration) time.Duration {
	v, err := time.ParseDuration(env(key, ""))
	if err != nil {
		return def
	}
	return v
}
