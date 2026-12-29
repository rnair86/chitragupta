package app

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/rnair86/chitragupta/backend/internal/domain"
)

const admissionTestTimeout = 5 * time.Second

type previewAcquireResult struct {
	lease *previewLease
	err   error
}

type exportAcquireResult struct {
	release func()
	err     error
}

func startPreview(ctx context.Context, q *admission, userID, draftID string) <-chan previewAcquireResult {
	ch := make(chan previewAcquireResult, 1)
	go func() {
		lease, err := q.acquirePreview(ctx, userID, draftID)
		ch <- previewAcquireResult{lease: lease, err: err}
	}()
	return ch
}

func waitPreview(t *testing.T, ch <-chan previewAcquireResult) previewAcquireResult {
	t.Helper()
	select {
	case res := <-ch:
		return res
	case <-time.After(admissionTestTimeout):
		t.Fatal("timed out waiting for preview admission")
		return previewAcquireResult{}
	}
}

func startExport(ctx context.Context, q *admission) <-chan exportAcquireResult {
	ch := make(chan exportAcquireResult, 1)
	go func() {
		release, err := q.acquireExport(ctx)
		ch <- exportAcquireResult{release: release, err: err}
	}()
	return ch
}

func waitExport(t *testing.T, ch <-chan exportAcquireResult) exportAcquireResult {
	t.Helper()
	select {
	case res := <-ch:
		return res
	case <-time.After(admissionTestTimeout):
		t.Fatal("timed out waiting for export admission")
		return exportAcquireResult{}
	}
}

func waitForAdmission(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(admissionTestTimeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

func acquirePreviewOK(t *testing.T, q *admission, userID, draftID string) *previewLease {
	t.Helper()
	lease, err := q.acquirePreview(t.Context(), userID, draftID)
	if err != nil {
		t.Fatalf("acquirePreview(%s, %s): %v", userID, draftID, err)
	}
	if lease == nil {
		t.Fatal("acquirePreview returned a nil lease")
	}
	return lease
}

func previewWaiterCount(q *admission) int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.previewWaiters)
}

func workersInUseCount(q *admission) int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.workersInUse
}

func activePreviewCount(q *admission, userID string) int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.activePreviewsByUser[userID]
}

func draftSlotCount(q *admission) int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.draftSlot)
}

func activePreviewUsers(q *admission) int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.activePreviewsByUser)
}

func draftEntryContext(q *admission, userID, draftID string) context.Context {
	q.mu.Lock()
	defer q.mu.Unlock()
	if entry := q.draftSlot[draftKey{userID: userID, draftID: draftID}]; entry != nil {
		return entry.ctx
	}
	return nil
}

func wantPreviewBusy(t *testing.T, err error) {
	t.Helper()
	de := wantErrorCode(t, err, domain.CodeBusy)
	if de.Message != "Preview queue is full. Try again shortly" {
		t.Errorf("message = %q", de.Message)
	}
	if len(de.Details) != 1 || de.Details[0].RetryAfterS == nil || *de.Details[0].RetryAfterS != busyRetryAfterS {
		t.Errorf("details = %+v, want retry_after_s %d", de.Details, busyRetryAfterS)
	}
}

func assertIdleAdmission(t *testing.T, q *admission) {
	t.Helper()
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.workersInUse != 0 || len(q.exportWaiters) != 0 || len(q.previewWaiters) != 0 ||
		len(q.activePreviewsByUser) != 0 || len(q.draftSlot) != 0 {
		t.Fatalf("leaked admission state: workers=%d exports=%d previews=%d users=%v drafts=%d",
			q.workersInUse, len(q.exportWaiters), len(q.previewWaiters), q.activePreviewsByUser, len(q.draftSlot))
	}
}

