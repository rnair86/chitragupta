package app

import (
	"context"
	"encoding/base64"
	"errors"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

type countingStore struct {
	*fakeStore
	updateExpiryCalls int
}

func (c *countingStore) InTx(ctx context.Context, fn func(domain.Tx) error) error {
	return c.fakeStore.InTx(ctx, func(tx domain.Tx) error {
		return fn(&countingTx{Tx: tx, parent: c})
	})
}

type countingTx struct {
	domain.Tx
	parent *countingStore
}

func (c *countingTx) UpdateSessionExpiry(ctx context.Context, sessionID string, expiresAt time.Time) error {
	c.parent.updateExpiryCalls++
	return c.Tx.UpdateSessionExpiry(ctx, sessionID, expiresAt)
}

func TestLoginSessionLifecycleAndRenewal(t *testing.T) {
	baseStore := newFakeStore()
	store := &countingStore{fakeStore: baseStore}
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

	application := NewWithOptions(store, &fakeHasher{}, Options{
		SessionTTL: 720 * time.Hour,
		LoginRate:  5,
	})
	application.now = func() time.Time { return now }
	ctx := t.Context()

	if _, _, err := application.BootstrapAdmin(ctx, func() (string, string) {
		return "admin", "correct-horse-battery"
	}); err != nil {
		t.Fatal(err)
	}

	res, err := application.Login(ctx, "192.0.2.10", "admin", "correct-horse-battery")
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	raw, err := base64.RawURLEncoding.DecodeString(res.Token)
	if err != nil || len(raw) != 32 {
		t.Fatalf("token decoded len = %d, err = %v, want 32 raw bytes", len(raw), err)
	}
	stored, err := store.SessionByTokenHash(ctx, hashSessionToken(res.Token))
	if err != nil {
		t.Fatalf("stored session lookup: %v", err)
	}
	if stored.TokenHash == res.Token || len(stored.TokenHash) != 64 {
		t.Errorf("stored token_hash = %q, want 64-char SHA-256 hex", stored.TokenHash)
	}

	// Repeat requests within the first 24h must NOT renew or write.
	for _, advance := range []time.Duration{time.Minute, 12 * time.Hour, 11 * time.Hour} {
		now = now.Add(advance)
		auth, err := application.AuthenticateSession(ctx, res.Token)
		if err != nil {
			t.Fatalf("AuthenticateSession(+%v): %v", advance, err)
		}
		if auth.Renewed {
			t.Errorf("session renewed early at %v", now)
		}
	}
	if store.updateExpiryCalls != 0 {
		t.Errorf("UpdateSessionExpiry called %d times inside non-renewal window, want 0", store.updateExpiryCalls)
	}

	// Past 24h (remaining < 720h - 24h = 696h): renews once, then subsequent calls do not write.
	now = now.Add(2 * time.Hour)
	auth, err := application.AuthenticateSession(ctx, res.Token)
	if err != nil {
		t.Fatalf("AuthenticateSession(renewal): %v", err)
	}
	if !auth.Renewed {
		t.Error("expected session renewal once remaining fell below threshold")
	}
	if store.updateExpiryCalls != 1 {
		t.Errorf("UpdateSessionExpiry calls = %d, want 1", store.updateExpiryCalls)
	}

	// Immediate repeat request does not write again.
	now = now.Add(time.Minute)
	auth2, err := application.AuthenticateSession(ctx, res.Token)
	if err != nil {
		t.Fatalf("AuthenticateSession(post-renewal): %v", err)
	}
	if auth2.Renewed || store.updateExpiryCalls != 1 {
		t.Errorf("post-renewal renewed=%v calls=%d, want false and 1", auth2.Renewed, store.updateExpiryCalls)
	}

	// Logout revokes only this session.
	if err := application.Logout(ctx, auth2.Session.ID); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	if _, err := application.AuthenticateSession(ctx, res.Token); !errors.Is(err, domain.ErrUnauthorized) {
		t.Errorf("AuthenticateSession after logout = %v, want ErrUnauthorized", err)
	}
}

func TestLoginRejectionsAndThrottleOrder(t *testing.T) {
	store := newFakeStore()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	application := NewWithOptions(store, &fakeHasher{}, Options{
		SessionTTL: 2 * time.Hour,
		LoginRate:  2,
	})
	application.now = func() time.Time { return now }
	ctx := t.Context()

	if _, _, err := application.BootstrapAdmin(ctx, func() (string, string) {
		return "admin", "correct-horse-battery"
	}); err != nil {
		t.Fatal(err)
	}

	// Bad username is invalid_input and does not consume throttle tokens.
	_, err := application.Login(ctx, "192.0.2.1", "Admin", "correct-horse-battery")
	var domErr *domain.Error
	if !errors.As(err, &domErr) || domErr.Code != "invalid_input" {
		t.Fatalf("uppercase username err = %v, want invalid_input", err)
	}

	// Short non-empty password is NOT rejected as invalid_input; returns ErrUnauthorized.
	if _, err := application.Login(ctx, "192.0.2.1", "admin", "x"); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("short wrong password err = %v, want ErrUnauthorized", err)
	}
	// Second failed attempt from same IP consumes IP bucket (rate=2) and username bucket.
	if _, err := application.Login(ctx, "192.0.2.1", "nobody", "wrong"); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("unknown user err = %v, want ErrUnauthorized", err)
	}

	// Third attempt from same IP is throttled by IP bucket BEFORE username bucket is consumed.
	_, err = application.Login(ctx, "192.0.2.1", "admin", "correct-horse-battery")
	if !errors.As(err, &domErr) || domErr.Code != "rate_limited" || len(domErr.Details) != 1 || domErr.Details[0].RetryAfterS == nil || *domErr.Details[0].RetryAfterS < 1 {
		t.Fatalf("throttled IP err = %#v, want rate_limited with retry_after_s", err)
	}

	// Different IP can still log in as admin (only 1 token was used on admin's username bucket).
	if _, err := application.Login(ctx, "192.0.2.2", "admin", "correct-horse-battery"); err != nil {
		t.Fatalf("login from second IP should succeed because IP throttle fired first: %v", err)
	}

	// Now admin's username bucket is exhausted (2/2), so a third IP is throttled by username.
	_, err = application.Login(ctx, "192.0.2.3", "admin", "correct-horse-battery")
	if !errors.As(err, &domErr) || domErr.Code != "rate_limited" {
		t.Fatalf("throttled username err = %v, want rate_limited", err)
	}
}

