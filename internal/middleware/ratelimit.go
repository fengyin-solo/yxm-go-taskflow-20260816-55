package middleware

import (
	"net"
	"net/http"
	"sync"
	"time"
)

// RateLimiter implements a per-client sliding window rate limiter. Each
// client (identified by remote IP) may perform at most limit requests within
// the window. The limiter is safe for concurrent use and periodically evicts
// stale entries so memory stays bounded under churn.
type RateLimiter struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	clients map[string]*clientWindow
	now     func() time.Time
}

// clientWindow records the timestamps of recent requests for one client.
type clientWindow struct {
	timestamps []time.Time
	lastSeen   time.Time
}

// NewRateLimiter creates a limiter allowing limit requests per window. A limit
// of zero or less disables limiting (Allow always returns true).
func NewRateLimiter(limit int, window time.Duration) *RateLimiter {
	rl := &RateLimiter{
		limit:   limit,
		window:  window,
		clients: make(map[string]*clientWindow),
		now:     time.Now,
	}
	go rl.janitor()
	return rl
}

// Allow reports whether a request from the given client key should be served
// and records it when allowed.
func (rl *RateLimiter) Allow(clientKey string) bool {
	if rl.limit <= 0 {
		return true
	}

	now := rl.now()
	cutoff := now.Add(-rl.window)

	rl.mu.Lock()
	defer rl.mu.Unlock()

	cw, ok := rl.clients[clientKey]
	if !ok {
		cw = &clientWindow{timestamps: make([]time.Time, 0, rl.limit)}
		rl.clients[clientKey] = cw
	}
	cw.lastSeen = now

	// Drop timestamps that fell out of the window.
	keep := 0
	for keep < len(cw.timestamps) && cw.timestamps[keep].Before(cutoff) {
		keep++
	}
	if keep > 0 {
		cw.timestamps = cw.timestamps[keep:]
	}

	if len(cw.timestamps) >= rl.limit {
		return false
	}
	cw.timestamps = append(cw.timestamps, now)
	return true
}

// janitor periodically removes clients that have not been seen for several
// windows so the map does not grow without bound.
func (rl *RateLimiter) janitor() {
	ticker := time.NewTicker(rl.window)
	defer ticker.Stop()

	for range ticker.C {
		now := rl.now()
		staleBefore := now.Add(-rl.window * 3)

		rl.mu.Lock()
		for key, cw := range rl.clients {
			if cw.lastSeen.Before(staleBefore) {
				delete(rl.clients, key)
			}
		}
		rl.mu.Unlock()
	}
}

// RateLimit wraps a handler with per-IP rate limiting. Clients exceeding the
// limit receive 429 with a Retry-After hint.
func RateLimit(rl *RateLimiter) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			key := clientIP(r)
			if !rl.Allow(key) {
				w.Header().Set("Retry-After", "60")
				http.Error(w, `{"error":"rate limit exceeded"}`, http.StatusTooManyRequests)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// clientIP extracts the remote IP, stripping the port. It prefers
// X-Forwarded-For when present so the limiter still works behind a proxy.
func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		// Take the first hop; a malicious client can spoof this but the
		// limiter is a best-effort protection, not a security boundary.
		first := xff
		for i := 0; i < len(xff); i++ {
			if xff[i] == ',' {
				first = xff[:i]
				break
			}
		}
		return trimSpace(first)
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// trimSpace removes leading/trailing whitespace without pulling in strings
// for a single call site.
func trimSpace(s string) string {
	start, end := 0, len(s)
	for start < end && (s[start] == ' ' || s[start] == '\t') {
		start++
	}
	for end > start && (s[end-1] == ' ' || s[end-1] == '\t') {
		end--
	}
	return s[start:end]
}
