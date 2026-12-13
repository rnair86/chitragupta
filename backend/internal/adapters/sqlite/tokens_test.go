package sqlite_test

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/adapters/sqlite"
	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func TestAPITokenRepository(t *testing.T) {
	ctx := t.Context()
	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "tokens.db"), sqlite.Options{BusyTimeoutMS: 5000, Readers: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	base := time.Date(2026, 12, 12, 18, 0, 0, 0, time.UTC)
	userA := domain.User{ID: domain.NewID(), Username: "alice", PasswordHash: "hash", Role: domain.RoleUser, CreatedAt: base}
	userB := domain.User{ID: domain.NewID(), Username: "bob", PasswordHash: "hash", Role: domain.RoleUser, CreatedAt: base}
	if err := store.InTx(ctx, func(tx domain.Tx) error {
		if err := tx.CreateUser(ctx, userA); err != nil {
			return err
		}
		return tx.CreateUser(ctx, userB)
	}); err != nil {
		t.Fatal(err)
	}

	expA2 := base.Add(24 * time.Hour)
	tokA1 := domain.APIToken{
		ID:        domain.NewID(),
		UserID:    userA.ID,
		Name:      "First",
		TokenHash: domain.HashAPIToken("cgt_token_a1"),
		Scopes:    []domain.TokenScope{domain.ScopeRead, domain.ScopeDocumentsWrite},
		CreatedAt: base,
	}
	tokA2 := domain.APIToken{
		ID:        domain.NewID(),
		UserID:    userA.ID,
		Name:      "Importer",
		TokenHash: domain.HashAPIToken("cgt_token_a2"),
		Scopes:    []domain.TokenScope{domain.ScopeRead, domain.ScopeProfileWrite},
		ExpiresAt: &expA2,
		CreatedAt: base.Add(time.Minute),
	}
	tokB1 := domain.APIToken{
		ID:        domain.NewID(),
		UserID:    userB.ID,
		Name:      "Bob Token",
		TokenHash: domain.HashAPIToken("cgt_token_b1"),
		Scopes:    []domain.TokenScope{domain.ScopeRead},
		CreatedAt: base,
	}

	if err := store.InTx(ctx, func(tx domain.Tx) error {
		if err := tx.CreateAPIToken(ctx, tokA1); err != nil {
			return err
		}
		if err := tx.CreateAPIToken(ctx, tokA2); err != nil {
			return err
		}
		return tx.CreateAPIToken(ctx, tokB1)
	}); err != nil {
		t.Fatalf("creating api tokens: %v", err)
	}

	// Duplicate hash returns ErrConflict.
	dupErr := store.InTx(ctx, func(tx domain.Tx) error {
		dup := tokA1
		dup.ID = domain.NewID()
		return tx.CreateAPIToken(ctx, dup)
	})
	if !errors.Is(dupErr, domain.ErrConflict) {
		t.Fatalf("duplicate token_hash error = %v, want ErrConflict", dupErr)
	}

	// ListAPITokens is caller-scoped and ordered newest-first.
	listA, err := store.ListAPITokens(ctx, userA.ID)
	if err != nil {
		t.Fatalf("ListAPITokens(userA): %v", err)
	}
	if len(listA) != 2 || listA[0].ID != tokA2.ID || listA[1].ID != tokA1.ID {
		t.Fatalf("ListAPITokens(userA) = %+v, want [tokA2, tokA1]", listA)
	}
	if !slices.Equal(listA[0].Scopes, tokA2.Scopes) || listA[0].ExpiresAt == nil || !listA[0].ExpiresAt.Equal(expA2) {
		t.Fatalf("tokA2 fields mismatch: %+v", listA[0])
	}
	if listA[1].ExpiresAt != nil || listA[1].LastUsedAt != nil {
		t.Fatalf("tokA1 expected nil expires_at and last_used_at: %+v", listA[1])
	}

	// Digest lookup finds the token and rejects unknown hashes.
	found, err := store.APITokenByHash(ctx, tokA1.TokenHash)
	if err != nil || found.ID != tokA1.ID || found.UserID != userA.ID {
		t.Fatalf("APITokenByHash(tokA1) = (%+v, %v)", found, err)
	}
	if _, err := store.APITokenByHash(ctx, domain.HashAPIToken("cgt_unknown")); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("APITokenByHash(unknown) = %v, want ErrNotFound", err)
	}

	// TouchAPITokenLastUsed writes once and throttles updates within 1 minute.
	t1 := base.Add(5 * time.Minute)
	if err := store.InTx(ctx, func(tx domain.Tx) error {
		return tx.TouchAPITokenLastUsed(ctx, tokA1.ID, t1)
	}); err != nil {
		t.Fatalf("first touch: %v", err)
	}
	t2 := t1.Add(30 * time.Second)
	if err := store.InTx(ctx, func(tx domain.Tx) error {
		return tx.TouchAPITokenLastUsed(ctx, tokA1.ID, t2)
	}); err != nil {
		t.Fatalf("throttled touch: %v", err)
	}
	afterThrottled, err := store.APITokenByHash(ctx, tokA1.TokenHash)
	if err != nil || afterThrottled.LastUsedAt == nil || !afterThrottled.LastUsedAt.Equal(t1) {
		t.Fatalf("expected throttled last_used_at=%v, got %+v (%v)", t1, afterThrottled.LastUsedAt, err)
	}
	t3 := t1.Add(time.Minute)
	if err := store.InTx(ctx, func(tx domain.Tx) error {
		return tx.TouchAPITokenLastUsed(ctx, tokA1.ID, t3)
	}); err != nil {
		t.Fatalf("post-throttle touch: %v", err)
	}
	afterMinute, err := store.APITokenByHash(ctx, tokA1.TokenHash)
	if err != nil || afterMinute.LastUsedAt == nil || !afterMinute.LastUsedAt.Equal(t3) {
		t.Fatalf("expected updated last_used_at=%v, got %+v (%v)", t3, afterMinute.LastUsedAt, err)
	}

	// Cross-user revoke fails with ErrNotFound and leaves token active.
	crossErr := store.InTx(ctx, func(tx domain.Tx) error {
		return tx.RevokeAPIToken(ctx, userB.ID, tokA1.ID, t3)
	})
	if !errors.Is(crossErr, domain.ErrNotFound) {
		t.Fatalf("cross-user revoke = %v, want ErrNotFound", crossErr)
	}

	// Owner revoke hides token from ListAPITokens while keeping RevokedAt visible on digest lookup.
	revokeAt := base.Add(10 * time.Minute)
	if err := store.InTx(ctx, func(tx domain.Tx) error {
		return tx.RevokeAPIToken(ctx, userA.ID, tokA1.ID, revokeAt)
	}); err != nil {
		t.Fatalf("owner revoke: %v", err)
	}
	listAfterRevoke, err := store.ListAPITokens(ctx, userA.ID)
	if err != nil || len(listAfterRevoke) != 1 || listAfterRevoke[0].ID != tokA2.ID {
		t.Fatalf("ListAPITokens after revoke = %+v (%v), want [tokA2]", listAfterRevoke, err)
	}
	revokedRow, err := store.APITokenByHash(ctx, tokA1.TokenHash)
	if err != nil || revokedRow.RevokedAt == nil || !revokedRow.RevokedAt.Equal(revokeAt) {
		t.Fatalf("revoked digest lookup = (%+v, %v), want revoked_at=%v", revokedRow, err, revokeAt)
	}
	secondRevokeErr := store.InTx(ctx, func(tx domain.Tx) error {
		return tx.RevokeAPIToken(ctx, userA.ID, tokA1.ID, revokeAt.Add(time.Second))
	})
	if !errors.Is(secondRevokeErr, domain.ErrNotFound) {
		t.Fatalf("second revoke = %v, want ErrNotFound", secondRevokeErr)
	}
	// TouchAPITokenLastUsed must not mutate last_used_at on a revoked token.
	afterRevokeTouch := revokeAt.Add(5 * time.Minute)
	if err := store.InTx(ctx, func(tx domain.Tx) error {
		return tx.TouchAPITokenLastUsed(ctx, tokA1.ID, afterRevokeTouch)
	}); err != nil {
		t.Fatalf("touch on revoked token: %v", err)
	}
	revokedAfterTouch, err := store.APITokenByHash(ctx, tokA1.TokenHash)
	if err != nil || revokedAfterTouch.LastUsedAt == nil || !revokedAfterTouch.LastUsedAt.Equal(t3) {
		t.Fatalf("revoked token last_used_at mutated to %+v, want %v (%v)", revokedAfterTouch.LastUsedAt, t3, err)
	}

	// DeleteUserAPITokens removes only userA's rows.
	if err := store.InTx(ctx, func(tx domain.Tx) error {
		return tx.DeleteUserAPITokens(ctx, userA.ID)
	}); err != nil {
		t.Fatalf("DeleteUserAPITokens(userA): %v", err)
	}
	if _, err := store.APITokenByHash(ctx, tokA1.TokenHash); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected userA token deleted, got %v", err)
	}
	if _, err := store.APITokenByHash(ctx, tokB1.TokenHash); err != nil {
		t.Fatalf("expected userB token preserved, got %v", err)
	}
}