func TestExportGetsWorkerBeforeQueuedPreviewsAndIsNotBlockedByPreviewQueue(t *testing.T) {
	q := newAdmission(1, 2) // export queue 2, preview queue max(1, floor(2/2)) = 1
	preview1 := acquirePreviewOK(t, q, "alice", "draft-1")
	preview2Ch := startPreview(t.Context(), q, "alice", "draft-2")
	waitForAdmission(t, "second preview queued", func() bool {
		return previewWaiterCount(q) == 1 && activePreviewCount(q, "alice") == 2
	})
	if got := q.waiting(); got != 0 {
		t.Fatalf("waiting() = %d with only a preview queued, want 0", got)
	}

	_, err := q.acquirePreview(t.Context(), "bob", "draft-3")
	wantPreviewBusy(t, err)
	if activePreviewCount(q, "bob") != 0 {
		t.Fatalf("rejected preview took a slot: %d", activePreviewCount(q, "bob"))
	}

	exportCh := startExport(t.Context(), q)
	waitForAdmission(t, "export queued behind full preview queue", func() bool { return q.waiting() == 1 })
	select {
	case res := <-exportCh:
		t.Fatalf("export returned while worker was busy: %+v", res)
	default:
	}

	preview1.ReleaseWorker()
	exportRes := waitExport(t, exportCh)
	if exportRes.err != nil || exportRes.release == nil {
		t.Fatalf("export admission = %+v, want a worker ahead of the waiting preview", exportRes)
	}
	select {
	case res := <-preview2Ch:
		t.Fatalf("preview acquired the worker before the export: %+v", res)
	default:
	}
	if previewWaiterCount(q) != 1 || q.waiting() != 0 {
		t.Fatalf("after handoff previews=%d exports=%d", previewWaiterCount(q), q.waiting())
	}

	preview1.Done()
	exportRes.release()
	preview2 := waitPreview(t, preview2Ch)
	if preview2.err != nil || preview2.lease == nil {
		t.Fatalf("queued preview = %+v", preview2)
	}
	if err := preview2.lease.Context().Err(); err != nil {
		t.Fatalf("queued preview was cancelled: %v", context.Cause(preview2.lease.Context()))
	}
	preview2.lease.ReleaseWorker()
	preview2.lease.Done()
	waitForAdmission(t, "all admission state released", func() bool {
		return workersInUseCount(q) == 0
	})
	assertIdleAdmission(t, q)
}

func TestPreviewQueueCapacityFloorAndBusyAnswer(t *testing.T) {
	for _, tc := range []struct {
		queue int
		want  int
	}{
		{queue: 1, want: 1},
		{queue: 2, want: 1},
		{queue: 3, want: 1},
		{queue: 4, want: 2},
		{queue: 8, want: 4},
	} {
		q := newAdmission(1, tc.queue)
		if q.previewQueueCap != tc.want {
			t.Errorf("RENDER_QUEUE=%d previewQueueCap = %d, want %d", tc.queue, q.previewQueueCap, tc.want)
		}
	}

	q := newAdmission(1, 1)
	preview1 := acquirePreviewOK(t, q, "alice", "draft-1")
	preview2Ch := startPreview(t.Context(), q, "bob", "draft-2")
	waitForAdmission(t, "one queued preview with RENDER_QUEUE=1", func() bool {
		return previewWaiterCount(q) == 1
	})
	_, err := q.acquirePreview(t.Context(), "carol", "draft-3")
	wantPreviewBusy(t, err)
	if activePreviewCount(q, "carol") != 0 || draftEntryContext(q, "carol", "draft-3") != nil {
		t.Fatal("a busy rejection left preview state behind")
	}

	preview1.ReleaseWorker()
	preview1.Done()
	preview2 := waitPreview(t, preview2Ch)
	if preview2.err != nil || preview2.lease == nil {
		t.Fatalf("queued preview = %+v", preview2)
	}
	preview2.lease.ReleaseWorker()
	preview2.lease.Done()
	waitForAdmission(t, "all slots released", func() bool { return workersInUseCount(q) == 0 })
	assertIdleAdmission(t, q)
}

