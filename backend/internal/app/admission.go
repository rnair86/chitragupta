package app

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

// busyRetryAfterS is what a refused render is told to wait: about one compile.
const busyRetryAfterS = 5

// maxUserPreviews is how many previews one user may hold from admission until its response write
// finishes (design 7.3).
const maxUserPreviews = 2

// errPreviewSuperseded is the cancellation cause of a preview replaced by a newer request for the
// same (user_id, draft_id).
var errPreviewSuperseded = errors.New("preview superseded by a newer request")

type draftKey struct {
	userID  string
	draftID string
}

// previewEntry is one preview request from admission until its response finishes.
type previewEntry struct {
	key    draftKey
	ctx    context.Context
	cancel context.CancelCauseFunc
	ready  chan struct{}

	// The following fields are guarded by admission.mu.
	queued     bool // waiting in previewWaiters
	workerHeld bool // owns one render worker
	writing    bool // Typst finished; request is writing its HTTP response
	slotOwned  bool // owns one activePreviewsByUser slot
}

// exportWaiter is one queued export request waiting for a render worker.
type exportWaiter struct {
	ctx   context.Context
	ready chan struct{}

	// The following fields are guarded by admission.mu.
	queued     bool
	workerHeld bool // a worker has been handed to this waiter
}

// admission bounds renders with a priority scheduler: workers compile at once, exports wait in
// their own queue (RENDER_QUEUE), previews wait in a separate bounded queue, and each user may
// hold at most maxUserPreviews active previews (design 7.3, rest-routes.md section 11.1).
type admission struct {
	maxWorkers      int
	exportQueueCap  int
	previewQueueCap int

	mu                   sync.Mutex
	workersInUse         int
	exportWaiters        []*exportWaiter
	previewWaiters       []*previewEntry
	activePreviewsByUser map[string]int
	draftSlot            map[draftKey]*previewEntry
}

func newAdmission(workers, queue int) *admission {
	workers = max(workers, 1)
	queue = max(queue, 0)
	return &admission{
		maxWorkers:           workers,
		exportQueueCap:       queue,
		previewQueueCap:      max(1, queue/2),
		activePreviewsByUser: make(map[string]int),
		draftSlot:            make(map[draftKey]*previewEntry),
	}
}

// previewLease is one admitted preview's hold on a worker and a per-user preview slot.
type previewLease struct {
	admission *admission
	entry     *previewEntry
}

// Context is the preview's cancellation-scoped context. Superseding the preview cancels it with
// errPreviewSuperseded.
func (l *previewLease) Context() context.Context {
	return l.entry.ctx
}

// ReleaseWorker frees the render worker once Typst finishes and detaches from draftSlot because
// the request is now writing its HTTP response. It is idempotent.
func (l *previewLease) ReleaseWorker() {
	q := l.admission
	e := l.entry
	q.mu.Lock()
	q.finishPreviewWorkerLocked(e)
	q.mu.Unlock()
}

// Done ends the request's hold on the preview worker (if ReleaseWorker was not called) and, only
// when the entry still owns its user slot, decrements activePreviewsByUser. It is idempotent.
func (l *previewLease) Done() {
	q := l.admission
	e := l.entry
	q.mu.Lock()
	q.finishPreviewWorkerLocked(e)
	if e.slotOwned {
		q.removeUserPreviewSlotLocked(e.key.userID)
		e.slotOwned = false
	}
	q.mu.Unlock()
	e.cancel(nil)
}

func (q *admission) finishPreviewWorkerLocked(e *previewEntry) {
	if e.writing {
		return
	}
	e.writing = true
	if q.draftSlot[e.key] == e {
		delete(q.draftSlot, e.key)
	}
	if e.workerHeld {
		e.workerHeld = false
		q.releaseWorkerLocked()
	}
}

// acquireExport waits for a render worker in the export queue. It returns the function that frees
// the worker. It refuses with Busy when the export queue is full and returns the context's error
// when the caller gives up while waiting.
func (q *admission) acquireExport(ctx context.Context) (func(), error) {
	q.mu.Lock()
	if q.workersInUse < q.maxWorkers {
		q.workersInUse++
		q.mu.Unlock()
		return q.workerReleaseOnce(), nil
	}
	if len(q.exportWaiters) >= q.exportQueueCap {
		q.mu.Unlock()
		return nil, domain.Busy(busyRetryAfterS)
	}
	w := &exportWaiter{ctx: ctx, ready: make(chan struct{}), queued: true}
	q.exportWaiters = append(q.exportWaiters, w)
	q.mu.Unlock()

	select {
	case <-w.ready:
		if err := ctx.Err(); err != nil {
			q.mu.Lock()
			if w.workerHeld {
				w.workerHeld = false
				q.releaseWorkerLocked()
			}
			q.mu.Unlock()
			return nil, fmt.Errorf("waiting for a render slot: %w", err)
		}
		return q.workerReleaseOnce(), nil
	case <-ctx.Done():
		q.mu.Lock()
		if w.queued {
			q.removeExportWaiterLocked(w)
		}
		if w.workerHeld {
			w.workerHeld = false
			q.releaseWorkerLocked()
		}
		q.mu.Unlock()
		return nil, fmt.Errorf("waiting for a render slot: %w", ctx.Err())
	}
}

