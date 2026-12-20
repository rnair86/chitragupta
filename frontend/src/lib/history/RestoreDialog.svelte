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
  import { buildRestoreOnlyPreview, type RestoreOnlyPreview } from './restore-preview.ts';

  type Phase =
    | { kind: 'loading' }
    | { kind: 'load-error' }
    | { kind: 'ready'; preview: RestoreOnlyPreview; currentRevisionId: string }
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
      phase = {
        kind: 'ready',
        preview: buildRestoreOnlyPreview(targetSnapshot, currentSnapshot),
        currentRevisionId: latest.id
      };
    } catch {
      if (mine === seq) phase = { kind: 'load-error' };
    }
  }

  async function confirm() {
    if (phase.kind !== 'ready' || submitting) return;
    const { currentRevisionId } = phase;
    submitting = true;
    submitError = null;
    let outcome: 'restored' | 'unchanged' | 'stale' | Refusal | 'lost' | 'rejected';
    let rejection = '';
    try {
      const { data, error, response } = await createApiClient(undefined, memberId).POST(
        '/api/v1/profile/revisions/{revision_id}/restore',
        {
          params: { path: { revision_id: target.id } },
          body: { current_revision_id: currentRevisionId, mode: 'restore_only' }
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

  const groups = $derived.by(() => {
    if (phase.kind !== 'ready') return [];
    const p = phase.preview;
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
        items: p.hiddenSections.map((s) =>
          s.removedEntryCount > 0
            ? `${s.title}: ${s.alreadyHidden ? 'section stays hidden' : 'section hidden'}, its ${plural(s.removedEntryCount, 'entry', 'entries')} removed`
            : `${s.title}: section hidden`
        )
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
    return list;
  });

  const nothingToConfirm = $derived(
    phase.kind === 'unchanged' || (phase.kind === 'ready' && phase.preview.isNoOp)
  );
</script>

<dialog
  class="restore-dialog"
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
      {#if phase.preview.isNoOp}
        <p class="restore-muted restore-noop" role="status" data-testid="restore-noop">
          Restoring v{target.version} makes no changes. Your profile already matches it.
        </p>
      {:else}
        <div class="restore-summary" data-testid="restore-summary">
          {#if phase.preview.basicsChange}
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
    {#if phase.kind === 'ready' && !phase.preview.isNoOp}
      <button
        type="button"
        class="button button--primary"
        onclick={confirm}
        disabled={submitting}
        data-testid="restore-confirm"
      >
        {submitting ? 'Restoring' : `Restore v${target.version}`}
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

  @media (max-width: 40rem) {
    .restore-actions {
      flex-direction: column;
    }

    .restore-actions .button {
      width: 100%;
    }
  }
</style>