func TestPerUserPreviewCapIncludesWritingRequest(t *testing.T) {
	q := newAdmission(2, 4)
	preview1 := acquirePreviewOK(t, q, "alice", "draft-1")
	preview2 := acquirePreviewOK(t, q, "alice", "draft-2")
	if got := activePreviewCount(q, "alice"); got != 2 {
		t.Fatalf("active previews = %d, want 2", got)
	}

	// The first request finishes Typst and is now writing its HTTP response: it keeps its slot
	// but no longer owns a worker or the draft slot.
	preview1.ReleaseWorker()
	preview1.ReleaseWorker()
	if got := activePreviewCount(q, "alice"); got != 2 {
		t.Fatalf("active previews after writing started = %d, want 2", got)
	}
	if got := draftSlotCount(q); got != 1 {
		t.Fatalf("draft slots = %d, want only the still-compiling draft", got)
	}
	if got := workersInUseCount(q); got != 1 {
		t.Fatalf("workers in use = %d, want 1", got)
	}

	_, err := q.acquirePreview(t.Context(), "alice", "draft-1")
	wantPreviewBusy(t, err)
	if preview1.Context().Err() != nil {
		t.Fatalf("writing preview was cancelled by a rejected request: %v", context.Cause(preview1.Context()))
	}
	if got := activePreviewCount(q, "alice"); got != 2 || draftSlotCount(q) != 1 {
		t.Fatalf("rejected request changed state: active=%d drafts=%d", got, draftSlotCount(q))
	}

	_, err = q.acquirePreview(t.Context(), "alice", "draft-3")
	wantPreviewBusy(t, err)

	// Done is idempotent and frees the writing request's slot for a new request.
	preview1.Done()
	preview1.Done()
	if got := activePreviewCount(q, "alice"); got != 1 {
		t.Fatalf("active previews after Done = %d, want 1", got)
	}
	preview3 := acquirePreviewOK(t, q, "alice", "draft-1")
	if got := activePreviewCount(q, "alice"); got != 2 {
		t.Fatalf("active previews after replacement request = %d, want 2", got)
	}
	if preview3.Context().Err() != nil {
		t.Fatalf("new preview was cancelled: %v", context.Cause(preview3.Context()))
	}

	preview2.ReleaseWorker()
	preview2.Done()
	preview3.ReleaseWorker()
	preview3.Done()
	waitForAdmission(t, "all slots released", func() bool { return workersInUseCount(q) == 0 })
	assertIdleAdmission(t, q)
}

func TestSupersedingCompilingPreviewTransfersSlotAndCancelsOld(t *testing.T) {
	q := newAdmission(1, 2) // preview queue cap 1
	old := acquirePreviewOK(t, q, "alice", "draft-1")
	newCh := startPreview(t.Context(), q, "alice", "draft-1")
	waitForAdmission(t, "replacement preview queued and old cancelled", func() bool {
		return previewWaiterCount(q) == 1 && errors.Is(context.Cause(old.Context()), errPreviewSuperseded)
	})
	if !errors.Is(context.Cause(old.Context()), errPreviewSuperseded) {
		t.Fatalf("old cause = %v, want errPreviewSuperseded", context.Cause(old.Context()))
	}
	if got := activePreviewCount(q, "alice"); got != 1 {
		t.Fatalf("active previews after ownership transfer = %d, want 1", got)
	}

	old.ReleaseWorker()
	replacement := waitPreview(t, newCh)
	if replacement.err != nil || replacement.lease == nil {
		t.Fatalf("replacement preview = %+v", replacement)
	}
	if context.Cause(replacement.lease.Context()) != nil {
		t.Fatalf("replacement was cancelled: %v", context.Cause(replacement.lease.Context()))
	}
	if got := activePreviewCount(q, "alice"); got != 1 {
		t.Fatalf("active previews after replacement acquired worker = %d, want 1", got)
	}

	// The superseded request still calls Done when its handler unwinds; it must not decrement
	// the slot owned by its replacement.
	old.Done()
	if got := activePreviewCount(q, "alice"); got != 1 {
		t.Fatalf("superseded Done decremented transferred slot: active=%d", got)
	}

	replacement.lease.ReleaseWorker()
	replacement.lease.Done()
	waitForAdmission(t, "all slots released", func() bool { return workersInUseCount(q) == 0 })
	assertIdleAdmission(t, q)
}

