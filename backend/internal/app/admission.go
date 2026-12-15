package app

import (
	"context"
	"fmt"
	"sync"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// busyRetryAfterS is what a refused export is told to wait: about one compile.
const busyRetryAfterS = 5

// admission bounds renders: workers compile at once, and up to queue more wait their turn
// (design 7.3).
type admission struct {
	slots chan struct{}
	queue int

	mu      sync.Mutex
	waiters int
}

func newAdmission(workers, queue int) *admission {
	return &admission{slots: make(chan struct{}, workers), queue: queue}
}

// acquire returns the function that frees the worker slot. It refuses with Busy when the queue
// is full and returns the context's error when the caller gives up while waiting.
func (q *admission) acquire(ctx context.Context) (func(), error) {
	release := func() { <-q.slots }
	select {
	case q.slots <- struct{}{}:
		return release, nil
	default:
	}
	q.mu.Lock()
	if q.waiters >= q.queue {
		q.mu.Unlock()
		return nil, domain.Busy(busyRetryAfterS)
	}
	q.waiters++
	q.mu.Unlock()
	defer func() {
		q.mu.Lock()
		q.waiters--
		q.mu.Unlock()
	}()
	select {
	case q.slots <- struct{}{}:
		return release, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("waiting for a render slot: %w", ctx.Err())
	}
}

func (q *admission) waiting() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.waiters
}
