package app

import (
	"sync"
	"time"
)

const (
	defaultThrottleCapacity = 10_000
	throttleSweepInterval   = time.Second
)

// Throttle is a bounded per-key token-bucket rate limiter implemented with exact duration arithmetic.
// Idle (fully refilled) buckets are swept at most once a second at capacity;
// active buckets are never evicted, and new keys are refused if capacity remains full.
type Throttle struct {
	mu               sync.Mutex
	emissionInterval time.Duration
	burstWindow      time.Duration
	capacity         int
	now              func() time.Time
	lastSweep        time.Time
	earliestIdleAt   time.Time
	buckets          map[string]time.Time // theoretical arrival time (TAT) per key
}

// NewThrottle creates a token-bucket limiter allowing ratePerMin requests per minute per key,
// bounded to capacity keys.
func NewThrottle(ratePerMin, capacity int, now func() time.Time) *Throttle {
	if ratePerMin <= 0 {
		ratePerMin = DefaultLoginRate
	}
	if capacity <= 0 {
		capacity = defaultThrottleCapacity
	}
	if now == nil {
		now = time.Now
	}
	interval := time.Minute / time.Duration(ratePerMin)
	if interval <= 0 {
		interval = time.Nanosecond
	}
	return &Throttle{
		emissionInterval: interval,
		burstWindow:      interval * time.Duration(ratePerMin),
		capacity:         capacity,
		now:              now,
		buckets:          make(map[string]time.Time),
	}
}

// Allow consumes one token for key if available. When denied, retryAfterS is the whole-second
// retry delay (at least 1).
func (t *Throttle) Allow(key string) (allowed bool, retryAfterS int) {
	t.mu.Lock()
	defer t.mu.Unlock()

	now := t.now()
	if tat, ok := t.buckets[key]; ok {
		base := tat
		if now.After(base) {
			base = now
		}
		newTAT := base.Add(t.emissionInterval)
		limit := now.Add(t.burstWindow)
		if newTAT.After(limit) {
			return false, ceilSeconds(newTAT.Sub(limit))
		}
		t.buckets[key] = newTAT
		return true, 0
	}

	if len(t.buckets) >= t.capacity {
		if t.lastSweep.IsZero() || now.Sub(t.lastSweep) >= throttleSweepInterval {
			t.earliestIdleAt = t.sweepLocked(now)
			t.lastSweep = now
		}
		if len(t.buckets) >= t.capacity {
			wait := t.emissionInterval
			if !t.earliestIdleAt.IsZero() {
				if d := t.earliestIdleAt.Sub(now); d > 0 {
					wait = d
				}
			}
			if nextSweep := t.lastSweep.Add(throttleSweepInterval).Sub(now); nextSweep > wait {
				wait = nextSweep
			}
			return false, ceilSeconds(wait)
		}
	}

	t.buckets[key] = now.Add(t.emissionInterval)
	return true, 0
}

func (t *Throttle) sweepLocked(now time.Time) time.Time {
	var earliest time.Time
	for k, tat := range t.buckets {
		if !tat.After(now) {
			delete(t.buckets, k)
			continue
		}
		if earliest.IsZero() || tat.Before(earliest) {
			earliest = tat
		}
	}
	return earliest
}

func ceilSeconds(d time.Duration) int {
	if d <= 0 {
		return 1
	}
	secs := int((d + time.Second - 1) / time.Second)
	return max(1, secs)
}