func TestSupersedingQueuedPreviewKeepsQueueSlotAndOrder(t *testing.T) {
	q := newAdmission(1, 4) // preview queue cap max(1, floor(4/2)) = 2
	runner := acquirePreviewOK(t, q, "runner", "draft-r")

	firstCh := startPreview(t.Context(), q, "ann", "draft-a")
	waitForAdmission(t, "first queued preview", func() bool { return previewWaiterCount(q) == 1 })
	oldCh := startPreview(t.Context(), q, "alice", "draft-1")
	waitForAdmission(t, "preview queue full with alice second", func() bool {
		return previewWaiterCount(q) == 2 && activePreviewCount(q, "alice") == 1
	})
	oldCtx := draftEntryContext(q, "alice", "draft-1")
	if oldCtx == nil {
		t.Fatal("queued preview has no draft entry")
	}

	// The queue is full, but replacing the queued preview keeps the queue length and its place.
	newCh := startPreview(t.Context(), q, "alice", "draft-1")
	oldRes := waitPreview(t, oldCh)
	if oldRes.lease != nil || oldRes.err == nil {
		t.Fatalf("queued preview = %+v, want superseded error", oldRes)
	}
	if !errors.Is(oldRes.err, domain.ErrConflict) {
		t.Fatalf("superseded err = %v, want it to wrap ErrConflict", oldRes.err)
	}
	de := wantErrorCode(t, oldRes.err, "conflict")
	if de.Message != "Preview was replaced by a newer request" ||
		len(de.Details) != 1 || de.Details[0].Field != "draft_id" ||
		de.Details[0].Message != "preview superseded by a newer request" {
		t.Fatalf("superseded error = %+v", de)
	}
	if !errors.Is(context.Cause(oldCtx), errPreviewSuperseded) {
		t.Fatalf("queued old cause = %v, want errPreviewSuperseded", context.Cause(oldCtx))
	}
	if previewWaiterCount(q) != 2 || activePreviewCount(q, "alice") != 1 {
		t.Fatalf("queue/preview state after replacement: previews=%d active=%d",
			previewWaiterCount(q), activePreviewCount(q, "alice"))
	}

	// The replacement kept its place behind the first queued preview.
	runner.ReleaseWorker()
	first := waitPreview(t, firstCh)
	if first.err != nil || first.lease == nil {
		t.Fatalf("first queued preview = %+v", first)
	}
	select {
	case res := <-newCh:
		t.Fatalf("replacement jumped ahead of the earlier queued preview: %+v", res)
	default:
	}
	first.lease.ReleaseWorker()
	first.lease.Done()
	replacement := waitPreview(t, newCh)
	if replacement.err != nil || replacement.lease == nil {
		t.Fatalf("replacement preview = %+v", replacement)
	}
	if context.Cause(replacement.lease.Context()) != nil {
		t.Fatalf("replacement was cancelled: %v", context.Cause(replacement.lease.Context()))
	}
	runner.Done()
	replacement.lease.ReleaseWorker()
	replacement.lease.Done()
	waitForAdmission(t, "all slots released", func() bool { return workersInUseCount(q) == 0 })
	assertIdleAdmission(t, q)
}