// acquirePreview admits a preview for (userID, draftID). A newer preview for the same key
// supersedes a queued or compiling older one and takes over its user slot. It returns Busy when
// the user already holds maxUserPreviews slots (unless taking over a queued/compiling entry) or
// when no worker is free and the preview queue is full.
func (q *admission) acquirePreview(ctx context.Context, userID, draftID string) (*previewLease, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("waiting for a preview slot: %w", err)
	}
	key := draftKey{userID: userID, draftID: draftID}
	previewCtx, cancel := context.WithCancelCause(ctx)
	e := &previewEntry{key: key, ctx: previewCtx, cancel: cancel, ready: make(chan struct{})}

	q.mu.Lock()
	if err := ctx.Err(); err != nil {
		q.mu.Unlock()
		cancel(nil)
		return nil, fmt.Errorf("waiting for a preview slot: %w", err)
	}
	// A preview in its response-writing phase detaches from draftSlot but keeps its per-user
	// slot until Done, so draftSlot only ever holds a queued or compiling entry.
	old := q.draftSlot[key]

	if old != nil && old.queued {
		// Replace the queued request in place: the queue length and FIFO position stay the same,
		// and the user slot transfers without a second increment.
		index, _ := q.removePreviewWaiterLocked(old)
		old.slotOwned = false
		e.slotOwned = true
		old.cancel(errPreviewSuperseded)
		q.draftSlot[key] = e
		immediate := q.admitPreviewLocked(e, index)
		q.mu.Unlock()
		if immediate {
			return &previewLease{admission: q, entry: e}, nil
		}
		return q.waitPreviewAdmitted(e, cancel)
	}

	if old != nil {
		// The older request is compiling or was just handed a worker. Supersede it only when the
		// replacement can run immediately or wait in the preview queue; otherwise reject the new
		// request without cancelling the old one.
		if q.workersInUse >= q.maxWorkers && len(q.previewWaiters) >= q.previewQueueCap {
			q.mu.Unlock()
			cancel(nil)
			return nil, domain.PreviewBusy(busyRetryAfterS)
		}
		old.slotOwned = false
		e.slotOwned = true
		old.cancel(errPreviewSuperseded)
		q.draftSlot[key] = e
		immediate := q.admitPreviewLocked(e, -1)
		q.mu.Unlock()
		if immediate {
			return &previewLease{admission: q, entry: e}, nil
		}
		return q.waitPreviewAdmitted(e, cancel)
	}

	// A fresh preview needs its own per-user slot and a worker or queue place.
	if q.activePreviewsByUser[userID] >= maxUserPreviews ||
		(q.workersInUse >= q.maxWorkers && len(q.previewWaiters) >= q.previewQueueCap) {
		q.mu.Unlock()
		cancel(nil)
		return nil, domain.PreviewBusy(busyRetryAfterS)
	}
	q.activePreviewsByUser[userID]++
	e.slotOwned = true
	q.draftSlot[key] = e
	immediate := q.admitPreviewLocked(e, -1)
	q.mu.Unlock()
	if immediate {
		return &previewLease{admission: q, entry: e}, nil
	}
	return q.waitPreviewAdmitted(e, cancel)
}

// admitPreviewLocked gives e an idle worker or queues it at index (append when index is below 0).
// It reports whether e already owns a worker.
func (q *admission) admitPreviewLocked(e *previewEntry, index int) bool {
	if q.workersInUse < q.maxWorkers {
		q.workersInUse++
		e.workerHeld = true
		return true
	}
	q.insertPreviewWaiterLocked(e, index)
	return false
}

