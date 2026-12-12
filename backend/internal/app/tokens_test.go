package app

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func TestAppAPITokenLifecycleAndPolicy(t *testing.T) {
	ctx := t.Context()
	store := newFakeStore()
	fixedNow := time.Date(2026, 12, 12, 18, 0, 0, 0, time.UTC)
	application := NewWithOptions(store, &fakeHasher{}, Options{
		ProfileTokenTTL: 12 * time.Hour,
	})
	application.now = func() time.Time { return fixedNow }

	admin := domain.User{ID: domain.NewID(), Username: "admin", PasswordHash: "phc:pw", Role: domain.RoleAdmin, CreatedAt: fixedNow}
	alice := domain.User{ID: domain.NewID(), Username: "alice", PasswordHash: "phc:pw", Role: domain.RoleUser, CreatedAt: fixedNow}
	bob := domain.User{ID: domain.NewID(), Username: "bob", PasswordHash: "phc:pw", Role: domain.RoleUser, CreatedAt: fixedNow}
	disabledAt := fixedNow.Add(-time.Hour)
	disabled := domain.User{ID: domain.NewID(), Username: "disabled", PasswordHash: "phc:pw", Role: domain.RoleUser, DisabledAt: &disabledAt, CreatedAt: fixedNow}
	for _, u := range []domain.User{admin, alice, bob, disabled} {
		store.users[u.ID] = u
	}

	t.Run("admin is refused without minting", func(t *testing.T) {
		_, _, err := application.CreateAPIToken(ctx, admin.ID, CreateTokenInput{
			Name:   "Admin Attempt",
			Scopes: []string{"read"},
		})
		if !errors.Is(err, domain.ErrForbidden) {
			t.Fatalf("expected ErrForbidden for admin, got %v", err)
		}
		if len(store.apiTokens) != 0 {
			t.Fatalf("expected 0 tokens minted for admin, got %d", len(store.apiTokens))
		}
		_, _, err = application.CreateAPITokenByUsername(ctx, "admin", CreateTokenInput{
			Name:   "cli",
			Scopes: []string{"read"},
		})
		if !errors.Is(err, domain.ErrForbidden) {
			t.Fatalf("expected ErrForbidden for admin by username, got %v", err)
		}
		if len(store.apiTokens) != 0 {
			t.Fatalf("expected 0 tokens minted for admin CLI, got %d", len(store.apiTokens))
		}
	})

	t.Run("disabled member is refused", func(t *testing.T) {
		_, _, err := application.CreateAPIToken(ctx, disabled.ID, CreateTokenInput{
			Name:   "Disabled Attempt",
			Scopes: []string{"read"},
		})
		if !errors.Is(err, domain.ErrForbidden) {
			t.Fatalf("expected ErrForbidden for disabled user, got %v", err)
		}
	})

	t.Run("excessive profile:write expiry refused without minting", func(t *testing.T) {
		tooLong := 13 * time.Hour
		_, _, err := application.CreateAPIToken(ctx, alice.ID, CreateTokenInput{
			Name:      "Importer",
			Scopes:    []string{"profile:write"},
			ExpiresIn: &tooLong,
		})
		var domErr *domain.Error
		if !errors.As(err, &domErr) || domErr.Code != "invalid_input" {
			t.Fatalf("expected invalid_input, got %v", err)
		}
		if len(store.apiTokens) != 0 {
			t.Fatalf("expected 0 tokens minted, got %d", len(store.apiTokens))
		}
	})

	t.Run("tailoring token normalizes scopes, stores digest only, lists and revokes", func(t *testing.T) {
		tok, plaintext, err := application.CreateAPIToken(ctx, alice.ID, CreateTokenInput{
			Name:   "Claude Code",
			Scopes: []string{"documents:write"},
		})
		if err != nil {
			t.Fatalf("CreateAPIToken failed: %v", err)
		}
		if !strings.HasPrefix(plaintext, "cgt_") {
			t.Fatalf("expected cgt_ prefix, got %q", plaintext)
		}
		if tok.TokenHash != domain.HashAPIToken(plaintext) {
			t.Fatalf("stored hash does not match plaintext")
		}
		if !slices.Equal(tok.Scopes, []domain.TokenScope{domain.ScopeRead, domain.ScopeDocumentsWrite}) {
			t.Fatalf("scopes = %v, want [read documents:write]", tok.Scopes)
		}
		if tok.ExpiresAt != nil {
			t.Fatalf("expected nil expiry for tailoring token, got %v", tok.ExpiresAt)
		}

		// Profile-write via CLI username defaults expiry to configured ProfileTokenTTL (12h).
		impTok, _, err := application.CreateAPITokenByUsername(ctx, "alice", CreateTokenInput{
			Name:   "cli",
			Scopes: []string{"profile:write"},
		})
		if err != nil {
			t.Fatalf("CreateAPITokenByUsername failed: %v", err)
		}
		wantExp := fixedNow.Add(12 * time.Hour)
		if impTok.ExpiresAt == nil || !impTok.ExpiresAt.Equal(wantExp) {
			t.Fatalf("profile:write expiry = %v, want %v", impTok.ExpiresAt, wantExp)
		}

		// Caller isolation on list and revoke.
		bobList, err := application.ListAPITokens(ctx, bob.ID)
		if err != nil || len(bobList) != 0 {
			t.Fatalf("bob ListAPITokens = (%+v, %v), want empty", bobList, err)
		}
		if err := application.RevokeAPIToken(ctx, bob.ID, tok.ID); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("bob revoke of alice token = %v, want ErrNotFound", err)
		}

		// Owner revokes tok; list drops it, digest still shows RevokedAt.
		if err := application.RevokeAPIToken(ctx, alice.ID, tok.ID); err != nil {
			t.Fatalf("alice RevokeAPIToken failed: %v", err)
		}
		aliceList, err := application.ListAPITokens(ctx, alice.ID)
		if err != nil || len(aliceList) != 1 || aliceList[0].ID != impTok.ID {
			t.Fatalf("alice ListAPITokens after revoke = (%+v, %v), want [impTok]", aliceList, err)
		}
		stored, err := store.APITokenByHash(ctx, domain.HashAPIToken(plaintext))
		if err != nil || stored.RevokedAt == nil {
			t.Fatalf("expected revoked row on digest lookup, got (%+v, %v)", stored, err)
		}
	})
}
