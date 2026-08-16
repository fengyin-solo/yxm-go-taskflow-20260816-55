package logger

import (
	"bytes"
	"strings"
	"testing"
)

func TestParseLevel(t *testing.T) {
	cases := []struct {
		input string
		want  Level
	}{
		{"debug", LevelDebug},
		{"INFO", LevelInfo},
		{"warn", LevelWarn},
		{"warning", LevelWarn},
		{"error", LevelError},
		{"bogus", LevelInfo},
		{"", LevelInfo},
	}
	for _, c := range cases {
		if got := ParseLevel(c.input); got != c.want {
			t.Errorf("ParseLevel(%q) = %v, want %v", c.input, got, c.want)
		}
	}
}

func TestLevelString(t *testing.T) {
	if LevelInfo.String() != "INFO" {
		t.Errorf("LevelInfo.String() = %q", LevelInfo.String())
	}
	if Level(99).String() != "UNKNOWN" {
		t.Errorf("Level(99).String() = %q", Level(99).String())
	}
}

func TestLoggerFiltersByLevel(t *testing.T) {
	var buf bytes.Buffer
	log := New(&buf, LevelWarn)

	log.Debug("debug message")
	log.Info("info message")
	log.Warn("warn message")
	log.Error("error message")

	out := buf.String()
	if strings.Contains(out, "debug message") {
		t.Error("debug should be filtered at warn level")
	}
	if strings.Contains(out, "info message") {
		t.Error("info should be filtered at warn level")
	}
	if !strings.Contains(out, "warn message") {
		t.Error("warn should be emitted")
	}
	if !strings.Contains(out, "error message") {
		t.Error("error should be emitted")
	}
}

func TestLoggerWithFields(t *testing.T) {
	var buf bytes.Buffer
	log := New(&buf, LevelInfo).With("component", "test")
	log.Info("hello", "extra", "value")

	out := buf.String()
	if !strings.Contains(out, "component=test") {
		t.Errorf("missing parent field: %q", out)
	}
	if !strings.Contains(out, "extra=value") {
		t.Errorf("missing call field: %q", out)
	}
	if !strings.Contains(out, "INFO") {
		t.Errorf("missing level: %q", out)
	}
}

func TestLoggerWithDoesNotMutateParent(t *testing.T) {
	var buf bytes.Buffer
	parent := New(&buf, LevelInfo)
	child := parent.With("child", "yes")

	parent.Info("parent line")
	if strings.Contains(buf.String(), "child=yes") {
		t.Error("parent should not inherit child fields")
	}

	buf.Reset()
	child.Info("child line")
	if !strings.Contains(buf.String(), "child=yes") {
		t.Error("child should carry its own fields")
	}
}

func TestLoggerQuotesSpaces(t *testing.T) {
	var buf bytes.Buffer
	log := New(&buf, LevelInfo)
	log.Info("msg", "key", "has space")

	out := buf.String()
	if !strings.Contains(out, `key="has space"`) {
		t.Errorf("value with space should be quoted: %q", out)
	}
}

func TestLoggerSetLevel(t *testing.T) {
	var buf bytes.Buffer
	log := New(&buf, LevelError)
	log.Info("suppressed")
	if buf.Len() != 0 {
		t.Error("info should be suppressed at error level")
	}
	log.SetLevel(LevelInfo)
	log.Info("now visible")
	if !strings.Contains(buf.String(), "now visible") {
		t.Error("info should be visible after SetLevel")
	}
}