func (q *admission) waitPreviewAdmitted(e *previewEntry, cancel context.CancelCauseFunc) (*previewLease, error) {
	select {
	case <-e.ready:
		if cause := context.Cause(e.ctx); cause != nil {
			q.mu.Lock()
			q.abandonPreviewLocked(e)
			q.mu.Unlock()
			cancel(nil)
			return nil, previewWaitError(cause)
		}
		return &previewLease{admission: q, entry: e}, nil
	case <-e.ctx.Done():
		cause := context.Cause(e.ctx)
		q.mu.Lock()
		q.abandonPreviewLocked(e)
		q.mu.Unlock()
		cancel(nil)
		return nil, previewWaitError(cause)
	}
}

func previewWaitError(cause error) error {
	if errors.Is(cause, errPreviewSuperseded) {
		return domain.PreviewSuperseded()
	}
	if cause == nil {
		cause = context.Canceled
	}
	return fmt.Errorf("waiting for a preview slot: %w", cause)
}

// abandonPreviewLocked removes all holdings of a preview that never received a lease (or was
// handed a worker just as it was cancelled). It is idempotent.
func (q *admission) abandonPreviewLocked(e *previewEntry) {
	if e.queued {
		q.removePreviewWaiterLocked(e)
	}
	if e.workerHeld {
		e.workerHeld = false
		q.releaseWorkerLocked()
	}
	if q.draftSlot[e.key] == e {
		delete(q.draftSlot, e.key)
	}
	if e.slotOwned {
		q.removeUserPreviewSlotLocked(e.key.userID)
		e.slotOwned = false
	}
}

func (q *admission) removeUserPreviewSlotLocked(userID string) {
	n := q.activePreviewsByUser[userID] - 1
	if n <= 0 {
		delete(q.activePreviewsByUser, userID)
		return
	}
	q.activePreviewsByUser[userID] = n
}

func (q *admission) workerReleaseOnce() func() {
	return sync.OnceFunc(func() {
		q.mu.Lock()
		q.releaseWorkerLocked()
		q.mu.Unlock()
	})
}

// releaseWorkerLocked hands the freed worker to the oldest waiting export first, then to the
// oldest waiting preview, or returns it to the idle pool. The caller holds q.mu.
func (q *admission) releaseWorkerLocked() {
	if q.handOffExportLocked() {
		return
	}
	if q.handOffPreviewLocked() {
		return
	}
	q.workersInUse--
}

func (q *admission) handOffExportLocked() bool {
	for len(q.exportWaiters) > 0 {
		w := q.exportWaiters[0]
		q.exportWaiters = q.exportWaiters[1:]
		if !w.queued {
			continue
		}
		w.queued = false
		if w.ctx.Err() != nil {
			// The waiter is already cancelled; it cleans itself up when it wakes.
			continue
		}
		w.workerHeld = true
		close(w.ready)
		return true
	}
	return false
}

func (q *admission) handOffPreviewLocked() bool {
	for len(q.previewWaiters) > 0 {
		e := q.previewWaiters[0]
		q.previewWaiters = q.previewWaiters[1:]
		if !e.queued {
			continue
		}
		e.queued = false
		if e.ctx.Err() != nil {
			q.abandonPreviewLocked(e)
			continue
		}
		e.workerHeld = true
		close(e.ready)
		return true
	}
	return false
}

func (q *admission) removeExportWaiterLocked(w *exportWaiter) {
	for i, cur := range q.exportWaiters {
		if cur == w {
			copy(q.exportWaiters[i:], q.exportWaiters[i+1:])
			q.exportWaiters[len(q.exportWaiters)-1] = nil
			q.exportWaiters = q.exportWaiters[:len(q.exportWaiters)-1]
			break
		}
	}
	w.queued = false
}

func (q *admission) removePreviewWaiterLocked(e *previewEntry) (int, bool) {
	for i, cur := range q.previewWaiters {
		if cur == e {
			copy(q.previewWaiters[i:], q.previewWaiters[i+1:])
			q.previewWaiters[len(q.previewWaiters)-1] = nil
			q.previewWaiters = q.previewWaiters[:len(q.previewWaiters)-1]
			e.queued = false
			return i, true
		}
	}
	e.queued = false
	return -1, false
}

func (q *admission) insertPreviewWaiterLocked(e *previewEntry, index int) {
	e.queued = true
	if index < 0 || index > len(q.previewWaiters) {
		q.previewWaiters = append(q.previewWaiters, e)
		return
	}
	q.previewWaiters = append(q.previewWaiters, nil)
	copy(q.previewWaiters[index+1:], q.previewWaiters[index:])
	q.previewWaiters[index] = e
}

// waiting returns how many exports are waiting for a worker (previews have their own queue).
func (q *admission) waiting() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.exportWaiters)
}
