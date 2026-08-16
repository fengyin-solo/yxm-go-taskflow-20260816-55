// Package config loads and validates runtime configuration for the taskflow
// service. Configuration is sourced from environment variables with sensible
// defaults so the binary runs out of the box, while every knob can be tuned
// for production deployments.
package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds every tunable for the service. Fields are populated once at
// startup and treated as immutable afterwards.
type Config struct {
	// Addr is the listen address, e.g. ":8080".
	Addr string

	// DataFile is the path used for JSON persistence. Empty disables
	// persistence and the store runs purely in memory.
	DataFile string

	// SaveInterval controls how often dirty state is flushed to disk.
	SaveInterval time.Duration

	// AuthToken is the shared secret required by the auth middleware. When
	// empty, authentication is disabled which is convenient for local dev.
	AuthToken string

	// RequestTimeout bounds the total time a single HTTP request may take.
	RequestTimeout time.Duration

	// ShutdownTimeout bounds graceful shutdown after SIGINT/SIGTERM.
	ShutdownTimeout time.Duration

	// RateLimit is the maximum number of requests per client per window.
	RateLimit int

	// RateWindow is the sliding window duration for the rate limiter.
	RateWindow time.Duration

	// LogLevel controls logger verbosity: debug, info, warn, error.
	LogLevel string

	// MaxBodyBytes caps request body size to protect against abuse.
	MaxBodyBytes int64
}

// Default returns a Config populated with production-safe defaults.
func Default() Config {
	return Config{
		Addr:            ":8080",
		DataFile:        "taskflow-data.json",
		SaveInterval:    30 * time.Second,
		AuthToken:       "",
		RequestTimeout:  15 * time.Second,
		ShutdownTimeout: 10 * time.Second,
		RateLimit:       120,
		RateWindow:      time.Minute,
		LogLevel:        "info",
		MaxBodyBytes:    1 << 20, // 1 MiB
	}
}

// Load builds a Config by overlaying environment variables on top of the
// defaults. It returns an error when any value fails to parse or is invalid.
func Load() (Config, error) {
	cfg := Default()

	if v := os.Getenv("TASKFLOW_ADDR"); v != "" {
		cfg.Addr = v
	}
	// TASKFLOW_DATA_FILE uses LookupEnv so an explicitly empty value can
	// disable persistence, overriding the default data file.
	if v, ok := os.LookupEnv("TASKFLOW_DATA_FILE"); ok {
		cfg.DataFile = v
	}
	if v := os.Getenv("TASKFLOW_SAVE_INTERVAL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return cfg, fmt.Errorf("parse TASKFLOW_SAVE_INTERVAL: %w", err)
		}
		cfg.SaveInterval = d
	}
	if v := os.Getenv("TASKFLOW_AUTH_TOKEN"); v != "" {
		cfg.AuthToken = v
	}
	if v := os.Getenv("TASKFLOW_REQUEST_TIMEOUT"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return cfg, fmt.Errorf("parse TASKFLOW_REQUEST_TIMEOUT: %w", err)
		}
		cfg.RequestTimeout = d
	}
	if v := os.Getenv("TASKFLOW_SHUTDOWN_TIMEOUT"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return cfg, fmt.Errorf("parse TASKFLOW_SHUTDOWN_TIMEOUT: %w", err)
		}
		cfg.ShutdownTimeout = d
	}
	if v := os.Getenv("TASKFLOW_RATE_LIMIT"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return cfg, fmt.Errorf("parse TASKFLOW_RATE_LIMIT: %w", err)
		}
		cfg.RateLimit = n
	}
	if v := os.Getenv("TASKFLOW_RATE_WINDOW"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return cfg, fmt.Errorf("parse TASKFLOW_RATE_WINDOW: %w", err)
		}
		cfg.RateWindow = d
	}
	if v := os.Getenv("TASKFLOW_LOG_LEVEL"); v != "" {
		cfg.LogLevel = v
	}
	if v := os.Getenv("TASKFLOW_MAX_BODY_BYTES"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return cfg, fmt.Errorf("parse TASKFLOW_MAX_BODY_BYTES: %w", err)
		}
		cfg.MaxBodyBytes = n
	}

	if err := cfg.Validate(); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// Validate checks the configuration for internal consistency. It is called by
// Load but exported so tests and embedding applications can re-validate.
func (c Config) Validate() error {
	if c.Addr == "" {
		return fmt.Errorf("config: addr must not be empty")
	}
	if c.SaveInterval <= 0 {
		return fmt.Errorf("config: save interval must be positive")
	}
	if c.RequestTimeout <= 0 {
		return fmt.Errorf("config: request timeout must be positive")
	}
	if c.ShutdownTimeout <= 0 {
		return fmt.Errorf("config: shutdown timeout must be positive")
	}
	if c.RateLimit < 0 {
		return fmt.Errorf("config: rate limit must not be negative")
	}
	if c.RateWindow <= 0 {
		return fmt.Errorf("config: rate window must be positive")
	}
	if c.MaxBodyBytes <= 0 {
		return fmt.Errorf("config: max body bytes must be positive")
	}
	switch strings.ToLower(c.LogLevel) {
	case "debug", "info", "warn", "error":
	default:
		return fmt.Errorf("config: unsupported log level %q", c.LogLevel)
	}
	return nil
}

// AuthEnabled reports whether the auth middleware should enforce the token.
func (c Config) AuthEnabled() bool {
	return c.AuthToken != ""
}

// PersistenceEnabled reports whether the store should flush state to disk.
func (c Config) PersistenceEnabled() bool {
	return c.DataFile != ""
}
