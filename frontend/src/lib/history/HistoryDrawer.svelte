<script lang="ts">
  import { goto, invalidateAll } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { tick, untrack } from 'svelte';
  import {
    MEMBER_CONFLICT_NOTICE,
    type ApiError,
    createApiClient,
    isMemberConflict,
    isPasswordChangeGate,
    type ProfileSnapshot,
    type RevisionList,
    type RevisionSummary
  } from '#lib/api/client.ts';
  import {
    appendRevisions,
    groupRevisionBursts,
    mergeFirstPage,
    type RevisionBurst
  } from './burst.ts';
  import { applyKnownCheckpoints, mergeCheckpoints, type Checkpoint } from './checkpoints.ts';
  import { diffProfileSnapshots, type SnapshotDiff } from './diff.ts';
  import RestoreDialog from './RestoreDialog.svelte';
  import SnapshotDiffView from './SnapshotDiffView.svelte';

  type Problem = 'error' | 'member' | 'session' | null;
  type Refusal = 'gate' | 'member' | 'session' | null;
  type PageResult = { page: RevisionList } | { problem: 'error' | 'member' | 'session' };
  type SnapshotResult = { snapshot: ProfileSnapshot } | { problem: 'error' | 'member' | 'session' };
  type CompareState =
    | { status: 'idle' }
    | { status: 'loading' }
    | { status: 'error' }
    | { status: 'ready'; diff: SnapshotDiff };

  // refreshKey changes after a profile save completes.
  let {
    memberId,
    refreshKey = 0,
    onrestored
  }: { memberId: string; refreshKey?: number; onrestored?: () => void } = $props();

  let dialog = $state<HTMLDialogElement | null>(null);
  let trigger = $state<HTMLButtonElement | null>(null);
  let revisions = $state<RevisionSummary[]>([]);
  let nextBeforeVersion = $state<number | null>(null);
  let loading = $state(false);
  let loadingMore = $state(false);
  // Rows held from an earlier view stay hidden until the active member is confirmed again.
  let validated = $state(false);
  let initialProblem = $state<Problem>(null);
  let moreProblem = $state(false);
  let selectedRevisionId = $state<string | null>(null);
  let expanded = $state<Record<string, boolean>>({});
  let view = $state<'list' | 'compare'>('list');
  // 'latest' follows the newest revision; '' means no second revision has been chosen yet.
  let compareTarget = $state('latest');
  let compare = $state<CompareState>({ status: 'idle' });
  let compareHeading = $state<HTMLElement | null>(null);
  let compareButton = $state<HTMLButtonElement | null>(null);
  // Revisions never change, so a fetched snapshot is reused until the drawer asks the server again.
  let snapshots: Record<string, ProfileSnapshot> = {};
  let compareSeq = 0;
  // Each request takes a number; only the newest may write state, redirect or close the dialog.
  let requestSeq = 0;
  let seenRefreshKey = untrack(() => refreshKey);
  // Naming a checkpoint: the form belongs to the selected revision and closes when that changes.
  let naming = $state(false);
  let checkpointName = $state('');
  let checkpointError = $state<string | null>(null);
  let checkpointSaving = $state(false);
  let checkpointNotice = $state<string | null>(null);
  let checkpointInput = $state<HTMLInputElement | null>(null);
  let nameButton = $state<HTMLButtonElement | null>(null);
  let checkpointSeq = 0;
  // Restoring: the dialog belongs to the revision chosen when it opened.
  let restoreTarget = $state<RevisionSummary | null>(null);
  let restoreButton = $state<HTMLButtonElement | null>(null);
  let restoreNotice = $state<string | null>(null);
  // Checkpoints this view wrote, per revision. A list response that left the server before a write
  // committed would otherwise erase its badge, and one that already carries it must not list it twice.
  let knownCheckpoints: Record<string, Checkpoint[]> = {};
  // Bumped when held rows are dropped (another account or an ended session), so a late write answer
  // for the old view is ignored. Closing and reopening for the same member keeps it valid: a 201 is a
  // fact about the server whichever drawer lifecycle receives it.
  let epoch = 0;
  // Bumped on every open and close, so a late password-gate answer never redirects from a closed drawer.
  let lifecycle = 0;

  const bursts = $derived(groupRevisionBursts(revisions));
  const latest = $derived(revisions[0] ?? null);
  const selected = $derived(revisions.find((r) => r.id === selectedRevisionId) ?? null);
  const target = $derived(
    compareTarget === 'latest' ? latest : (revisions.find((r) => r.id === compareTarget) ?? null)
  );
  // The lower version is always Older, whichever one the member picked first.
  const pair = $derived(
    selected && target && selected.id !== target.id
      ? selected.version < target.version
        ? { older: selected, newer: target }
        : { older: target, newer: selected }
      : null
  );
  const pickerOptions = $derived(
    revisions.filter((r) => r.id !== selectedRevisionId && r.id !== latest?.id)
  );
  const stamp = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' });

  $effect(() => {
    const key = refreshKey;
    untrack(() => {
      if (key === seenRefreshKey) return;
      seenRefreshKey = key;
      // A save finished while History is open: ask again, which also retires any older request.
      if (dialog?.open) void loadFirst();
    });
  });

  function discardHeldHistory() {
    // The held list may belong to another account or an ended session; never show it again.
    revisions = [];
    nextBeforeVersion = null;
    selectedRevisionId = null;
    expanded = {};
    validated = false;
    // Snapshots fetched under the old account must never be shown again.
    snapshots = {};
    knownCheckpoints = {};
    restoreTarget = null;
    restoreNotice = null;
    epoch++;
    compareSeq++;
    compare = { status: 'idle' };
    view = 'list';
    resetNaming();
  }

  function resetNaming() {
    // Retires an in-flight request so a late answer cannot reopen or edit anything.
    checkpointSeq++;
    naming = false;
    checkpointName = '';
    checkpointError = null;
    checkpointSaving = false;
    checkpointNotice = null;
  }

  // One reading of the refusals every drawer request treats alike: the password gate, a refused
  // account check (409 member) and an ended session. Check it before any other status.
  function refusal(status: number, error: ApiError | undefined): Refusal {
    if (isPasswordChangeGate(status, error)) return 'gate';
    if (isMemberConflict(status, error)) return 'member';
    return status === 401 ? 'session' : null;
  }

  // Returns null when this request was superseded or a redirect took over.
  async function request(beforeVersion: number | null, seq: number): Promise<PageResult | null> {
    let result: PageResult;
    let gate = false;
    try {
      const { data, error, response } = await createApiClient(undefined, memberId).GET(
        '/api/v1/profile/revisions',
        { params: { query: beforeVersion === null ? {} : { before_version: beforeVersion } } }
      );
      if (seq !== requestSeq) return null;
      const refused = refusal(response.status, error);
      gate = refused === 'gate';
      if (refused === 'member' || refused === 'session') result = { problem: refused };
      else if (!response.ok || !data) result = { problem: 'error' };
      else result = { page: data };
    } catch {
      if (seq !== requestSeq) return null;
      result = { problem: 'error' };
    }
    if (gate) {
      dialog?.close();
      await goto(resolve('/change-password'));
      return null;
    }
    return result;
  }

  async function loadFirst() {
    const seq = ++requestSeq;
    loading = true;
    loadingMore = false;
    initialProblem = null;
    moreProblem = false;
    const result = await request(null, seq);
    if (seq !== requestSeq) return;
    loading = false;
    if (!result) return;
    if ('problem' in result) {
      if (result.problem !== 'error') discardHeldHistory();
      initialProblem = result.problem;
      return;
    }
    const merged = mergeFirstPage(
      { revisions, nextBeforeVersion },
      { revisions: result.page.revisions, nextBeforeVersion: result.page.next_before_version }
    );
    revisions = applyKnownCheckpoints(merged.revisions, knownCheckpoints);
    nextBeforeVersion = merged.nextBeforeVersion;
    validated = true;
    if (selectedRevisionId && !revisions.some((r) => r.id === selectedRevisionId)) {
      selectedRevisionId = null;
    }
    if (view === 'compare') {
      if (selectedRevisionId) void runCompare();
      else backToList(false);
    }
  }

  async function loadOlder() {
    // A pending first-page refresh owns the list; paging now would retire its response.
    if (nextBeforeVersion === null || loadingMore || loading) return;
    const seq = ++requestSeq;
    loadingMore = true;
    moreProblem = false;
    const result = await request(nextBeforeVersion, seq);
    if (seq !== requestSeq) return;
    loadingMore = false;
    if (!result) return;
    if ('problem' in result) {
      if (result.problem === 'error') {
        moreProblem = true;
      } else {
        discardHeldHistory();
        initialProblem = result.problem;
      }
      return;
    }
    revisions = applyKnownCheckpoints(
      appendRevisions(revisions, result.page.revisions),
      knownCheckpoints
    );
    nextBeforeVersion = result.page.next_before_version;
  }

  async function openDrawer() {
    if (!dialog || dialog.open) return;
    // Safari does not focus a button on click, so the dialog would have nothing to return to.
    trigger?.focus();
    dialog.showModal();
    // Every open asks again: another tab or an agent may have saved, and the session may have changed.
    validated = false;
    snapshots = {};
    lifecycle++;
    view = 'list';
    compare = { status: 'idle' };
    await loadFirst();
  }

  function onClose() {
    lifecycle++;
    trigger?.focus();
    // Abandon in-flight list and compare requests so a late response cannot flip state under a closed
    // drawer. A checkpoint write is a fact, so its answer is still recorded (see submitCheckpoint).
    requestSeq++;
    compareSeq++;
    resetNaming();
    restoreTarget = null;
    restoreNotice = null;
    loading = false;
    loadingMore = false;
  }

  // The newest revision is the live profile; the History list never selects it implicitly.
  function select(revision: RevisionSummary) {
    if (selectedRevisionId !== revision.id) resetNaming();
    selectedRevisionId = revision.id;
  }

  // The footer grows with the form and would cover the row being named.
  function keepSelectedRowVisible() {
    dialog
      ?.querySelector('[data-testid="history-revision"][aria-pressed="true"]')
      ?.scrollIntoView({ block: 'nearest' });
  }

  async function openNaming() {
    checkpointNotice = null;
    checkpointError = null;
    naming = true;
    await tick();
    checkpointInput?.focus();
    keepSelectedRowVisible();
  }

  async function closeNaming() {
    resetNaming();
    await tick();
    nameButton?.focus();
  }

  async function submitCheckpoint(event: SubmitEvent) {
    event.preventDefault();
    const revision = selected;
    if (!revision || checkpointSaving) return;
    // The form state belongs to this submit only while its number is current; the written row does not.
    const formSeq = ++checkpointSeq;
    const startEpoch = epoch;
    const startLifecycle = lifecycle;
    const formIsCurrent = () => formSeq === checkpointSeq;
    checkpointSaving = true;
    checkpointError = null;
    let refused: Refusal = null;
    let created: Checkpoint | null = null;
    let failure: string | null = null;
    try {
      const { data, error, response } = await createApiClient(undefined, memberId).POST(
        '/api/v1/profile/revisions/{revision_id}/checkpoints',
        { params: { path: { revision_id: revision.id } }, body: { name: checkpointName } }
      );
      refused = refusal(response.status, error);
      if (refused) failure = null;
      else if (response.status === 201 && data) created = data;
      else if (response.status === 400) {
        failure =
          error?.details?.find((d) => d.field?.endsWith('name'))?.message ??
          'Use 1 to 100 characters on one line';
      } else if (response.status === 409) failure = error?.message ?? 'Choose a different name';
      else if (response.status === 404) {
        failure = 'This revision is no longer available. Close History and open it again.';
      } else failure = 'Could not save the checkpoint. Try again.';
    } catch {
      failure = 'Could not save the checkpoint. Try again.';
    }
    if (formIsCurrent()) checkpointSaving = false;
    // Held rows were dropped while this was in flight (another account or an ended session): the answer
    // is stale. Closing and reopening for the same member does not make it stale.
    if (startEpoch !== epoch) return;
    if (refused === 'gate') {
      if (startLifecycle !== lifecycle) return;
      dialog?.close();
      await goto(resolve('/change-password'));
      return;
    }
    if (refused) {
      // Nothing was written: show the notice and drop what this view was holding.
      discardHeldHistory();
      initialProblem = refused;
      return;
    }
    if (created) {
      const added = created;
      // The write is the server's fact, whichever row is selected now: remember it and update the
      // one row in place, so loaded pages, bursts and the selection stay as they are.
      knownCheckpoints[revision.id] = mergeCheckpoints(knownCheckpoints[revision.id] ?? [], [
        added
      ]);
      // Only this row changed; list responses re-apply everything we know, this does not.
      revisions = revisions.map((r) =>
        r.id === revision.id ? { ...r, checkpoints: mergeCheckpoints(r.checkpoints, [added]) } : r
      );
      if (!formIsCurrent()) return;
      naming = false;
      checkpointName = '';
      checkpointNotice = `Checkpoint “${added.name}” added to v${revision.version}.`;
      await tick();
      nameButton?.focus();
      keepSelectedRowVisible();
    } else if (failure && formIsCurrent()) {
      checkpointError = failure;
      await tick();
      checkpointInput?.focus();
    }
  }

  function openRestore() {
    if (!selected) return;
    restoreNotice = null;
    resetNaming();
    restoreTarget = selected;
  }

  async function closeRestore() {
    restoreTarget = null;
    await tick();
    restoreButton?.focus();
  }

  async function restored() {
    const version = restoreTarget?.version;
    restoreTarget = null;
    // The page behind the drawer shows the restored profile; the list gains the new revision.
    await invalidateAll();
    onrestored?.();
    await loadFirst();
    restoreNotice = `Restored v${version}. The new revision is at the top of the list.`;
    await tick();
    restoreButton?.focus();
  }

  async function restoreGate() {
    restoreTarget = null;
    dialog?.close();
    await goto(resolve('/change-password'));
  }

  async function fetchSnapshot(id: string, seq: number): Promise<SnapshotResult | null> {
    const cached = snapshots[id];
    if (cached) return { snapshot: cached };
    let result: SnapshotResult;
    let gate = false;
    try {
      const { data, error, response } = await createApiClient(undefined, memberId).GET(
        '/api/v1/profile/revisions/{revision_id}',
        { params: { path: { revision_id: id } } }
      );
      if (seq !== compareSeq) return null;
      const refused = refusal(response.status, error);
      gate = refused === 'gate';
      if (refused === 'member' || refused === 'session') result = { problem: refused };
      else if (!response.ok || !data) result = { problem: 'error' };
      else result = { snapshot: data.snapshot };
    } catch {
      if (seq !== compareSeq) return null;
      result = { problem: 'error' };
    }
    if (gate) {
      dialog?.close();
      await goto(resolve('/change-password'));
      return null;
    }
    return result;
  }

  async function runCompare() {
    const current = pair;
    const seq = ++compareSeq;
    if (!current) {
      compare = { status: 'idle' };
      return;
    }
    compare = { status: 'loading' };
    // A refusal is acted on the moment it arrives, not after the slower request finishes: it
    // retires this comparison, so the sibling's late answer is ignored and nothing is kept.
    const settle = async (id: string) => {
      const result = await fetchSnapshot(id, seq);
      if (result && 'problem' in result && result.problem !== 'error' && seq === compareSeq) {
        discardHeldHistory();
        initialProblem = result.problem;
      }
      return result;
    };
    const [older, newer] = await Promise.all([settle(current.older.id), settle(current.newer.id)]);
    if (seq !== compareSeq || !older || !newer) return;
    if ('problem' in older || 'problem' in newer) {
      compare = { status: 'error' };
      return;
    }
    // Snapshots enter the cache only once the whole pair arrived.
    snapshots[current.older.id] = older.snapshot;
    snapshots[current.newer.id] = newer.snapshot;
    compare = { status: 'ready', diff: diffProfileSnapshots(older.snapshot, newer.snapshot) };
  }

  async function startCompare() {
    // Comparing the newest revision with itself is empty, so the member picks the other side.
    compareTarget = selectedRevisionId === latest?.id ? '' : 'latest';
    resetNaming();
    view = 'compare';
    void runCompare();
    await tick();
    compareHeading?.focus();
  }

  function pickTarget(event: Event) {
    compareTarget = (event.currentTarget as HTMLSelectElement).value;
    void runCompare();
  }

  async function backToList(focusButton = true) {
    compareSeq++;
    compare = { status: 'idle' };
    view = 'list';
    if (!focusButton) return;
    await tick();
    compareButton?.focus();
  }

  function toggle(burst: RevisionBurst) {
    expanded = { ...expanded, [burst.key]: !expanded[burst.key] };
  }

  function actor(createdBy: RevisionSummary['created_by'], tokenName: string | null): string {
    if (createdBy === 'agent') return tokenName ? `Agent: ${tokenName}` : 'Agent';
    return createdBy === 'user' ? 'You' : 'System';
  }

  function summary(revision: RevisionSummary): string {
    return revision.change_summary.trim() || 'Profile update';
  }

  function when(iso: string): string {
    return stamp.format(new Date(iso));
  }

  function burstCheckpointCount(burst: RevisionBurst): number {
    return burst.revisions.reduce((sum, r) => sum + r.checkpoints.length, 0);
  }

  function burstContainsSelection(burst: RevisionBurst): boolean {
    return burst.revisions.some((r) => r.id === selectedRevisionId);
  }