func TestShortSessionTTLRenewalThreshold(t *testing.T) {
	store := newFakeStore()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	application := NewWithOptions(store, &fakeHasher{}, Options{
		SessionTTL: 4 * time.Hour, // threshold = 4h - min(24h, 2h) = 2h
	})
	application.now = func() time.Time { return now }
	ctx := t.Context()

	_, _, _ = application.BootstrapAdmin(ctx, func() (string, string) {
		return "admin", "correct-horse-battery"
	})
	res, err := application.Login(ctx, "192.0.2.1", "admin", "correct-horse-battery")
	if err != nil {
		t.Fatal(err)
	}

	// After 1h59m (remaining 2h01m >= 2h): no renewal.
	now = now.Add(119 * time.Minute)
	auth, err := application.AuthenticateSession(ctx, res.Token)
	if err != nil || auth.Renewed {
		t.Fatalf("at 119m: renewed=%v err=%v, want false, nil", auth.Renewed, err)
	}

	// After 2h01m (remaining 1h59m < 2h): renewed.
	now = now.Add(2 * time.Minute)
	auth, err = application.AuthenticateSession(ctx, res.Token)
	if err != nil || !auth.Renewed {
		t.Fatalf("at 121m: renewed=%v err=%v, want true, nil", auth.Renewed, err)
	}

	// Expired session is rejected.
	now = now.Add(5 * time.Hour)
	if _, err := application.AuthenticateSession(ctx, res.Token); !errors.Is(err, domain.ErrUnauthorized) {
		t.Errorf("expired session err = %v, want ErrUnauthorized", err)
	}
}

type verifyCountingHasher struct {
	fakeHasher
	verifyCalls int
}

func (h *verifyCountingHasher) Verify(ctx context.Context, password, encodedHash string) (bool, error) {
	h.verifyCalls++
	return h.fakeHasher.Verify(ctx, password, encodedHash)
}

func TestLoginTimingParityAndDisabledAccount(t *testing.T) {
	store := newFakeStore()
	hasher := &verifyCountingHasher{}
	application := NewWithOptions(store, hasher, Options{LoginRate: 10})
	ctx := t.Context()

	disabledAt := time.Now().UTC()
	disabledUser := domain.User{
		ID: domain.NewID(), Username: "disabled", PasswordHash: "phc:secret-password-123",
		Role: domain.RoleUser, DisabledAt: &disabledAt, CreatedAt: disabledAt,
	}
	_ = store.CreateUser(ctx, disabledUser)

	// Unknown user still invokes Verify (dummy hash) to avoid timing enumeration.
	if _, err := application.Login(ctx, "192.0.2.1", "nonexistent", "wrong"); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("unknown user err = %v, want ErrUnauthorized", err)
	}
	if hasher.verifyCalls != 1 {
		t.Errorf("verifyCalls after unknown user = %d, want 1", hasher.verifyCalls)
	}

	// Disabled user returns ErrUnauthorized and also invokes Verify.
	if _, err := application.Login(ctx, "192.0.2.1", "disabled", "secret-password-123"); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("disabled user err = %v, want ErrUnauthorized", err)
	}
	if hasher.verifyCalls != 2 {
		t.Errorf("verifyCalls after disabled user = %d, want 2", hasher.verifyCalls)
	}

	// Empty password is not rejected as 400; it returns ErrUnauthorized.
	if _, err := application.Login(ctx, "192.0.2.1", "disabled", ""); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("empty password err = %v, want ErrUnauthorized", err)
	}

	// Disabled user with an existing live session is rejected by AuthenticateSession.
	rawTok := "live-token-for-disabled-user"
	_ = store.CreateSession(ctx, domain.Session{
		ID: domain.NewID(), UserID: disabledUser.ID, TokenHash: hashSessionToken(rawTok),
		ExpiresAt: time.Now().UTC().Add(time.Hour), CreatedAt: time.Now().UTC(),
	})
	if _, err := application.AuthenticateSession(ctx, rawTok); !errors.Is(err, domain.ErrUnauthorized) {
		t.Errorf("AuthenticateSession(disabled user) = %v, want ErrUnauthorized", err)
	}
}
