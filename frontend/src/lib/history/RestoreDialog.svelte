<script lang="ts">
  import { onMount } from 'svelte';
  import {
    MEMBER_CONFLICT_NOTICE,
    type ApiError,
    createApiClient,
    type ProfileSnapshot,
    type RevisionSummary
  } from '#lib/api/client.ts';
  import Notice from '#lib/ui/Notice.svelte';
  import { refusal, type Refusal } from './refusal.ts';
  import RestoreMergePanel from './RestoreMergePanel.svelte';
  import {
    buildRestoreAndMergePreview,
    buildRestoreOnlyPreview,
    emptyMergeChoices,
    mergeRequestBody,
    withEntryAction,
    withResolution,
    withSectionPair,
    type MergeChoices
  } from './restore-preview.ts';

  type Mode = 'restore_only' | 'restore_and_merge';
  type Phase =
    | { kind: 'loading' }
    | { kind: 'load-error' }
    | {
        kind: 'ready';
        targetSnapshot: ProfileSnapshot;
        currentSnapshot: ProfileSnapshot;
        currentRevisionId: string;
      }
    | { kind: 'unchanged' }
    | { kind: 'member' }
    | { kind: 'session' };

  let {
    memberId,
    target,
    onrestored,
    onclose,
    ongate
  }: {
    memberId: string;
    target: RevisionSummary;
    // Called once the server appended the restore revision; the caller refreshes the page and list.
    onrestored: () => void | Promise<void>;
    // Names the revision the preview was built from when a lost answer means the restore may
    // already have applied, so the caller can tell whether the profile moved on.
    onclose: (uncertainBase: string | null) => void;
    // The password-change gate (403) ends this flow; the caller closes everything and redirects.
    ongate: () => void;
  } = $props();

  let dialog = $state<HTMLDialogElement | null>(null);
  let cancelButton = $state<HTMLButtonElement | null>(null);
  let phase = $state<Phase>({ kind: 'loading' });
  let submitting = $state(false);
  let submitError = $state<string | null>(null);
  let staleNotice = $state(false);
  let mode = $state<Mode>('restore_only');
  // Kept across a stale reload: the rebuilt preview drops the choices the new snapshot no longer allows.
  let choices = $state<MergeChoices>(emptyMergeChoices());
  // Set once a request left without any answer; a refusal with an answer is definite and leaves it alone.
  let uncertainBase: string | null = null;
  // Revisions never change, so a fetched snapshot is kept for this dialog's lifetime.
  const snapshots: Record<string, ProfileSnapshot> = {};
  let seq = 0;
  let closed = false;

  const stamp = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' });

  onMount(() => {
    dialog?.showModal();
    // Cancel is the safe choice, so it takes focus whatever order the buttons come in.
    cancelButton?.focus();
    void loadPreview();
    return () => {
      closed = true;
      seq++;
    };
  });

  function isStale(status: number, error: ApiError | undefined): boolean {
    return status === 409 && error?.details?.[0]?.field === 'current_revision_id';
  }

  // Handles the refusals every request here treats alike. Returns true when the flow ended.
  function endedByRefusal(refused: Refusal): boolean {
    if (refused === 'gate') ongate();
    else if (refused) phase = { kind: refused };
    return refused !== null;
  }

  const isSnapshot = (v: ProfileSnapshot | Refusal | 'error'): v is ProfileSnapshot =>
    typeof v === 'object' && v !== null;

  async function snapshotOf(id: string): Promise<ProfileSnapshot | Refusal | 'error'> {
    const cached = snapshots[id];
    if (cached) return cached;
    const { data, error, response } = await createApiClient(undefined, memberId).GET(
      '/api/v1/profile/revisions/{revision_id}',
      { params: { path: { revision_id: id } } }
    );
    const refused = refusal(response.status, error);
    if (refused) return refused;
    if (!response.ok || !data) return 'error';
    snapshots[id] = data.snapshot;
    return data.snapshot;
  }

  // Builds the preview from the newest revision the server reports right now. Its id is captured
  // here, with the snapshots it was built from, and sent unchanged on confirm.
  async function loadPreview() {
    const mine = ++seq;
    phase = { kind: 'loading' };
    try {
      const list = await createApiClient(undefined, memberId).GET('/api/v1/profile/revisions', {
        params: { query: {} }
      });
      if (mine !== seq) return;
      const listRefused = refusal(list.response.status, list.error);
      if (listRefused) {
        endedByRefusal(listRefused);
        return;
      }
      const latest = list.data?.revisions[0];
      if (!list.response.ok || !latest) {
        phase = { kind: 'load-error' };
        return;
      }
      const [targetSnapshot, currentSnapshot] = await Promise.all([
        snapshotOf(target.id),
        snapshotOf(latest.id)
      ]);
      if (mine !== seq) return;
      if (!isSnapshot(targetSnapshot) || !isSnapshot(currentSnapshot)) {
        // A refusal outranks a plain failure, so the account notice is never hidden by it.
        const failed = [targetSnapshot, currentSnapshot].filter((r) => !isSnapshot(r));
        const refused = failed.find((r) => r === 'gate' || r === 'member' || r === 'session');
        if (refused === 'gate' || refused === 'member' || refused === 'session') {
          endedByRefusal(refused);
        } else phase = { kind: 'load-error' };
        return;
      }
      // Forget choices the latest snapshot no longer allows, so they cannot return unseen later.
      choices = buildRestoreAndMergePreview(targetSnapshot, currentSnapshot, choices).choices;
      phase = { kind: 'ready', targetSnapshot, currentSnapshot, currentRevisionId: latest.id };
    } catch {
      if (mine === seq) phase = { kind: 'load-error' };
    }
  }

  async function confirm() {
    if (phase.kind !== 'ready' || submitting || blockedByConflicts) return;
    const { currentRevisionId } = phase;
    // Built from the preview on screen, so the request matches exactly what the member reviewed.
    const body =
      mode === 'restore_and_merge' && mergePreview
        ? mergeRequestBody(currentRevisionId, mergePreview)
        : { current_revision_id: currentRevisionId, mode: 'restore_only' as const };
    submitting = true;
    submitError = null;
    let outcome: 'restored' | 'unchanged' | 'stale' | Refusal | 'lost' | 'rejected';
    let rejection = '';
    try {
      const { data, error, response } = await createApiClient(undefined, memberId).POST(
        '/api/v1/profile/revisions/{revision_id}/restore',
        {
          params: { path: { revision_id: target.id } },
          body
        }
      );
      // The member check comes first: a 409 on `member` is not a stale preview.
      const refused = refusal(response.status, error);
      if (refused) outcome = refused;
      else if (isStale(response.status, error)) outcome = 'stale';
      else if (response.status === 200 && data) outcome = data.restored ? 'restored' : 'unchanged';
      else {
        // The server answered, so it did not apply the restore.
        outcome = 'rejected';
        rejection =
          response.status === 400
            ? (error?.details?.[0]?.message ?? 'The request was not valid.')
            : `The server answered with HTTP ${response.status}.`;
      }
    } catch {
      outcome = 'lost';
    }
    if (closed) return;
    if (outcome === 'restored') {
      // Keep Confirm disabled until the caller has taken the dialog down.
      await onrestored();
      return;
    }
    submitting = false;
    if (outcome === 'unchanged') {
      phase = { kind: 'unchanged' };
    } else if (outcome === 'stale') {
      staleNotice = true;
      await loadPreview();
      cancelButton?.focus();
    } else if (outcome === 'gate' || outcome === 'member' || outcome === 'session') {
      endedByRefusal(outcome);
    } else if (outcome === 'rejected') {
      submitError = `Could not restore this version. Nothing was changed. ${rejection}`;
    } else if (outcome === 'lost') {
      uncertainBase = currentRevisionId;
      submitError =
        'Could not confirm the restore. If your connection dropped, it may already have applied. Retry, or close this and check History.';
    }
  }

  const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;

  const onlyPreview = $derived(
    phase.kind === 'ready'
      ? buildRestoreOnlyPreview(phase.targetSnapshot, phase.currentSnapshot)
      : null
  );
  const mergePreview = $derived(
    phase.kind === 'ready' && mode === 'restore_and_merge'
      ? buildRestoreAndMergePreview(phase.targetSnapshot, phase.currentSnapshot, choices)
      : null
  );
  const preview = $derived(mergePreview ?? onlyPreview);
  const unresolved = $derived(mergePreview?.unresolvedConflictCount ?? 0);
  const blockedByConflicts = $derived(unresolved > 0);

  const groups = $derived.by(() => {
    const p = preview;
    if (!p) return [];
    const list: { key: string; title: string; items: string[] }[] = [];
    if (p.restoredSections.length) {
      list.push({
        key: 'sections-back',
        title: `${plural(p.restoredSections.length, 'section', 'sections')} brought back`,
        items: p.restoredSections.map((s) => s.title)
      });
    }
    if (p.changedSections.length) {
      list.push({
        key: 'sections-changed',
        title: `${plural(p.changedSections.length, 'section changes', 'sections change')} title, order or visibility`,
        items: p.changedSections.map((s) => s.title)
      });
    }
    if (p.hiddenSections.length) {
      list.push({
        key: 'sections-hidden',
        title: 'Newer sections',
        items: (mergePreview?.hiddenSections ?? p.hiddenSections).map((s) => {
          const hidden = s.alreadyHidden ? 'section stays hidden' : 'section hidden';
          const paired = 'pairedWith' in s && s.pairedWith ? `, paired with ${s.pairedWith}` : '';
          const removed =
            s.removedEntryCount > 0
              ? `, ${paired ? '' : 'its '}${plural(s.removedEntryCount, 'entry', 'entries')} removed`
              : '';
          return `${s.title}: ${hidden}${paired}${removed}`;
        })
      });
    }
    if (p.changedEntries.length) {
      list.push({
        key: 'entries-changed',
        title: `${plural(p.changedEntries.length, 'entry', 'entries')} changed`,
        items: p.changedEntries.map((e) => e.label)
      });
    }
    if (p.removedEntries.length) {
      list.push({
        key: 'entries-removed',
        title: `${plural(p.removedEntries.length, 'entry', 'entries')} removed`,
        items: p.removedEntries.map((e) => e.label)
      });
    }
    if (p.restoredEntries.length) {
      list.push({
        key: 'entries-back',
        title: `${plural(p.restoredEntries.length, 'entry', 'entries')} brought back`,
        items: p.restoredEntries.map((e) => e.label)
      });
    }
    const m = mergePreview;
    if (m?.pairedEntries.length) {
      const side = { restored: 'older version', current: 'current version' } as const;
      list.push({
        key: 'entries-paired',
        title: `${plural(m.pairedEntries.length, 'entry', 'entries')} paired`,
        items: m.pairedEntries.map(
          (e) =>
            `${e.label} takes the place of older “${e.restoredLabel}”, ${e.choice ? `using the ${side[e.choice]}` : 'version not chosen yet'}`
        )
      });
    }
    if (m?.keptEntries.length) {
      list.push({
        key: 'entries-kept',
        title: `${plural(m.keptEntries.length, 'newer entry', 'newer entries')} kept`,
        items: m.keptEntries.map((e) => e.label)
      });
    }
    if (m) {
      for (const sec of m.finalOrder) {
        list.push({
          key: `order-${sec.id}`,
          title: `Final order in ${sec.title}`,
          items: sec.entries.map(
            (e) =>
              `${e.label}${e.source === 'kept' ? ' (kept)' : e.source === 'paired' ? ' (paired)' : ''}`
          )
        });
      }
    }
    return list;
  });

  const nothingToConfirm = $derived(phase.kind === 'unchanged' || (preview?.isNoOp ?? false));
