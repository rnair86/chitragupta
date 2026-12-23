package app

import (
	"fmt"
	"testing"
	"time"
)

func TestThrottleAllowsBurstAndRefills(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	th := NewThrottle(5, 100, func() time.Time { return now })

	for i := range 5 {
		ok, retry := th.Allow("192.0.2.1")
		if !ok || retry != 0 {
			t.Fatalf("attempt %d: got (%v, %d), want (true, 0)", i+1, ok, retry)
		}
	}

	ok, retry := th.Allow("192.0.2.1")
	if ok || retry != 12 {
		t.Fatalf("6th attempt: got (%v, %d), want (false, 12)", ok, retry)
	}

	now = now.Add(11 * time.Second)
	ok, retry = th.Allow("192.0.2.1")
	if ok || retry != 1 {
		t.Fatalf("after 11s: got (%v, %d), want (false, 1)", ok, retry)
	}

	now = now.Add(1 * time.Second)
	ok, retry = th.Allow("192.0.2.1")
	if !ok || retry != 0 {
		t.Fatalf("after 12s: got (%v, %d), want (true, 0)", ok, retry)
	}
}

func TestThrottleCapSweepsIdleAndPreservesActive(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	th := NewThrottle(5, 3, func() time.Time { return now })

	for i := range 3 {
		if ok, _ := th.Allow(fmt.Sprintf("k%d", i)); !ok {
			t.Fatalf("initial key k%d rejected", i)
		}
	}

	// Capacity full, all buckets active: new key must be refused, active buckets kept.
	if ok, retry := th.Allow("k3"); ok || retry != 12 {
		t.Fatalf("new key at full active capacity = (%v, %d), want (false, 12)", ok, retry)
	}
	// If all active buckets are deeply exhausted (5 attempts -> 60s to full refill),
	// retry_after_s reflects earliest full refill (~60s), not 12s.
	for i := range 3 {
		for range 4 {
			if ok, _ := th.Allow(fmt.Sprintf("k%d", i)); !ok {
				t.Fatalf("exhausting k%d failed", i)
			}
		}
	}
	now = now.Add(2 * time.Second)
	if ok, retry := th.Allow("k3"); ok || retry != 58 {
		t.Fatalf("deeply full capacity = (%v, %d), want (false, 58)", ok, retry)
	}
	if len(th.buckets) != 3 {
		t.Fatalf("buckets = %d, want 3 active buckets preserved", len(th.buckets))
	}

	// Advance 58s: k0, k1, k2 have fully refilled (idle).
	// Keep k0 active by hitting it right before k3 arrives.
	now = now.Add(58 * time.Second)
	if ok, _ := th.Allow("k0"); !ok {
		t.Fatal("k0 should still be allowed")
	}

	// k3 triggers a sweep: k1 and k2 are idle and swept, k0 stays active, k3 is admitted.
	if ok, retry := th.Allow("k3"); !ok || retry != 0 {
		t.Fatalf("k3 after idle sweep = (%v, %d), want (true, 0)", ok, retry)
	}
	if _, exists := th.buckets["k0"]; !exists {
		t.Error("active bucket k0 was evicted")
	}
	if _, exists := th.buckets["k1"]; exists {
		t.Error("idle bucket k1 was not swept")
	}
}

func TestNewThrottleFallsBackToDefaults(t *testing.T) {
	limiter := NewThrottle(0, 0, nil)
	for i := range DefaultLoginRate {
		if allowed, _ := limiter.Allow("k"); !allowed {
			t.Fatalf("request %d refused within the default rate", i+1)
		}
	}
	if allowed, retry := limiter.Allow("k"); allowed || retry < 1 {
		t.Errorf("Allow past the default rate = %v, %d", allowed, retry)
	}
}
