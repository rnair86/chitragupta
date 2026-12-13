package app

import (
	"context"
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

func TestAppAuthenticateAPIToken(t *testing.T) {
	ctx := t.Context()
	store := newFakeStore()
	now := time.Date(2026, 12, 12, 18, 0, 0, 0, time.UTC)
	application := NewWithOptions(store, &fakeHasher{}, Options{
		ProfileTokenTTL: 12 * time.Hour,
	})
	application.now = func() time.Time { return now }

	alice := domain.User{ID: domain.NewID(), Username: "alice", PasswordHash: "phc:pw", Role: domain.RoleUser, CreatedAt: now}
	mustChange := domain.User{ID: domain.NewID(), Username: "newbie", PasswordHash: "phc:pw", Role: domain.RoleUser, MustChangePassword: true, CreatedAt: now}
	admin := domain.User{ID: domain.NewID(), Username: "admin", PasswordHash: "phc:pw", Role: domain.RoleAdmin, CreatedAt: now}
	for _, u := range []domain.User{alice, mustChange, admin} {
		store.users[u.ID] = u
	}

	shortTTL := 2 * time.Hour
	tailorTok, tailorPlain, err := application.CreateAPIToken(ctx, alice.ID, CreateTokenInput{
		Name:   "Tailor",
		Scopes: []string{"documents:write"},
	})
	if err != nil {
		t.Fatal(err)
	}
	expiringTok, expiringPlain, err := application.CreateAPIToken(ctx, alice.ID, CreateTokenInput{
		Name:      "Short",
		Scopes:    []string{"read"},
		ExpiresIn: &shortTTL,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, profilePlain, err := application.CreateAPIToken(ctx, alice.ID, CreateTokenInput{
		Name:   "Importer",
		Scopes: []string{"profile:write"},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, mustChangePlain, err := application.CreateAPIToken(ctx, mustChange.ID, CreateTokenInput{
		Name:   "MCP allowed despite password gate",
		Scopes: []string{"read"},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Valid token authenticates and records throttled last_used_at.
	now = now.Add(5 * time.Minute)
	auth, err := application.AuthenticateAPIToken(ctx, tailorPlain)
	if err != nil {
		t.Fatalf("AuthenticateAPIToken(valid) = %v", err)
	}
	if auth.Token.ID != tailorTok.ID || auth.User.ID != alice.ID {
		t.Fatalf("unexpected auth identity: %+v", auth)
	}
	firstUsed := now
	if stored := store.apiTokens[tailorTok.ID]; stored.LastUsedAt == nil || !stored.LastUsedAt.Equal(firstUsed) {
		t.Fatalf("expected last_used_at=%v, got %v", firstUsed, stored.LastUsedAt)
	}

	// Second call within 1 minute keeps previous last_used_at; after 1 minute updates it.
	now = now.Add(30 * time.Second)
	if _, err := application.AuthenticateAPIToken(ctx, tailorPlain); err != nil {
		t.Fatalf("AuthenticateAPIToken(throttled) = %v", err)
	}
	if stored := store.apiTokens[tailorTok.ID]; stored.LastUsedAt == nil || !stored.LastUsedAt.Equal(firstUsed) {
		t.Fatalf("expected throttled last_used_at=%v, got %v", firstUsed, stored.LastUsedAt)
	}
	now = firstUsed.Add(time.Minute)
	if _, err := application.AuthenticateAPIToken(ctx, tailorPlain); err != nil {
		t.Fatalf("AuthenticateAPIToken(after throttle) = %v", err)
	}
	if stored := store.apiTokens[tailorTok.ID]; stored.LastUsedAt == nil || !stored.LastUsedAt.Equal(now) {
		t.Fatalf("expected updated last_used_at=%v, got %v", now, stored.LastUsedAt)
	}

	// must_change_password does not block MCP API tokens (design §10).
	if _, err := application.AuthenticateAPIToken(ctx, mustChangePlain); err != nil {
		t.Fatalf("AuthenticateAPIToken(must_change_password) = %v, want nil", err)
	}

	// Unknown / malformed credentials fail with ErrUnauthorized.
	for _, bad := range []string{"", "not-a-cgt-token", "cgt_unknown"} {
		if _, err := application.AuthenticateAPIToken(ctx, bad); !errors.Is(err, domain.ErrUnauthorized) {
			t.Errorf("AuthenticateAPIToken(%q) = %v, want ErrUnauthorized", bad, err)
		}
	}

	// Revoked credential is rejected and does not update last_used_at.
	if err := application.RevokeAPIToken(ctx, alice.ID, tailorTok.ID); err != nil {
		t.Fatal(err)
	}
	usedBeforeRevoke := *store.apiTokens[tailorTok.ID].LastUsedAt
	now = now.Add(5 * time.Minute)
	if _, err := application.AuthenticateAPIToken(ctx, tailorPlain); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("AuthenticateAPIToken(revoked) = %v, want ErrUnauthorized", err)
	}
	if got := store.apiTokens[tailorTok.ID].LastUsedAt; got == nil || !got.Equal(usedBeforeRevoke) {
		t.Fatalf("revoked token last_used_at changed to %v, want %v", got, usedBeforeRevoke)
	}

	// Lowering PROFILE_TOKEN_TTL retroactively rejects existing profile:write tokens past created_at + TTL.
	application.profileTokenTTL = 5 * time.Minute
	if _, err := application.AuthenticateAPIToken(ctx, profilePlain); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("AuthenticateAPIToken(profile:write past lowered TTL) = %v, want ErrUnauthorized", err)
	}
	application.profileTokenTTL = 12 * time.Hour

	// Expired token (expires_at <= now) is rejected.
	now = expiringTok.ExpiresAt.UTC()
	if _, err := application.AuthenticateAPIToken(ctx, expiringPlain); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("AuthenticateAPIToken(expired) = %v, want ErrUnauthorized", err)
	}

	// Disabled owner rejects active token.
	now = time.Date(2026, 12, 12, 18, 10, 0, 0, time.UTC)
	aliceDisabled := store.users[alice.ID]
	disabledAt := now
	aliceDisabled.DisabledAt = &disabledAt
	store.users[alice.ID] = aliceDisabled
	if _, err := application.AuthenticateAPIToken(ctx, expiringPlain); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("AuthenticateAPIToken(disabled owner) = %v, want ErrUnauthorized", err)
	}

	// Admin-owned row (defensive check if ever present in DB) is rejected.
	adminPlain, adminHash, err := domain.GenerateAPIToken()
	if err != nil {
		t.Fatal(err)
	}
	store.apiTokens["admin-tok"] = domain.APIToken{
		ID:        "admin-tok",
		UserID:    admin.ID,
		Name:      "rogue",
		TokenHash: adminHash,
		Scopes:    []domain.TokenScope{domain.ScopeRead},
		CreatedAt: now,
	}
	if _, err := application.AuthenticateAPIToken(ctx, adminPlain); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("AuthenticateAPIToken(admin owner) = %v, want ErrUnauthorized", err)
	}
}

type racingAuthStore struct {
	*fakeStore
	onBeforeTx func()
}

func (s *racingAuthStore) InTx(ctx context.Context, fn func(domain.Tx) error) error {
	if s.onBeforeTx != nil {
		cb := s.onBeforeTx
		s.onBeforeTx = nil
		cb()
	}
	return s.fakeStore.InTx(ctx, fn)
}

func TestAppAuthenticateAPITokenConcurrentRevokeAndDisable(t *testing.T) {
	ctx := t.Context()
	now := time.Date(2026, 12, 12, 18, 0, 0, 0, time.UTC)

	t.Run("revocation committing before last_used_at write rejects auth", func(t *testing.T) {
		base := newFakeStore()
		store := &racingAuthStore{fakeStore: base}
		application := NewWithOptions(store, &fakeHasher{}, Options{ProfileTokenTTL: 12 * time.Hour})
		application.now = func() time.Time { return now }

		alice := domain.User{ID: domain.NewID(), Username: "alice", PasswordHash: "phc:pw", Role: domain.RoleUser, CreatedAt: now}
		base.users[alice.ID] = alice
		tok, plaintext, err := application.CreateAPIToken(ctx, alice.ID, CreateTokenInput{
			Name:   "Race Token",
			Scopes: []string{"read"},
		})
		if err != nil {
			t.Fatal(err)
		}

		// Simulate a concurrent revoke committing after the initial read and before InTx acquires the write lock.
		store.onBeforeTx = func() {
			revAt := now.Add(time.Second)
			_ = base.RevokeAPIToken(ctx, alice.ID, tok.ID, revAt)
		}

		if _, err := application.AuthenticateAPIToken(ctx, plaintext); !errors.Is(err, domain.ErrUnauthorized) {
			t.Fatalf("AuthenticateAPIToken(concurrent revoke) = %v, want ErrUnauthorized", err)
		}
		if base.apiTokens[tok.ID].LastUsedAt != nil {
			t.Fatalf("expected revoked token last_used_at to remain nil, got %v", base.apiTokens[tok.ID].LastUsedAt)
		}
	})

	t.Run("owner disable committing before last_used_at write rejects auth", func(t *testing.T) {
		base := newFakeStore()
		store := &racingAuthStore{fakeStore: base}
		application := NewWithOptions(store, &fakeHasher{}, Options{ProfileTokenTTL: 12 * time.Hour})
		application.now = func() time.Time { return now }

		alice := domain.User{ID: domain.NewID(), Username: "alice", PasswordHash: "phc:pw", Role: domain.RoleUser, CreatedAt: now}
		base.users[alice.ID] = alice
		tok, plaintext, err := application.CreateAPIToken(ctx, alice.ID, CreateTokenInput{
			Name:   "Race Disable Token",
			Scopes: []string{"read"},
		})
		if err != nil {
			t.Fatal(err)
		}

		store.onBeforeTx = func() {
			disabledAt := now.Add(time.Second)
			u := base.users[alice.ID]
			u.DisabledAt = &disabledAt
			base.users[alice.ID] = u
		}

		if _, err := application.AuthenticateAPIToken(ctx, plaintext); !errors.Is(err, domain.ErrUnauthorized) {
			t.Fatalf("AuthenticateAPIToken(concurrent disable) = %v, want ErrUnauthorized", err)
		}
		if base.apiTokens[tok.ID].LastUsedAt != nil {
			t.Fatalf("expected disabled owner token last_used_at to remain nil, got %v", base.apiTokens[tok.ID].LastUsedAt)
		}
	})
}