func TestSupersedingCompilingPreviewTakesAFreeWorkerDirectly(t *testing.T) {
	q := newAdmission(2, 4)
	old := acquirePreviewOK(t, q, "alice", "draft-1")
	replacement, err := q.acquirePreview(t.Context(), "alice", "draft-1")
	if err != nil || replacement == nil {
		t.Fatalf("replacement = %+v, %v", replacement, err)
	}
	if !errors.Is(context.Cause(old.Context()), errPreviewSuperseded) {
		t.Fatalf("old cause = %v, want errPreviewSuperseded", context.Cause(old.Context()))
	}
	if context.Cause(replacement.Context()) != nil {
		t.Fatalf("replacement was cancelled: %v", context.Cause(replacement.Context()))
	}
	if got := activePreviewCount(q, "alice"); got != 1 {
		t.Fatalf("active previews = %d, want 1", got)
	}
	if got := workersInUseCount(q); got != 2 {
		t.Fatalf("workers in use = %d, want old compiling beside replacement", got)
	}
	old.ReleaseWorker()
	old.Done()
	if got := activePreviewCount(q, "alice"); got != 1 {
		t.Fatalf("superseded Done decremented the transferred slot: active=%d", got)
	}
	replacement.ReleaseWorker()
	replacement.Done()
	assertIdleAdmission(t, q)
}

func TestSupersedingCompilingPreviewAtUserCapTransfersItsSlot(t *testing.T) {
	q := newAdmission(2, 4) // preview queue cap 2
	old := acquirePreviewOK(t, q, "alice", "draft-1")
	other := acquirePreviewOK(t, q, "alice", "draft-2")
	if got := activePreviewCount(q, "alice"); got != 2 {
		t.Fatalf("active previews = %d, want 2", got)
	}

	replacementCh := startPreview(t.Context(), q, "alice", "draft-1")
	waitForAdmission(t, "replacement queued at user cap", func() bool {
		return previewWaiterCount(q) == 1 && errors.Is(context.Cause(old.Context()), errPreviewSuperseded)
	})
	if got := activePreviewCount(q, "alice"); got != 2 {
		t.Fatalf("active previews during transfer = %d, want 2", got)
	}
	old.ReleaseWorker()
	replacement := waitPreview(t, replacementCh)
	if replacement.err != nil || replacement.lease == nil {
		t.Fatalf("replacement preview = %+v", replacement)
	}
	old.Done()
	if got := activePreviewCount(q, "alice"); got != 2 {
		t.Fatalf("overlapped old Done decremented the transferred slot: active=%d", got)
	}
	replacement.lease.ReleaseWorker()
	replacement.lease.Done()
	if got := activePreviewCount(q, "alice"); got != 1 {
		t.Fatalf("active previews after replacement done = %d, want 1", got)
	}
	other.ReleaseWorker()
	other.Done()
	assertIdleAdmission(t, q)
}

func TestPreviewDoneWithoutReleaseWorkerFreesItsHoldings(t *testing.T) {
	q := newAdmission(1, 2)
	preview := acquirePreviewOK(t, q, "alice", "draft-1")
	preview.Done()
	assertIdleAdmission(t, q)

	ctx, cancel := context.WithCancel(t.Context())
	running, err := q.acquirePreview(ctx, "alice", "draft-1")
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	if !errors.Is(context.Cause(running.Context()), context.Canceled) {
		t.Fatalf("cause = %v, want context.Canceled", context.Cause(running.Context()))
	}
	running.ReleaseWorker()
	running.Done()
	assertIdleAdmission(t, q)
}

