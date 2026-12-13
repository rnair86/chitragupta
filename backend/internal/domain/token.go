package domain

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// TokenScope is one permission granted to an API token.
type TokenScope string

const (
	ScopeRead           TokenScope = "read"
	ScopeDocumentsWrite TokenScope = "documents:write"
	ScopeProfileWrite   TokenScope = "profile:write"
)

const (
	APITokenPrefix      = "cgt_"
	APITokenRandomBytes = 32
	MaxTokenNameLength  = 100
	MaxTokenLifetime    = 365 * 24 * time.Hour
	LastUsedThrottle    = time.Minute
)

// APIToken holds metadata and the SHA-256 digest of a member's API token.
// Plaintext is returned once on creation and never stored.
type APIToken struct {
	ID         string
	UserID     string
	Name       string
	TokenHash  string
	Scopes     []TokenScope
	ExpiresAt  *time.Time
	LastUsedAt *time.Time
	RevokedAt  *time.Time
	CreatedAt  time.Time
}

// HasScope reports whether scopes contains target.
func HasScope(scopes []TokenScope, target TokenScope) bool {
	return slices.Contains(scopes, target)
}

// NormalizeScopes validates, deduplicates and orders raw scope strings.
// Write scopes imply read.
func NormalizeScopes(raw []string) ([]TokenScope, error) {
	if len(raw) == 0 {
		return nil, &Error{
			Code:    "invalid_input",
			Message: "Some fields are not valid",
			Details: []Detail{{Field: "scopes", Message: "Choose at least one scope"}},
		}
	}

	var hasRead, hasDocsWrite, hasProfileWrite bool
	for i, item := range raw {
		switch TokenScope(item) {
		case ScopeRead:
			hasRead = true
		case ScopeDocumentsWrite:
			hasRead = true
			hasDocsWrite = true
		case ScopeProfileWrite:
			hasRead = true
			hasProfileWrite = true
		default:
			idx := i
			return nil, &Error{
				Code:    "invalid_input",
				Message: "Some fields are not valid",
				Details: []Detail{{
					Index:   &idx,
					Field:   "scopes",
					Message: "Use read, documents:write or profile:write",
				}},
			}
		}
	}

	out := make([]TokenScope, 0, 3)
	if hasRead {
		out = append(out, ScopeRead)
	}
	if hasDocsWrite {
		out = append(out, ScopeDocumentsWrite)
	}
	if hasProfileWrite {
		out = append(out, ScopeProfileWrite)
	}
	return out, nil
}

// ValidateTokenName trims and validates a token's human-readable label.
func ValidateTokenName(name string) (string, error) {
	if !utf8.ValidString(name) {
		return "", &Error{
			Code:    "invalid_input",
			Message: "Some fields are not valid",
			Details: []Detail{{Field: "name", Message: "Must be valid UTF-8"}},
		}
	}
	if strings.IndexFunc(name, isDisallowedTokenNameRune) >= 0 {
		return "", &Error{
			Code:    "invalid_input",
			Message: "Some fields are not valid",
			Details: []Detail{{Field: "name", Message: "Must be a single line without control characters"}},
		}
	}
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return "", &Error{
			Code:    "invalid_input",
			Message: "Some fields are not valid",
			Details: []Detail{{Field: "name", Message: "Enter a token name"}},
		}
	}
	if utf8.RuneCountInString(trimmed) > MaxTokenNameLength {
		return "", &Error{
			Code:    "invalid_input",
			Message: "Some fields are not valid",
			Details: []Detail{{Field: "name", Message: fmt.Sprintf("Use at most %d characters", MaxTokenNameLength)}},
		}
	}
	return trimmed, nil
}

func isDisallowedTokenNameRune(r rune) bool {
	if unicode.IsControl(r) {
		return true
	}
	switch r {
	case '\u2028', '\u2029':
		return true
	}
	return (r >= '\u202a' && r <= '\u202e') || (r >= '\u2066' && r <= '\u2069')
}

// ResolveTokenExpiry applies scope-dependent default and upper-bound expiry rules.
// Tokens with profile:write default to and cannot exceed profileTokenTTL.
func ResolveTokenExpiry(now time.Time, scopes []TokenScope, requestedTTL *time.Duration, profileTokenTTL time.Duration) (*time.Time, error) {
	hasProfileWrite := HasScope(scopes, ScopeProfileWrite)

	if requestedTTL == nil {
		if !hasProfileWrite {
			return nil, nil
		}
		exp := now.UTC().Add(profileTokenTTL)
		return &exp, nil
	}

	ttl := *requestedTTL
	if ttl <= 0 {
		return nil, &Error{
			Code:    "invalid_input",
			Message: "Some fields are not valid",
			Details: []Detail{{Field: "expires_in_seconds", Message: "Must be at least 1 second"}},
		}
	}

	if hasProfileWrite {
		if ttl > profileTokenTTL {
			return nil, &Error{
				Code:    "invalid_input",
				Message: "Some fields are not valid",
				Details: []Detail{{
					Field:   "expires_in_seconds",
					Message: fmt.Sprintf("Tokens with profile:write cannot exceed %s", profileTokenTTL),
				}},
			}
		}
	} else if ttl > MaxTokenLifetime {
		return nil, &Error{
			Code:    "invalid_input",
			Message: "Some fields are not valid",
			Details: []Detail{{Field: "expires_in_seconds", Message: "Cannot exceed 365 days"}},
		}
	}

	exp := now.UTC().Add(ttl)
	return &exp, nil
}

// GenerateAPIToken mints a cgt_ token from 32 random bytes and returns (plaintext, sha256Hex).
func GenerateAPIToken() (string, string, error) {
	buf := make([]byte, APITokenRandomBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", "", fmt.Errorf("generating api token: %w", err)
	}
	plaintext := APITokenPrefix + base64.RawURLEncoding.EncodeToString(buf)
	return plaintext, HashAPIToken(plaintext), nil
}

// HashAPIToken returns the lowercase hex SHA-256 digest of a plaintext API token.
func HashAPIToken(plaintext string) string {
	sum := sha256.Sum256([]byte(plaintext))
	return hex.EncodeToString(sum[:])
}
