package config

import (
	"os"
	"testing"
)

func TestDefaultIsValid(t *testing.T) {
	cfg := Default()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Default config should be valid: %v", err)
	}
	if cfg.Addr != ":8080" {
		t.Errorf("default Addr = %q", cfg.Addr)
	}
	if cfg.MaxBodyBytes != 1<<20 {
		t.Errorf("default MaxBodyBytes = %d", cfg.MaxBodyBytes)
	}
}

func TestLoadDefaults(t *testing.T) {
	clearEnv(t)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load with defaults: %v", err)
	}
	if cfg.Addr != ":8080" {
		t.Errorf("Addr = %q", cfg.Addr)
	}
	if cfg.AuthEnabled() {
		t.Error("auth should be disabled by default")
	}
	if !cfg.PersistenceEnabled() {
		t.Error("persistence should be enabled by default")
	}
}

func TestLoadOverrides(t *testing.T) {
	clearEnv(t)
	t.Setenv("TASKFLOW_ADDR", ":9090")
	t.Setenv("TASKFLOW_AUTH_TOKEN", "secret")
	t.Setenv("TASKFLOW_RATE_LIMIT", "42")
	t.Setenv("TASKFLOW_LOG_LEVEL", "debug")
	t.Setenv("TASKFLOW_DATA_FILE", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Addr != ":9090" {
		t.Errorf("Addr = %q", cfg.Addr)
	}
	if !cfg.AuthEnabled() {
		t.Error("auth should be enabled when token set")
	}
	if cfg.RateLimit != 42 {
		t.Errorf("RateLimit = %d", cfg.RateLimit)
	}
	if cfg.LogLevel != "debug" {
		t.Errorf("LogLevel = %q", cfg.LogLevel)
	}
	if cfg.PersistenceEnabled() {
		t.Error("persistence should be disabled with empty data file")
	}
}

func TestLoadInvalidDuration(t *testing.T) {
	clearEnv(t)
	t.Setenv("TASKFLOW_SAVE_INTERVAL", "not-a-duration")
	if _, err := Load(); err == nil {
		t.Error("expected error for bad duration")
	}
}

func TestLoadInvalidInt(t *testing.T) {
	clearEnv(t)
	t.Setenv("TASKFLOW_RATE_LIMIT", "abc")
	if _, err := Load(); err == nil {
		t.Error("expected error for bad rate limit")
	}
}

func TestValidateRejectsBadValues(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Config)
	}{
		{"empty addr", func(c *Config) { c.Addr = "" }},
		{"zero save interval", func(c *Config) { c.SaveInterval = 0 }},
		{"negative rate limit", func(c *Config) { c.RateLimit = -1 }},
		{"zero max body", func(c *Config) { c.MaxBodyBytes = 0 }},
		{"bad log level", func(c *Config) { c.LogLevel = "verbose" }},
	}
	for _, c := range cases {
		cfg := Default()
		c.mutate(&cfg)
		if err := cfg.Validate(); err == nil {
			t.Errorf("%s: expected validation error", c.name)
		}
	}
}

func TestValidateAcceptsLogLevels(t *testing.T) {
	for _, level := range []string{"debug", "info", "warn", "error"} {
		cfg := Default()
		cfg.LogLevel = level
		if err := cfg.Validate(); err != nil {
			t.Errorf("level %q should be valid: %v", level, err)
		}
	}
}

// clearEnv removes every TASKFLOW_ variable so tests are hermetic.
func clearEnv(t *testing.T) {
	t.Helper()
	for _, kv := range os.Environ() {
		if len(kv) > 9 && kv[:9] == "TASKFLOW_" {
			key := kv
			for i := 0; i < len(kv); i++ {
				if kv[i] == '=' {
					key = kv[:i]
					break
				}
			}
			t.Setenv(key, "")
			os.Unsetenv(key)
		}
	}
}