func TestCompilingPreviewIsNotSupersededWhenPreviewQueueIsFull(t *testing.T) {
	q := newAdmission(1, 2) // preview queue cap 1
	old := acquirePreviewOK(t, q, "alice", "draft-1")
	otherCh := startPreview(t.Context(), q, "bob", "draft-b")
	waitForAdmission(t, "bob fills the preview queue", func() bool {
		return previewWaiterCount(q) == 1 && activePreviewCount(q, "bob") == 1
	})

	_, err := q.acquirePreview(t.Context(), "alice", "draft-1")
	wantPreviewBusy(t, err)
	if context.Cause(old.Context()) != nil {
		t.Fatalf("old compiling preview was cancelled: %v", context.Cause(old.Context()))
	}
	if got := activePreviewCount(q, "alice"); got != 1 {
		t.Fatalf("active previews for alice = %d, want 1", got)
	}
	if previewWaiterCount(q) != 1 || workersInUseCount(q) != 1 {
		t.Fatalf("scheduler state changed on rejection: previews=%d workers=%d",
			previewWaiterCount(q), workersInUseCount(q))
	}

	old.ReleaseWorker()
	other := waitPreview(t, otherCh)
	if other.err != nil || other.lease == nil {
		t.Fatalf("queued preview = %+v", other)
	}
	old.Done()
	other.lease.ReleaseWorker()
	other.lease.Done()
	waitForAdmission(t, "all slots released", func() bool { return workersInUseCount(q) == 0 })
	assertIdleAdmission(t, q)
}

func TestPreviewCancellationIsScopedPerDraftAndUser(t *testing.T) {
	t.Run("different draft of the same user", func(t *testing.T) {
		q := newAdmission(2, 4)
		first := acquirePreviewOK(t, q, "alice", "draft-1")
		second := acquirePreviewOK(t, q, "alice", "draft-2")
		if context.Cause(first.Context()) != nil || context.Cause(second.Context()) != nil {
			t.Fatalf("one tab cancelled another: first=%v second=%v",
				context.Cause(first.Context()), context.Cause(second.Context()))
		}
		first.ReleaseWorker()
		first.Done()
		if context.Cause(second.Context()) != nil {
			t.Fatalf("other draft cancelled when first finished: %v", context.Cause(second.Context()))
		}
		second.ReleaseWorker()
		second.Done()
		waitForAdmission(t, "all slots released", func() bool { return workersInUseCount(q) == 0 })
		assertIdleAdmission(t, q)
	})

	t.Run("same draft id of another user", func(t *testing.T) {
		q := newAdmission(1, 2)
		alice := acquirePreviewOK(t, q, "alice", "draft-1")
		bobCh := startPreview(t.Context(), q, "bob", "draft-1")
		waitForAdmission(t, "bob queued on the same draft id", func() bool {
			return previewWaiterCount(q) == 1 && activePreviewCount(q, "bob") == 1
		})
		if context.Cause(alice.Context()) != nil {
			t.Fatalf("another user's same draft id cancelled alice: %v", context.Cause(alice.Context()))
		}
		alice.ReleaseWorker()
		bob := waitPreview(t, bobCh)
		if bob.err != nil || bob.lease == nil {
			t.Fatalf("bob preview = %+v", bob)
		}
		if context.Cause(bob.lease.Context()) != nil {
			t.Fatalf("bob preview was cancelled: %v", context.Cause(bob.lease.Context()))
		}
		alice.Done()
		bob.lease.ReleaseWorker()
		bob.lease.Done()
		waitForAdmission(t, "all slots released", func() bool { return workersInUseCount(q) == 0 })
		assertIdleAdmission(t, q)
	})
}

