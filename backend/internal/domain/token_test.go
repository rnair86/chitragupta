package domain_test

import (
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func TestNormalizeScopes(t *testing.T) {
	cases := []struct {
		name string
		in   []string
		want []domain.TokenScope
	}{
		{
			name: "read only",
			in:   []string{"read"},
			want: []domain.TokenScope{domain.ScopeRead},
		},
		{
			name: "documents write implies read",
			in:   []string{"documents:write"},
			want: []domain.TokenScope{domain.ScopeRead, domain.ScopeDocumentsWrite},
		},
		{
			name: "profile write implies read",
			in:   []string{"profile:write"},
			want: []domain.TokenScope{domain.ScopeRead, domain.ScopeProfileWrite},
		},
		{
			name: "deduplicated and canonical order",
			in:   []string{"profile:write", "documents:write", "read", "documents:write"},
			want: []domain.TokenScope{domain.ScopeRead, domain.ScopeDocumentsWrite, domain.ScopeProfileWrite},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := domain.NormalizeScopes(tc.in)
			if err != nil {
				t.Fatalf("NormalizeScopes(%v) unexpected error: %v", tc.in, err)
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("NormalizeScopes(%v) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

func TestNormalizeScopesInvalid(t *testing.T) {
	t.Run("empty slice", func(t *testing.T) {
		_, err := domain.NormalizeScopes(nil)
		var domErr *domain.Error
		if !errors.As(err, &domErr) || domErr.Code != "invalid_input" {
			t.Fatalf("expected invalid_input domain.Error, got %v", err)
		}
		if len(domErr.Details) != 1 || domErr.Details[0].Field != "scopes" || domErr.Details[0].Index != nil {
			t.Fatalf("unexpected details: %+v", domErr.Details)
		}
	})

	t.Run("unknown scope reports index", func(t *testing.T) {
		_, err := domain.NormalizeScopes([]string{"read", "admin"})
		var domErr *domain.Error
		if !errors.As(err, &domErr) || domErr.Code != "invalid_input" {
			t.Fatalf("expected invalid_input domain.Error, got %v", err)
		}
		if len(domErr.Details) != 1 || domErr.Details[0].Field != "scopes" || domErr.Details[0].Index == nil || *domErr.Details[0].Index != 1 {
			t.Fatalf("unexpected details: %+v", domErr.Details)
		}
	})

	t.Run("uppercase scope rejected at index 0", func(t *testing.T) {
		_, err := domain.NormalizeScopes([]string{"READ"})
		var domErr *domain.Error
		if !errors.As(err, &domErr) || domErr.Code != "invalid_input" {
			t.Fatalf("expected invalid_input domain.Error, got %v", err)
		}
		if len(domErr.Details) != 1 || domErr.Details[0].Field != "scopes" || domErr.Details[0].Index == nil || *domErr.Details[0].Index != 0 {
			t.Fatalf("unexpected details: %+v", domErr.Details)
		}
	})
}

func TestValidateTokenName(t *testing.T) {
	got, err := domain.ValidateTokenName("  Claude Code - Laptop  ")
	if err != nil || got != "Claude Code - Laptop" {
		t.Fatalf("ValidateTokenName = (%q, %v), want trimmed string", got, err)
	}

	for _, bad := range []string{
		"",
		"   ",
		"line1\nline2",
		"line1\rline2",
		"line1\vline2",
		"line1\fline2",
		"null\x00byte",
		"\x1b[31mred\x1b[0m",
		"next\u0085line",
		"uni\u2028line",
		"uni\u2029para",
		"bidi\u202eoverride",
		"bidi\u2066isolate",
		strings.Repeat("a", 101),
	} {
		_, err := domain.ValidateTokenName(bad)
		var domErr *domain.Error
		if !errors.As(err, &domErr) || domErr.Code != "invalid_input" {
			t.Fatalf("ValidateTokenName(%q): expected invalid_input, got %v", bad, err)
		}
		if len(domErr.Details) != 1 || domErr.Details[0].Field != "name" {
			t.Fatalf("ValidateTokenName(%q): unexpected details %+v", bad, domErr.Details)
		}
	}
}

func TestResolveTokenExpiry(t *testing.T) {
	now := time.Date(2026, 12, 12, 18, 0, 0, 0, time.UTC)
	profileTTL := 24 * time.Hour

	t.Run("non-profile token omitted never expires", func(t *testing.T) {
		exp, err := domain.ResolveTokenExpiry(now, []domain.TokenScope{domain.ScopeRead, domain.ScopeDocumentsWrite}, nil, profileTTL)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if exp != nil {
			t.Fatalf("expected nil expiry, got %v", exp)
		}
	})

	t.Run("non-profile token explicit lifetime", func(t *testing.T) {
		ttl := 7 * 24 * time.Hour
		exp, err := domain.ResolveTokenExpiry(now, []domain.TokenScope{domain.ScopeRead}, &ttl, profileTTL)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := now.Add(ttl)
		if exp == nil || !exp.Equal(want) {
			t.Fatalf("got %v, want %v", exp, want)
		}
	})

	t.Run("non-profile token over 365 days rejected", func(t *testing.T) {
		ttl := 365*24*time.Hour + time.Second
		_, err := domain.ResolveTokenExpiry(now, []domain.TokenScope{domain.ScopeRead}, &ttl, profileTTL)
		var domErr *domain.Error
		if !errors.As(err, &domErr) || domErr.Code != "invalid_input" || len(domErr.Details) != 1 || domErr.Details[0].Field != "expires_in_seconds" {
			t.Fatalf("expected invalid_input on expires_in_seconds, got %v", err)
		}
	})

	t.Run("profile:write omitted defaults to PROFILE_TOKEN_TTL", func(t *testing.T) {
		exp, err := domain.ResolveTokenExpiry(now, []domain.TokenScope{domain.ScopeRead, domain.ScopeProfileWrite}, nil, 12*time.Hour)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := now.Add(12 * time.Hour)
		if exp == nil || !exp.Equal(want) {
			t.Fatalf("got %v, want %v", exp, want)
		}
	})

	t.Run("profile:write shorter than cap allowed", func(t *testing.T) {
		ttl := 2 * time.Hour
		exp, err := domain.ResolveTokenExpiry(now, []domain.TokenScope{domain.ScopeRead, domain.ScopeProfileWrite}, &ttl, profileTTL)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := now.Add(2 * time.Hour)
		if exp == nil || !exp.Equal(want) {
			t.Fatalf("got %v, want %v", exp, want)
		}
	})

	t.Run("profile:write exceeding cap rejected", func(t *testing.T) {
		ttl := profileTTL + time.Second
		_, err := domain.ResolveTokenExpiry(now, []domain.TokenScope{domain.ScopeRead, domain.ScopeProfileWrite}, &ttl, profileTTL)
		var domErr *domain.Error
		if !errors.As(err, &domErr) || domErr.Code != "invalid_input" || len(domErr.Details) != 1 || domErr.Details[0].Field != "expires_in_seconds" {
			t.Fatalf("expected invalid_input on expires_in_seconds, got %v", err)
		}
	})

	t.Run("non-positive lifetime rejected", func(t *testing.T) {
		for _, ttl := range []time.Duration{0, -time.Minute} {
			_, err := domain.ResolveTokenExpiry(now, []domain.TokenScope{domain.ScopeRead}, &ttl, profileTTL)
			var domErr *domain.Error
			if !errors.As(err, &domErr) || domErr.Code != "invalid_input" {
				t.Fatalf("ttl=%v: expected invalid_input, got %v", ttl, err)
			}
		}
	})
}

func TestGenerateAndHashAPIToken(t *testing.T) {
	first, firstHash, err := domain.GenerateAPIToken()
	if err != nil {
		t.Fatalf("GenerateAPIToken failed: %v", err)
	}
	if !strings.HasPrefix(first, "cgt_") {
		t.Fatalf("token %q missing cgt_ prefix", first)
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(first, "cgt_"))
	if err != nil {
		t.Fatalf("token suffix is not valid unpadded base64url: %v", err)
	}
	if len(raw) != 32 {
		t.Fatalf("decoded token length = %d, want 32", len(raw))
	}
	if firstHash != domain.HashAPIToken(first) {
		t.Fatalf("hash mismatch: %q != %q", firstHash, domain.HashAPIToken(first))
	}
	if len(firstHash) != 64 {
		t.Fatalf("hash length = %d, want 64", len(firstHash))
	}

	second, _, err := domain.GenerateAPIToken()
	if err != nil {
		t.Fatalf("second GenerateAPIToken failed: %v", err)
	}
	if first == second {
		t.Fatalf("expected distinct tokens")
	}

	// Independent SHA-256 vector for "cgt_test":
	const wantKnown = "4bed25d40eda99c9c0123513a388b2307c34671dc4703c0522fdec33d2bb40a9"
	if got := domain.HashAPIToken("cgt_test"); got != wantKnown {
		t.Fatalf("HashAPIToken(cgt_test) = %q, want %q", got, wantKnown)
	}
}

func TestValidateTokenNameRejectsInvalidUTF8(t *testing.T) {
	got, err := domain.ValidateTokenName("laptop\xff")
	var de *domain.Error
	if !errors.As(err, &de) || got != "" {
		t.Fatalf("ValidateTokenName = %q, %v; want a refusal", got, err)
	}
	if de.Code != "invalid_input" || de.Details[0].Field != "name" || de.Details[0].Message != "Must be valid UTF-8" {
		t.Errorf("error = %+v", de)
	}
}