</script>

<button
  type="button"
  class="button button--quiet"
  bind:this={trigger}
  onclick={openDrawer}
  data-testid="history-open"
>
  History
</button>

<dialog
  class="history-drawer"
  bind:this={dialog}
  aria-labelledby="history-title"
  onclose={onClose}
  data-testid="history-drawer"
>
  <header class="history-header">
    <h2 id="history-title">Profile history</h2>
    <button type="button" class="button button--ghost" onclick={() => dialog?.close()}>
      Close
    </button>
  </header>

  <div class="history-body" aria-busy={loading || loadingMore}>
    {#if initialProblem === 'member'}
      {@render notice(
        'warning',
        'history-member',
        'Account not confirmed',
        MEMBER_CONFLICT_NOTICE,
        'Reload',
        () => window.location.reload()
      )}
    {:else if initialProblem === 'session'}
      {@render notice(
        'warning',
        'history-session',
        'Signed out',
        'Your session has ended. Reload to sign in again.',
        'Reload',
        () => window.location.reload()
      )}
    {:else if initialProblem === 'error'}
      {@render notice(
        'error',
        'history-error',
        'History unavailable',
        'Could not load your profile history.',
        'Retry',
        loadFirst
      )}
    {:else if !validated}
      <p class="history-muted" role="status">Loading history</p>
    {:else if revisions.length === 0}
      <p class="history-muted" data-testid="history-empty">
        No saved revisions yet. Each save to your profile appears here.
      </p>
    {:else if view === 'compare' && selected}
      {@render comparison(selected)}
    {:else}
      <ol class="history-list" data-testid="history-list">
        {#each bursts as burst (burst.key)}
          {@const newest = burst.revisions[0]}
          {@const isExpanded = !!expanded[burst.key]}
          {@const hidesSelection = !isExpanded && burstContainsSelection(burst)}
          <li class="history-group" data-testid="history-burst">
            {#if burst.revisions.length > 1}
              <button
                type="button"
                class="history-row history-burst-toggle"
                aria-expanded={isExpanded}
                aria-controls={isExpanded ? `burst-${burst.key}` : undefined}
                onclick={() => toggle(burst)}
                data-selected={hidesSelection || undefined}
              >
                <span class="history-row-main">
                  <span class="history-row-title">
                    {burst.revisions.length} saves by {actor(burst.createdBy, burst.tokenName)}
                  </span>
                  <span class="history-row-meta">
                    {when(newest.created_at)}
                    {#if burstCheckpointCount(burst) > 0}
                      · {burstCheckpointCount(burst)}
                      {burstCheckpointCount(burst) === 1 ? 'checkpoint' : 'checkpoints'}
                    {/if}
                    {#if hidesSelection}
                      · Selected
                    {/if}
                  </span>
                </span>
                <span class="history-chevron" aria-hidden="true">{isExpanded ? '−' : '+'}</span>
              </button>
              {#if isExpanded}
                <ol class="history-nested" id={`burst-${burst.key}`}>
                  {#each burst.revisions as revision (revision.id)}
                    <li>
                      {@render revisionRow(revision, burst)}
                    </li>
                  {/each}
                </ol>
              {/if}
            {:else}
              {@render revisionRow(newest, burst)}
            {/if}
          </li>
        {/each}
      </ol>

      {#if moreProblem}
        {@render notice(
          'error',
          'history-more-error',
          'Could not load older revisions',
          'The revisions above are still here.',
          'Retry',
          loadOlder
        )}
      {:else if nextBeforeVersion !== null}
        <button
          type="button"
          class="button history-more"
          onclick={loadOlder}
          disabled={loadingMore || loading}
          data-testid="history-load-older"
        >
          {loadingMore ? 'Loading' : 'Load older'}
        </button>
      {/if}
    {/if}
  </div>

  {#if view === 'list' && selected && validated && !initialProblem}
    <footer class="history-footer">
      {#if naming}
        <form
          class="checkpoint-form"
          onsubmit={submitCheckpoint}
          data-testid="history-checkpoint-form"
        >
          <div class="field">
            <label class="field-label" for="checkpoint-name">
              Checkpoint Name for v{selected.version}
            </label>
            <input
              id="checkpoint-name"
              class="input checkpoint-input"
              type="text"
              autocomplete="off"
              enterkeyhint="done"
              bind:this={checkpointInput}
              bind:value={checkpointName}
              aria-invalid={checkpointError ? 'true' : 'false'}
              aria-describedby={checkpointError
                ? 'checkpoint-hint checkpoint-error'
                : 'checkpoint-hint'}
              disabled={checkpointSaving}
              data-testid="history-checkpoint-name"
            />
            <p class="field-hint" id="checkpoint-hint">
              Up to 100 characters on one line. This does not change your profile.
            </p>
            {#if checkpointError}
              <p
                class="field-error"
                id="checkpoint-error"
                role="alert"
                data-testid="history-checkpoint-error"
              >
                {checkpointError}
              </p>
            {/if}
          </div>
          <div class="checkpoint-actions">
            <button
              type="button"
              class="button button--ghost"
              onclick={closeNaming}
              disabled={checkpointSaving}
            >
              Cancel
            </button>
            <button
              type="submit"
              class="button button--primary"
              disabled={checkpointSaving}
              data-testid="history-checkpoint-save"
            >
              {checkpointSaving ? 'Saving' : 'Save Checkpoint'}
            </button>
          </div>
        </form>
      {/if}
      {#if checkpointNotice}
        <p class="history-footer-text" role="status" data-testid="history-checkpoint-notice">
          {checkpointNotice}
        </p>
      {/if}
      {#if restoreNotice}
        <p class="history-footer-text" role="status" data-testid="history-restore-notice">
          {restoreNotice}
        </p>
      {/if}
      <div class="history-footer-row">
        <p class="history-footer-text">v{selected.version} selected</p>
        <div class="history-footer-actions">
          <button
            type="button"
            class="button"
            bind:this={nameButton}
            onclick={openNaming}
            aria-expanded={naming}
            data-testid="history-checkpoint-open"
          >
            Name checkpoint
          </button>
          <button
            type="button"
            class="button"
            bind:this={compareButton}
            onclick={startCompare}
            data-testid="history-compare"
          >
            {selected.id === latest?.id ? 'Compare with another' : 'Compare with latest'}
          </button>
          <button
            type="button"
            class="button"
            bind:this={restoreButton}
            onclick={openRestore}
            data-testid="history-restore"
          >
            Restore this version
          </button>
        </div>
      </div>
    </footer>
  {/if}
</dialog>

{#if restoreTarget}
  <RestoreDialog
    {memberId}
    target={restoreTarget}
    onrestored={restored}
    onclose={closeRestore}
    ongate={restoreGate}
  />
{/if}

{#snippet notice(
  kind: 'warning' | 'error',
  testId: string,
  title: string,
  body: string,
  actionLabel: string,
  onAction: () => void
)}
  <div class={`notice notice--${kind}`} role="alert" data-testid={testId}>
    <svg class="notice-icon" viewBox="0 0 20 20" aria-hidden="true" focusable="false">
      {#if kind === 'warning'}
        <path d="M10 3.5 2.5 16.5h15L10 3.5Z" />
        <path d="M10 8.5v3.5" />
        <path d="M10 14.25v.01" />
      {:else}
        <circle cx="10" cy="10" r="7.25" />
        <path d="M10 6.5v4" />
        <path d="M10 13.25v.01" />
      {/if}
    </svg>
    <div class="notice-body">
      <p class="notice-title">{title}</p>
      <p>{body}</p>
    </div>
    <button type="button" class="button notice-action" onclick={onAction}>
      {actionLabel}
    </button>
  </div>
{/snippet}

{#snippet comparison(chosen: RevisionSummary)}
  <div class="compare" data-testid="history-compare-view">
    <button type="button" class="button button--ghost" onclick={() => backToList()}>
      Back to history
    </button>
    <h3 class="compare-title" tabindex="-1" bind:this={compareHeading}>Compare revisions</h3>

    <div class="compare-picker">
      <label for="compare-target">Compare v{chosen.version} with</label>
      <select
        id="compare-target"
        class="compare-select"
        value={compareTarget}
        onchange={pickTarget}
        data-testid="history-compare-target"
      >
        {#if chosen.id === latest?.id}
          <option value="" disabled>Choose a revision</option>
        {:else if latest}
          <option value="latest">Latest revision (v{latest.version})</option>
        {/if}
        {#each pickerOptions as revision (revision.id)}
          <option value={revision.id}>v{revision.version} · {summary(revision)}</option>
        {/each}
      </select>
      {#if nextBeforeVersion !== null}
        <p class="history-muted">
          Only loaded revisions are listed. Load older ones from the list.
        </p>
      {/if}
    </div>

    {#if pair}
      <dl class="compare-sides" data-testid="history-compare-sides">
        <div>
          <dt>Older</dt>
          <dd>v{pair.older.version} · {when(pair.older.created_at)}</dd>
        </div>
        <div>
          <dt>Newer</dt>
          <dd>
            v{pair.newer.version}{pair.newer.id === latest?.id ? ' (latest)' : ''} · {when(
              pair.newer.created_at
            )}
          </dd>
        </div>
      </dl>
    {/if}

    {#if compare.status === 'loading'}
      <p class="history-muted" role="status">Loading comparison</p>
    {:else if compare.status === 'error'}
      {@render notice(
        'error',
        'history-compare-error',
        'Comparison unavailable',
        'Could not load one of the revisions.',
        'Retry',
        runCompare
      )}
    {:else if compare.status === 'ready'}
      <p class="history-muted" role="status">
        {compare.diff.identical
          ? 'No differences'
          : `${compare.diff.groups.length} changed ${compare.diff.groups.length === 1 ? 'item' : 'items'}`}
      </p>
      <SnapshotDiffView diff={compare.diff} />
    {:else}
      <p class="history-muted" data-testid="history-compare-pick">
        Choose a second revision to compare.
      </p>
    {/if}
  </div>
{/snippet}

{#snippet revisionRow(revision: RevisionSummary, burst: RevisionBurst)}
  <button
    type="button"
    class="history-row"
    aria-pressed={selectedRevisionId === revision.id}
    onclick={() => select(revision)}
    data-testid="history-revision"
    data-version={revision.version}
  >
    <span class="history-row-main">
      <span class="history-row-title">{summary(revision)}</span>
      <span class="history-row-meta">
        <span class="history-version">v{revision.version}</span>
        {actor(burst.createdBy, burst.tokenName)} · {when(revision.created_at)}
      </span>
      {#if revision.checkpoints.length > 0}
        <span class="history-checkpoints" data-testid="history-checkpoints">
          {#each revision.checkpoints as checkpoint (checkpoint.name)}
            <span class="history-checkpoint">{checkpoint.name}</span>
          {/each}
        </span>
      {/if}
    </span>
    {#if selectedRevisionId === revision.id}
      <span class="history-selected">Selected</span>
    {/if}
  </button>
{/snippet}

<style>
  .history-drawer {
    width: min(100%, 28rem);
    max-width: 100%;
    height: 100dvh;
    max-height: 100dvh;
    margin: 0 0 0 auto;
    padding: 0;
    border: 0;
    border-left: 1px solid var(--border-subtle);
    background-color: var(--bg-surface);
    color: var(--ink-primary);
    box-shadow: var(--shadow-menu);
    overflow: hidden;
  }

  .history-drawer[open] {
    display: flex;
    flex-direction: column;
  }

  .history-drawer:modal {
    overscroll-behavior: contain;
  }

  .history-drawer::backdrop {
    overscroll-behavior: contain;
    background-color: rgb(0 0 0 / 0.4);
  }

  @media (prefers-reduced-motion: no-preference) {
    .history-drawer {
      transition:
        translate 200ms cubic-bezier(0.2, 0, 0, 1),
        display 200ms allow-discrete,
        overlay 200ms allow-discrete;
      translate: 0 0;
    }

    @starting-style {
      .history-drawer[open] {
        translate: 100% 0;
      }
    }
  }

  @media (max-width: 40rem) {
    .history-drawer {
      width: 100%;
      border-left: 0;
    }
  }

  .history-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-3);
    padding: var(--space-3) var(--space-4);
    border-bottom: 1px solid var(--header-border);
  }

  .history-header h2 {
    margin: 0;
    font-size: 1.125rem;
    font-weight: 600;
  }

  .history-body {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    padding: var(--space-4);
  }

  .history-list,
  .history-nested {
    margin: 0;
    padding: 0;
    list-style: none;
  }

  .history-list {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }

  .history-nested {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
    margin-top: var(--space-1);
    padding-left: var(--space-4);
    border-left: 1px solid var(--header-border);
  }

  .history-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-3);
    width: 100%;
    min-height: 44px;
    padding: var(--space-2) var(--space-3);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md);
    background-color: var(--bg-surface);
    color: inherit;
    font: inherit;
    text-align: left;
    cursor: pointer;
  }

  @media (prefers-reduced-motion: no-preference) {
    .history-row {
      transition:
        background-color 120ms ease-out,
        border-color 120ms ease-out;
    }
  }

  .history-row:hover {
    background-color: var(--bg-subtle);
    border-color: var(--accent);
  }

  .history-row:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }

  .history-row[aria-pressed='true'],
  .history-row[data-selected] {
    background-color: var(--accent-soft);
    border-color: var(--accent);
  }

  .history-row-main {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
    min-width: 0;
  }

  .history-row-title {
    font-size: 0.9375rem;
    font-weight: 600;
    overflow-wrap: anywhere;
  }

  .history-row-meta {
    font-size: 0.8125rem;
    color: var(--ink-secondary);
  }

  .history-version {
    margin-right: var(--space-1);
    font-family: var(--font-mono);
    font-variant-numeric: tabular-nums;
  }

  .history-selected {
    flex-shrink: 0;
    font-size: 0.75rem;
    font-weight: 600;
    color: var(--accent);
  }

  .history-chevron {
    flex-shrink: 0;
    font-size: 1.125rem;
    color: var(--ink-secondary);
  }

  .history-footer {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
    padding: var(--space-3) var(--space-4);
    border-top: 1px solid var(--header-border);
    background-color: var(--bg-surface);
  }

  .history-footer-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-3);
  }

  .history-footer-actions {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }

  .checkpoint-actions {
    display: flex;
    justify-content: flex-end;
    gap: var(--space-2);
    padding-top: var(--space-3);
    border-top: 1px solid var(--header-border);
  }

  @media (max-width: 40rem) {
    .checkpoint-actions {
      flex-direction: column;
    }

    .checkpoint-actions .button {
      width: 100%;
    }
  }

  .checkpoint-form {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
  }

  /* 1rem keeps iOS Safari from zooming the page when the field takes focus. */
  .checkpoint-input {
    font-size: 1rem;
  }

  .checkpoint-input[aria-invalid='true'] {
    border-color: var(--status-error);
  }

  .field-error {
    margin: 0;
    font-size: 0.8125rem;
    color: var(--status-error);
  }

  .history-checkpoints {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-1);
  }

  .history-checkpoint {
    padding: 0.125rem 0.5rem;
    border-radius: 999px;
    background-color: var(--accent-soft);
    color: var(--ink-primary);
    font-size: 0.75rem;
    font-weight: 600;
    overflow-wrap: anywhere;
  }

  .history-footer-text {
    margin: 0;
    font-size: 0.875rem;
    color: var(--ink-secondary);
  }

  .compare {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: var(--space-3);
  }

  .compare > :global(*) {
    max-width: 100%;
  }

  .compare-title {
    margin: 0;
    font-size: 1rem;
    font-weight: 600;
  }

  .compare-title:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }

  .compare-picker {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
    width: 100%;
    font-size: 0.875rem;
  }

  .compare-picker label {
    font-weight: 600;
  }

  .compare-select {
    width: 100%;
    min-height: 44px;
    padding: var(--space-2) var(--space-3);
    border: 1px solid var(--border-strong);
    border-radius: var(--radius-md);
    background-color: var(--bg-surface);
    color: inherit;
    font: inherit;
  }

  .compare-select:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }

  .compare-sides {
    display: grid;
    gap: var(--space-1);
    width: 100%;
    margin: 0;
    font-size: 0.875rem;
  }

  .compare-sides > div {
    display: grid;
    grid-template-columns: 3.5rem minmax(0, 1fr);
    gap: var(--space-2);
  }

  .compare-sides dt {
    font-weight: 600;
    color: var(--ink-secondary);
  }

  .compare-sides dd {
    margin: 0;
  }

  .history-more {
    width: 100%;
    margin-top: var(--space-4);
  }

  .history-muted {
    margin: 0;
    font-size: 0.875rem;
    line-height: 1.55;
    color: var(--ink-secondary);
  }

  .button--ghost {
    border-color: transparent;
    background-color: transparent;
  }

  .button--ghost:hover:not(:disabled) {
    border-color: transparent;
    background-color: var(--bg-subtle);
  }
</style>
