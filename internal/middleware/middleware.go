// Package middleware provides reusable HTTP middleware for the taskflow API:
// request logging, panic recovery, authentication, rate limiting, request
// timeouts and request ID propagation. Each middleware is a plain function
// wrapping http.Handler so they compose with the standard library mux.
package middleware

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"time"

	"github.com/example/taskflow/internal/auth"
	"github.com/example/taskflow/internal/logger"
)

type contextKey string

// Context keys used to pass request metadata to handlers.
const (
	requestIDKey contextKey = "request_id"
	tokenInfoKey contextKey = "token_info"
)

// RequestIDFrom extracts the request ID set by the RequestID middleware.
func RequestIDFrom(ctx context.Context) string {
	if v, ok := ctx.Value(requestIDKey).(string); ok {
		return v
	}
	return ""
}

// TokenInfoFrom extracts the authenticated token info set by the Auth
// middleware. It returns false when the request is unauthenticated.
func TokenInfoFrom(ctx context.Context) (auth.TokenInfo, bool) {
	info, ok := ctx.Value(tokenInfoKey).(auth.TokenInfo)
	return info, ok
}

// RequestID attaches a unique ID to every request, honouring an incoming
// X-Request-ID header when present so distributed traces can be stitched.
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-ID")
		if id == "" {
			id = newRequestID()
		}
		ctx := context.WithValue(r.Context(), requestIDKey, id)
		w.Header().Set("X-Request-ID", id)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// newRequestID generates a short random hex ID. 8 bytes is plenty to
// correlate logs without bloating headers.
func newRequestID() string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return time.Now().UTC().Format("20060102150405.000000000")
	}
	return hex.EncodeToString(buf)
}

// statusRecorder captures the response status code and byte count so the
// logging middleware can report them after the handler returns.
type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int
}

// WriteHeader records the status before delegating.
func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// Write records the byte count before delegating.
func (r *statusRecorder) Write(b []byte) (int, error) {
	n, err := r.ResponseWriter.Write(b)
	r.bytes += n
	return n, err
}

// Logging emits one structured log line per request with method, path,
// status, duration and request ID.
func Logging(log *logger.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}

			next.ServeHTTP(rec, r)

			log.Info("http request",
				"method", r.Method,
				"path", r.URL.Path,
				"status", http.StatusText(rec.status),
				"code", itoa(rec.status),
				"bytes", itoa(rec.bytes),
				"duration_ms", itoa(int(time.Since(start).Milliseconds())),
				"request_id", RequestIDFrom(r.Context()),
				"remote", r.RemoteAddr,
			)
		})
	}
}

// itoa renders a small int without importing strconv in hot paths.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// Recovery converts panics inside handlers into 500 responses instead of
// crashing the process. The panic value is logged for diagnosis.
func Recovery(log *logger.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rec := recover(); rec != nil {
					log.Error("panic recovered",
						"panic", panicString(rec),
						"path", r.URL.Path,
						"request_id", RequestIDFrom(r.Context()),
					)
					http.Error(w, `{"error":"internal server error"}`, http.StatusInternalServerError)
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// panicString normalises the recovered value for logging.
func panicString(v interface{}) string {
	switch p := v.(type) {
	case string:
		return p
	case error:
		return p.Error()
	default:
		return "unknown panic"
	}
}

// Auth enforces bearer token authentication using the given authenticator.
// Requests without a valid token receive 401. When authenticator is nil the
// middleware is a pass-through, which supports the "auth disabled" mode.
func Auth(authenticator *auth.Authenticator) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if authenticator == nil {
				next.ServeHTTP(w, r)
				return
			}

			token, err := auth.ParseAuthorizationHeader(r.Header.Get("Authorization"))
			if err != nil {
				http.Error(w, `{"error":"missing or malformed authorization header"}`, http.StatusUnauthorized)
				return
			}
			info, err := authenticator.Validate(token, time.Now())
			if err != nil {
				http.Error(w, `{"error":"invalid or expired token"}`, http.StatusUnauthorized)
				return
			}

			ctx := context.WithValue(r.Context(), tokenInfoKey, info)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// Timeout bounds the total handling time of a request. It delegates to the
// standard library's http.TimeoutHandler, which runs the handler with a
// deadline-bound context and buffers the response so a late writer can never
// race the timeout branch. Well behaved handlers observe ctx.Done() and abort
// early; if they do not, a 503 with a JSON body is returned instead.
func Timeout(d time.Duration) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.TimeoutHandler(next, d, `{"error":"request timeout"}`)
	}
}