func TestCancelledQueuedPreviewReleasesItsSlotAndQueueSpace(t *testing.T) {
	q := newAdmission(1, 2) // preview queue cap 1
	runner := acquirePreviewOK(t, q, "alice", "draft-1")
	ctx, cancel := context.WithCancel(t.Context())
	waitingCh := startPreview(ctx, q, "bob", "draft-2")
	waitForAdmission(t, "bob queued", func() bool {
		return previewWaiterCount(q) == 1 && activePreviewCount(q, "bob") == 1
	})
	cancel()
	res := waitPreview(t, waitingCh)
	if res.lease != nil || !errors.Is(res.err, context.Canceled) {
		t.Fatalf("cancelled queued preview = %+v, want context.Canceled", res)
	}
	if errors.Is(res.err, domain.ErrConflict) {
		t.Fatalf("client cancellation was reported as superseded: %v", res.err)
	}
	waitForAdmission(t, "cancelled preview cleaned up", func() bool {
		return previewWaiterCount(q) == 0 && activePreviewCount(q, "bob") == 0 &&
			draftEntryContext(q, "bob", "draft-2") == nil
	})
	if context.Cause(runner.Context()) != nil {
		t.Fatalf("cancelling bob cancelled the runner: %v", context.Cause(runner.Context()))
	}

	// The freed queue space and slot are usable again.
	bobCh := startPreview(t.Context(), q, "bob", "draft-2")
	waitForAdmission(t, "freed preview queue space reused", func() bool {
		return previewWaiterCount(q) == 1 && activePreviewCount(q, "bob") == 1
	})
	runner.ReleaseWorker()
	bob := waitPreview(t, bobCh)
	if bob.err != nil || bob.lease == nil {
		t.Fatalf("bob after cancel cleanup = %+v", bob)
	}
	runner.Done()
	bob.lease.ReleaseWorker()
	bob.lease.Done()
	waitForAdmission(t, "all slots released", func() bool { return workersInUseCount(q) == 0 })
	assertIdleAdmission(t, q)
}

func TestExportHandoffRacingCancellationNeverLeaksWorker(t *testing.T) {
	for range 60 {
		q := newAdmission(1, 1)
		release, err := q.acquireExport(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		resultCh := startExport(ctx, q)
		waitForAdmission(t, "export waiter queued", func() bool { return q.waiting() == 1 })

		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			release()
		}()
		go func() {
			defer wg.Done()
			<-start
			cancel()
		}()
		close(start)
		wg.Wait()

		res := waitExport(t, resultCh)
		if res.err != nil {
			if !errors.Is(res.err, context.Canceled) {
				t.Fatalf("waiter err = %v, want context.Canceled", res.err)
			}
		} else {
			if res.release == nil {
				t.Fatal("successful handoff returned no release function")
			}
			res.release()
		}
		waitForAdmission(t, "handoff race cleaned up", func() bool {
			q.mu.Lock()
			defer q.mu.Unlock()
			return q.workersInUse == 0 && len(q.exportWaiters) == 0 && len(q.previewWaiters) == 0
		})
		cancel()

		again, err := q.acquireExport(t.Context())
		if err != nil {
			t.Fatalf("worker leaked after handoff race: %v", err)
		}
		again()
		if got := workersInUseCount(q); got != 0 {
			t.Fatalf("workersInUse = %d after cleanup", got)
		}
	}
}

func TestPreviewHandoffRacingCancellationNeverLeaksSlots(t *testing.T) {
	for range 60 {
		q := newAdmission(1, 1)
		holder := acquirePreviewOK(t, q, "alice", "draft-1")
		ctx, cancel := context.WithCancel(t.Context())
		resultCh := startPreview(ctx, q, "bob", "draft-2")
		waitForAdmission(t, "preview waiter queued", func() bool {
			return previewWaiterCount(q) == 1 && activePreviewCount(q, "bob") == 1
		})

		start := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			holder.ReleaseWorker()
		}()
		go func() {
			defer wg.Done()
			<-start
			cancel()
		}()
		close(start)
		wg.Wait()

		res := waitPreview(t, resultCh)
		if res.err != nil {
			if !errors.Is(res.err, context.Canceled) {
				t.Fatalf("waiter err = %v, want context.Canceled", res.err)
			}
		} else {
			if res.lease == nil {
				t.Fatal("successful handoff returned no lease")
			}
			res.lease.ReleaseWorker()
			res.lease.Done()
		}
		holder.Done()
		waitForAdmission(t, "preview handoff race cleaned up", func() bool {
			return workersInUseCount(q) == 0 && previewWaiterCount(q) == 0 &&
				draftSlotCount(q) == 0 && activePreviewUsers(q) == 0
		})
		cancel()

		again := acquirePreviewOK(t, q, "carol", "draft-3")
		again.ReleaseWorker()
		again.Done()
		assertIdleAdmission(t, q)
	}
}
