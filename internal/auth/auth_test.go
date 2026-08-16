package auth

import (
	"strings"
	"testing"
	"time"
)

func TestRegisterAndValidate(t *testing.T) {
	a := NewAuthenticator()
	a.Register("token-abc", TokenInfo{Name: "alice"})

	info, err := a.Validate("token-abc", time.Now())
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if info.Name != "alice" {
		t.Errorf("Name = %q", info.Name)
	}
}

func TestValidateUnknownToken(t *testing.T) {
	a := NewAuthenticator()
	a.Register("known", TokenInfo{Name: "alice"})

	if _, err := a.Validate("unknown", time.Now()); err != ErrInvalidToken {
		t.Errorf("err = %v, want ErrInvalidToken", err)
	}
	if _, err := a.Validate("", time.Now()); err != ErrInvalidToken {
		t.Errorf("empty token err = %v, want ErrInvalidToken", err)
	}
}

func TestValidateExpiredToken(t *testing.T) {
	a := NewAuthenticator()
	expiry := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	a.Register("expiring", TokenInfo{Name: "bob", ExpiresAt: expiry})

	// Before expiry it works.
	if _, err := a.Validate("expiring", expiry.Add(-time.Hour)); err != nil {
		t.Errorf("before expiry: %v", err)
	}
	// After expiry it is rejected.
	if _, err := a.Validate("expiring", expiry.Add(time.Hour)); err != ErrInvalidToken {
		t.Errorf("after expiry err = %v, want ErrInvalidToken", err)
	}
}

func TestRevoke(t *testing.T) {
	a := NewAuthenticator()
	a.Register("temp", TokenInfo{Name: "carol"})
	a.Revoke("temp")

	if _, err := a.Validate("temp", time.Now()); err != ErrInvalidToken {
		t.Errorf("revoked token err = %v, want ErrInvalidToken", err)
	}
}

func TestRegisterEmptyTokenIgnored(t *testing.T) {
	a := NewAuthenticator()
	a.Register("", TokenInfo{Name: "nobody"})
	if _, err := a.Validate("", time.Now()); err != ErrInvalidToken {
		t.Errorf("empty registration should not create a token: %v", err)
	}
}

func TestHasScope(t *testing.T) {
	full := TokenInfo{Name: "admin"}
	if !full.HasScope("anything") {
		t.Error("empty scopes should mean full access")
	}

	scoped := TokenInfo{Name: "reader", Scopes: []string{"read"}}
	if !scoped.HasScope("read") {
		t.Error("should have read scope")
	}
	if scoped.HasScope("write") {
		t.Error("should not have write scope")
	}
}

func TestParseAuthorizationHeader(t *testing.T) {
	cases := []struct {
		header  string
		want    string
		wantErr bool
	}{
		{"Bearer abc123", "abc123", false},
		{"bearer abc123", "abc123", false},
		{"BEARER   abc123  ", "abc123", false},
		{"", "", true},
		{"Basic abc", "", true},
		{"Bearer", "", true},
		{"Bearer ", "", true},
	}
	for _, c := range cases {
		got, err := ParseAuthorizationHeader(c.header)
		if c.wantErr {
			if err == nil {
				t.Errorf("ParseAuthorizationHeader(%q) expected error", c.header)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("ParseAuthorizationHeader(%q) = (%q, %v), want (%q, nil)", c.header, got, err, c.want)
		}
	}
}

func TestGenerateToken(t *testing.T) {
	tok1, err := GenerateToken(32)
	if err != nil {
		t.Fatalf("GenerateToken: %v", err)
	}
	if len(tok1) != 64 {
		t.Errorf("32 bytes should produce 64 hex chars, got %d", len(tok1))
	}

	tok2, _ := GenerateToken(32)
	if tok1 == tok2 {
		t.Error("two generated tokens should differ")
	}

	if _, err := GenerateToken(0); err == nil {
		t.Error("zero length should error")
	}
	if _, err := GenerateToken(-1); err == nil {
		t.Error("negative length should error")
	}
}

func TestGenerateTokenIsHex(t *testing.T) {
	tok, _ := GenerateToken(16)
	for _, c := range tok {
		if !strings.ContainsRune("0123456789abcdef", c) {
			t.Errorf("token contains non-hex char %q", c)
		}
	}
}
