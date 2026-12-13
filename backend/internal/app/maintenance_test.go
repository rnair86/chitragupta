package app

import (
	"fmt"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

func TestCleanupExpiredSessionsBatchesUntilExhausted(t *testing.T) {
	store := newFakeStore()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	application := New(store, &fakeHasher{})
	application.now = func() time.Time { return now }
	ctx := t.Context()

	// Seed 1,120 expired sessions (requires 3 transactions of 500, 500, 120) and 3 live sessions.
	for i := range 1120 {
		_ = store.CreateSession(ctx, domain.Session{
			ID:        fmt.Sprintf("exp-%d", i),
			UserID:    "u1",
			TokenHash: fmt.Sprintf("h-exp-%d", i),
			ExpiresAt: now.Add(-time.Second),
			CreatedAt: now.Add(-time.Hour),
		})
	}
	for i := range 3 {
		_ = store.CreateSession(ctx, domain.Session{
			ID:        fmt.Sprintf("live-%d", i),
			UserID:    "u1",
			TokenHash: fmt.Sprintf("h-live-%d", i),
			ExpiresAt: now.Add(time.Hour),
			CreatedAt: now,
		})
	}

	deleted, err := application.CleanupExpiredSessions(ctx)
	if err != nil {
		t.Fatalf("CleanupExpiredSessions: %v", err)
	}
	if deleted != 1120 {
		t.Errorf("deleted = %d, want 1120", deleted)
	}
	if len(store.sessions) != 3 {
		t.Errorf("remaining sessions = %d, want 3 live sessions", len(store.sessions))
	}
}