</script>

<dialog
  class="restore-dialog"
  class:restore-dialog--merge={mode === 'restore_and_merge'}
  bind:this={dialog}
  aria-labelledby="restore-title"
  onclose={() => onclose(uncertainBase)}
  oncancel={(event) => {
    // Closing mid-request would hide the answer of a restore that may still apply.
    if (submitting) event.preventDefault();
  }}
  data-testid="restore-dialog"
>
  <h2 id="restore-title" class="restore-title">Restore v{target.version}?</h2>
  <div class="restore-body" aria-busy={phase.kind === 'loading' || submitting}>
    {#if staleNotice && phase.kind !== 'member' && phase.kind !== 'session'}
      <Notice
        kind="warning"
        testId="restore-stale"
        title="Your profile changed"
        body="Your profile changed since this preview opened, so the summary below was rebuilt. Review it and confirm again. If your connection dropped earlier, that restore may already have applied."
      />
    {/if}

    {#if phase.kind === 'loading'}
      <p class="restore-muted" role="status">Preparing the preview</p>
    {:else if phase.kind === 'load-error'}
      <Notice
        kind="error"
        testId="restore-load-error"
        title="Preview unavailable"
        body="Could not load the preview."
        actionLabel="Retry"
        onAction={loadPreview}
      />
    {:else if phase.kind === 'member'}
      <Notice
        kind="warning"
        testId="restore-member-conflict"
        title="Account not confirmed"
        body={MEMBER_CONFLICT_NOTICE}
        actionLabel="Reload"
        onAction={() => window.location.reload()}
      />
    {:else if phase.kind === 'session'}
      <Notice
        kind="warning"
        testId="restore-session"
        title="Signed out"
        body="Your session has ended. Reload to sign in again."
        actionLabel="Reload"
        onAction={() => window.location.reload()}
      />
    {:else if phase.kind === 'unchanged'}
      <p class="restore-muted" role="status" data-testid="restore-unchanged">
        Nothing changed. Your profile already matches v{target.version}, so no new revision was
        added.
      </p>
    {:else}
      <p class="restore-muted">
        Your profile goes back to v{target.version} from {stamp.format(
          new Date(target.created_at)
        )}. A new revision is added, and no earlier revision is changed or removed.
      </p>
      {#if onlyPreview && !onlyPreview.isNoOp}
        <fieldset class="restore-modes" disabled={submitting}>
          <legend class="restore-modes-legend">How to restore</legend>
          <label class="restore-mode">
            <input
              type="radio"
              name="restore-mode"
              value="restore_only"
              bind:group={mode}
              data-testid="restore-mode-only"
            />
            <span class="restore-mode-text">
              <span class="restore-mode-title">Restore only</span>
              <span class="restore-mode-hint">
                Go back exactly. Anything added since is removed.
              </span>
            </span>
          </label>
          <label class="restore-mode">
            <input
              type="radio"
              name="restore-mode"
              value="restore_and_merge"
              bind:group={mode}
              data-testid="restore-mode-merge"
            />
            <span class="restore-mode-text">
              <span class="restore-mode-title">Restore and merge</span>
              <span class="restore-mode-hint">
                Pair recreated entries, keep newer ones and choose between versions.
              </span>
            </span>
          </label>
        </fieldset>
      {/if}
      {#if mergePreview}
        <RestoreMergePanel
          preview={mergePreview}
          version={target.version}
          disabled={submitting}
          onsectionpair={(current, restored) =>
            (choices = withSectionPair(choices, current, restored))}
          onentryaction={(id, action) => (choices = withEntryAction(choices, id, action))}
          onresolve={(id, keep) => (choices = withResolution(choices, id, keep))}
        />
      {/if}
      {#if preview?.isNoOp}
        <p class="restore-muted restore-noop" role="status" data-testid="restore-noop">
          Restoring v{target.version} makes no changes. Your profile already matches it.
        </p>
      {:else if preview}
        <div class="restore-summary" data-testid="restore-summary">
          {#if mergePreview}
            <h3 class="restore-summary-title">After restoring</h3>
          {/if}
          {#if preview.basicsChange}
            <section>
              <h3>Basics will change</h3>
            </section>
          {/if}
          {#each groups as group (group.key)}
            <section data-testid={`restore-group-${group.key}`}>
              <h3>{group.title}</h3>
              <ul>
                {#each group.items as item, i (i)}
                  <li>{item}</li>
                {/each}
              </ul>
            </section>
          {/each}
        </div>
      {/if}
    {/if}

    {#if submitError}
      <Notice
        kind="error"
        testId="restore-error"
        title="Restore failed"
        body={submitError}
        actionLabel="Retry"
        onAction={confirm}
        actionDisabled={submitting}
      />
    {/if}
  </div>
  <div class="restore-actions">
    <button
      type="button"
      class="button button--ghost"
      bind:this={cancelButton}
      onclick={() => dialog?.close()}
      disabled={submitting}
      data-testid="restore-cancel"
    >
      {nothingToConfirm || phase.kind === 'member' || phase.kind === 'session' ? 'Close' : 'Cancel'}
    </button>
    {#if phase.kind === 'ready' && preview && !preview.isNoOp}
      {#if mergePreview}
        <p
          id="restore-conflicts-left"
          class="restore-conflicts-left"
          role="status"
          data-testid="restore-conflicts-left"
        >
          {unresolved > 0
            ? `${plural(unresolved, 'conflict', 'conflicts')} left to resolve`
            : mergePreview.conflicts.length > 0
              ? 'All conflicts resolved'
              : ''}
        </p>
      {/if}
      <button
        type="button"
        class="button button--primary"
        onclick={confirm}
        disabled={submitting || blockedByConflicts}
        aria-describedby={mergePreview ? 'restore-conflicts-left' : undefined}
        data-testid="restore-confirm"
      >
        {submitting
          ? 'Restoring'
          : mergePreview
            ? `Restore and merge v${target.version}`
            : `Restore v${target.version}`}
      </button>
    {/if}
  </div>
</dialog>

<style>
  .restore-dialog {
    width: min(100% - 2 * var(--space-4), 28rem);
    max-height: min(85dvh, 40rem);
    padding: var(--space-6);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-lg);
    background-color: var(--bg-surface);
    color: var(--ink-primary);
    box-shadow: var(--shadow-menu);
  }

  .restore-dialog[open] {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
  }

  /* Merge choices need room: wider on desktop, the whole screen on phones (see below). */
  .restore-dialog--merge {
    width: min(100% - 2 * var(--space-4), 52rem);
    max-height: min(92dvh, 60rem);
  }

  .restore-dialog:modal {
    overscroll-behavior: contain;
  }

  .restore-dialog::backdrop {
    overscroll-behavior: contain;
    background-color: rgb(0 0 0 / 0.4);
  }

  @media (prefers-reduced-motion: no-preference) {
    .restore-dialog {
      transition:
        opacity 200ms cubic-bezier(0.2, 0, 0, 1),
        scale 200ms cubic-bezier(0.2, 0, 0, 1),
        display 200ms allow-discrete,
        overlay 200ms allow-discrete;
      opacity: 1;
      scale: 1;
    }

    @starting-style {
      .restore-dialog[open] {
        opacity: 0;
        scale: 0.96;
      }
    }
  }

  .restore-title {
    margin: 0;
    font-size: 1.125rem;
    font-weight: 600;
  }

  .restore-body {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
    flex: 1;
    min-height: 0;
    overflow-y: auto;
  }

  .restore-muted {
    margin: 0;
    font-size: 0.875rem;
    line-height: 1.55;
    color: var(--ink-secondary);
  }

  .restore-noop {
    padding: var(--space-3);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md);
    background-color: var(--bg-subtle);
    color: var(--ink-primary);
  }

  .restore-modes {
    display: grid;
    gap: var(--space-2);
    min-width: 0;
    margin: 0;
    padding: 0;
    border: 0;
  }

  @media (min-width: 40.0625rem) {
    .restore-dialog--merge .restore-modes {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
  }

  .restore-modes-legend {
    margin-bottom: var(--space-2);
    padding: 0;
    font-size: 0.875rem;
    font-weight: 600;
  }

  .restore-mode {
    display: flex;
    align-items: flex-start;
    gap: var(--space-3);
    min-height: 44px;
    padding: var(--space-3);
    border: 1px solid var(--border-strong);
    border-radius: var(--radius-md);
    background-color: var(--bg-surface);
    cursor: pointer;
    transition:
      background-color 120ms ease-out,
      border-color 120ms ease-out;
  }

  @media (hover: hover) {
    .restore-mode:hover {
      border-color: var(--accent);
      background-color: var(--bg-subtle);
    }
  }

  .restore-mode:has(input:checked) {
    border-color: var(--accent);
    background-color: var(--accent-soft);
  }

  .restore-mode:has(input:focus-visible) {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }

  .restore-mode:has(input:disabled) {
    opacity: 0.6;
    cursor: not-allowed;
  }

  .restore-mode input {
    flex: none;
    width: 1.25rem;
    height: 1.25rem;
    margin: 0.125rem 0 0;
    accent-color: var(--accent);
  }

  /* The visible focus ring is drawn on the whole option instead. */
  .restore-mode input:focus-visible {
    outline: none;
  }

  .restore-mode-text {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
  }

  .restore-mode-title {
    font-size: 0.9375rem;
    font-weight: 600;
  }

  .restore-mode-hint {
    font-size: 0.8125rem;
    line-height: 1.5;
    color: var(--ink-secondary);
  }

  .restore-summary-title {
    margin: 0;
    padding-top: var(--space-3);
    border-top: 1px solid var(--header-border);
    font-size: 1rem;
    font-weight: 600;
  }

  .restore-conflicts-left {
    flex: 1;
    align-self: center;
    margin: 0;
    font-size: 0.875rem;
    font-weight: 600;
    color: var(--ink-secondary);
  }

  .restore-conflicts-left:empty {
    display: none;
  }

  .restore-summary {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
  }

  .restore-summary h3 {
    margin: 0 0 var(--space-1);
    font-size: 0.9375rem;
    font-weight: 600;
  }

  .restore-summary ul {
    margin: 0;
    padding-left: var(--space-4);
    font-size: 0.875rem;
    color: var(--ink-secondary);
  }

  .restore-summary li {
    overflow-wrap: anywhere;
  }

  .restore-actions {
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    gap: var(--space-3);
    padding-top: var(--space-3);
    border-top: 1px solid var(--header-border);
  }

  .button--ghost {
    border-color: transparent;
    background-color: transparent;
  }

  .button--ghost:hover:not(:disabled) {
    border-color: transparent;
    background-color: var(--bg-subtle);
  }

  @media (prefers-reduced-motion: reduce) {
    .restore-mode {
      transition: none;
    }
  }

  @media (max-width: 40rem) {
    /* A full-screen sheet: the title and the actions stay put while the choices scroll. */
    .restore-dialog--merge {
      width: 100%;
      max-width: 100%;
      height: 100dvh;
      max-height: 100dvh;
      margin: 0;
      padding: var(--space-4);
      border: 0;
      border-radius: 0;
    }

    .restore-actions {
      flex-direction: column;
    }

    /* Read before both buttons on a phone, where the actions stack. */
    .restore-conflicts-left {
      order: -1;
      align-self: auto;
    }

    .restore-actions .button {
      width: 100%;
    }
  }
</style>
