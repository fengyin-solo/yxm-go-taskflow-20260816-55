// Package logger provides a minimal leveled structured logger built on the
// standard library. It intentionally avoids third party dependencies while
// still offering level filtering, key/value fields and a consistent output
// format that is easy to grep in production logs.
package logger

import (
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

// Level represents log verbosity. Higher values are more severe.
type Level int

// Supported log levels.
const (
	LevelDebug Level = iota
	LevelInfo
	LevelWarn
	LevelError
)

// String returns the upper case label used in log lines.
func (l Level) String() string {
	switch l {
	case LevelDebug:
		return "DEBUG"
	case LevelInfo:
		return "INFO"
	case LevelWarn:
		return "WARN"
	case LevelError:
		return "ERROR"
	default:
		return "UNKNOWN"
	}
}

// ParseLevel converts a textual level into the enum. It is case-insensitive
// and defaults to LevelInfo when the text is not recognised.
func ParseLevel(text string) Level {
	switch strings.ToLower(strings.TrimSpace(text)) {
	case "debug":
		return LevelDebug
	case "info":
		return LevelInfo
	case "warn", "warning":
		return LevelWarn
	case "error":
		return LevelError
	default:
		return LevelInfo
	}
}

// Logger writes leveled, structured log lines to an output stream. A Logger
// is safe for concurrent use.
type Logger struct {
	mu     sync.Mutex
	out    io.Writer
	level  Level
	fields map[string]string
}

// New creates a Logger writing to out at the given minimum level.
func New(out io.Writer, level Level) *Logger {
	if out == nil {
		out = os.Stderr
	}
	return &Logger{
		out:    out,
		level:  level,
		fields: make(map[string]string),
	}
}

// Default returns a logger writing to stderr at info level.
func Default() *Logger {
	return New(os.Stderr, LevelInfo)
}

// With returns a child logger that carries the given key/value pairs in
// addition to any fields already present on the parent. The parent logger is
// not modified.
func (l *Logger) With(kv ...string) *Logger {
	child := &Logger{
		out:    l.out,
		level:  l.level,
		fields: make(map[string]string, len(l.fields)+len(kv)/2),
	}
	for k, v := range l.fields {
		child.fields[k] = v
	}
	for i := 0; i+1 < len(kv); i += 2 {
		child.fields[kv[i]] = kv[i+1]
	}
	return child
}

// SetLevel changes the minimum level that will be emitted.
func (l *Logger) SetLevel(level Level) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.level = level
}

// Debug logs at debug level.
func (l *Logger) Debug(msg string, kv ...string) { l.log(LevelDebug, msg, kv) }

// Info logs at info level.
func (l *Logger) Info(msg string, kv ...string) { l.log(LevelInfo, msg, kv) }

// Warn logs at warn level.
func (l *Logger) Warn(msg string, kv ...string) { l.log(LevelWarn, msg, kv) }

// Error logs at error level.
func (l *Logger) Error(msg string, kv ...string) { l.log(LevelError, msg, kv) }

// log formats and writes a single line when the level passes the filter.
func (l *Logger) log(level Level, msg string, kv []string) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if level < l.level {
		return
	}

	merged := make(map[string]string, len(l.fields)+len(kv)/2)
	for k, v := range l.fields {
		merged[k] = v
	}
	for i := 0; i+1 < len(kv); i += 2 {
		merged[kv[i]] = kv[i+1]
	}

	var sb strings.Builder
	sb.WriteString(time.Now().UTC().Format(time.RFC3339))
	sb.WriteByte(' ')
	sb.WriteString(level.String())
	sb.WriteByte(' ')
	sb.WriteString(msg)

	if len(merged) > 0 {
		keys := make([]string, 0, len(merged))
		for k := range merged {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			sb.WriteByte(' ')
			sb.WriteString(k)
			sb.WriteByte('=')
			sb.WriteString(quoteIfNeeded(merged[k]))
		}
	}
	sb.WriteByte('\n')

	// Write errors are intentionally ignored; there is nowhere useful to
	// report them and failing a request because of logging would be worse.
	_, _ = io.WriteString(l.out, sb.String())
}

// quoteIfNeeded wraps a value in quotes when it contains spaces so log lines
// stay parseable. Values that already look quoted are left untouched.
func quoteIfNeeded(v string) string {
	if v == "" {
		return `""`
	}
	if strings.ContainsAny(v, " \t\n\"") {
		return fmt.Sprintf("%q", v)
	}
	return v
}
