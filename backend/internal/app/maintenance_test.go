package app

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"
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

func TestRunMaintenanceCleansOnEveryTickAndLogsTheOutcome(t *testing.T) {
	for name, c := range map[string]struct {
		interval time.Duration
		fail     bool
		want     string
	}{
		"given interval":   {interval: time.Minute, want: "maintenance cleaned rows"},
		"default interval": {want: "maintenance cleaned rows"},
		"failing store":    {interval: time.Minute, fail: true, want: "maintenance failed"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				store := newFakeStore()
				svc := New(store, &fakeHasher{})
				store.sessions["old"] = domain.Session{ID: "old", ExpiresAt: time.Now().Add(-time.Hour)}
				if c.fail {
					store.faults = &faults{failAt: 1}
				}
				var log bytes.Buffer
				ctx, cancel := context.WithCancel(t.Context())
				done := make(chan struct{})
				go func() {
					defer close(done)
					svc.RunMaintenance(ctx, c.interval, slog.New(slog.NewTextHandler(&log, nil)))
				}()

				time.Sleep(cmp.Or(c.interval, DefaultMaintenanceInterval))
				synctest.Wait()
				cancel()
				<-done

				if !strings.Contains(log.String(), c.want) {
					t.Errorf("log = %q, want %q", log.String(), c.want)
				}
				if _, kept := store.sessions["old"]; kept != c.fail {
					t.Errorf("expired session kept = %v", kept)
				}
			})
		})
	}
}

func TestCleanupStopsWhenItsContextIsDone(t *testing.T) {
	store := newFakeStore()
	store.sessions["old"] = domain.Session{ID: "old", ExpiresAt: time.Unix(0, 0)}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	deleted, err := New(store, &fakeHasher{}).CleanupExpiredSessions(ctx)
	if !errors.Is(err, context.Canceled) || deleted != 0 || len(store.sessions) != 1 {
		t.Errorf("CleanupExpiredSessions = %d, %v with %d sessions left", deleted, err, len(store.sessions))
	}
}
