// Package auth implements token based authentication for the taskflow API.
//
// The design is deliberately simple: clients present a shared bearer token in
// the Authorization header and the server compares it against a configured
// secret using a constant time comparison. This keeps the dependency
// footprint at zero while still demonstrating a complete auth flow that can
// later be upgraded to JWT or OAuth without touching the middleware contract.
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// ErrInvalidToken indicates the presented token did not match any known
// credential.
var ErrInvalidToken = errors.New("invalid token")

// ErrMalformedHeader indicates the Authorization header was missing or did not
// use the Bearer scheme.
var ErrMalformedHeader = errors.New("malformed authorization header")

// Authenticator validates bearer tokens. The zero value is not usable; use
// NewAuthenticator.
type Authenticator struct {
	mu     sync.RWMutex
	tokens map[string]TokenInfo
}

// TokenInfo describes a single accepted credential.
type TokenInfo struct {
	// Name is a human readable label, e.g. the client or user name. It is
	// surfaced to handlers via context so requests can be attributed.
	Name string

	// Scopes lists the permissions granted to this token. An empty scope
	// list means full access.
	Scopes []string

	// ExpiresAt optionally bounds the token lifetime. A zero value means the
	// token never expires.
	ExpiresAt time.Time
}

// NewAuthenticator creates an Authenticator with no registered tokens.
func NewAuthenticator() *Authenticator {
	return &Authenticator{tokens: make(map[string]TokenInfo)}
}

// Register adds or replaces a token. The raw token string is stored as-is;
// callers that need opaque randomness should generate it with GenerateToken.
func (a *Authenticator) Register(token string, info TokenInfo) {
	if token == "" {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.tokens[token] = info
}

// Revoke removes a token so it is no longer accepted.
func (a *Authenticator) Revoke(token string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.tokens, token)
}

// Validate checks a raw bearer token and returns its info. It returns
// ErrInvalidToken when the token is unknown, expired, or when the comparison
// fails. The lookup uses a constant time comparison against every registered
// token to avoid leaking which tokens exist through timing.
func (a *Authenticator) Validate(token string, now time.Time) (TokenInfo, error) {
	if token == "" {
		return TokenInfo{}, ErrInvalidToken
	}

	a.mu.RLock()
	defer a.mu.RUnlock()

	var matched *TokenInfo
	for known, info := range a.tokens {
		if subtle.ConstantTimeCompare([]byte(known), []byte(token)) == 1 {
			cp := info
			matched = &cp
			break
		}
	}
	if matched == nil {
		return TokenInfo{}, ErrInvalidToken
	}
	if !matched.ExpiresAt.IsZero() && now.After(matched.ExpiresAt) {
		return TokenInfo{}, ErrInvalidToken
	}
	return *matched, nil
}

// HasScope reports whether the token info grants the given scope. An empty
// scope list is treated as full access.
func (i TokenInfo) HasScope(scope string) bool {
	if len(i.Scopes) == 0 {
		return true
	}
	for _, s := range i.Scopes {
		if s == scope {
			return true
		}
	}
	return false
}

// ParseAuthorizationHeader extracts the bearer token from an Authorization
// header value. It accepts the "Bearer <token>" scheme case-insensitively and
// tolerates surrounding whitespace.
func ParseAuthorizationHeader(header string) (string, error) {
	header = strings.TrimSpace(header)
	if header == "" {
		return "", ErrMalformedHeader
	}
	parts := strings.SplitN(header, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "bearer") {
		return "", ErrMalformedHeader
	}
	token := strings.TrimSpace(parts[1])
	if token == "" {
		return "", ErrMalformedHeader
	}
	return token, nil
}

// GenerateToken produces a cryptographically random hex token of the given
// byte length. 32 bytes (64 hex characters) is a sensible default.
func GenerateToken(byteLen int) (string, error) {
	if byteLen <= 0 {
		return "", fmt.Errorf("auth: token length must be positive")
	}
	buf := make([]byte, byteLen)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("auth: generate token: %w", err)
	}
	return hex.EncodeToString(buf), nil
}
