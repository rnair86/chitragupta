<script lang="ts">
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { tick } from 'svelte';
  import { MEMBER_CONFLICT_NOTICE, createApiClient, type DocumentView } from '#lib/api/client.ts';
  import { diffDocumentRevisions } from './diff.ts';
  import { formatTime, savedBy } from './resume-view.ts';
  import DocumentRestoreDialog from './DocumentRestoreDialog.svelte';
  import SnapshotDiffView from '../history/SnapshotDiffView.svelte';
  import type { SnapshotDiff } from '../history/diff.ts';
  import { refusal } from '../history/refusal.ts';
  import Notice from '#lib/ui/Notice.svelte';

  let {
    memberId,
    view,
    unsavedEdits,
    onrestored,
    onrefresh
  }: {
    memberId: string;
    view: DocumentView;
    // The editor holds edits against the current head, which a restore would strand.
    unsavedEdits: boolean;
    onrestored: () => Promise<void>;
    // Reads the page again without changing which revision is shown.
    onrefresh: () => Promise<void>;
  } = $props();

  type Compare =
    | { status: 'loading' }
    | { status: 'error' | 'unsupported' | 'member' | 'session' }
    | { status: 'ready'; diff: SnapshotDiff };

  type Revision = DocumentView['revision'];

  const latest = $derived(view.document.version);
  const shown = $derived(view.revision.version);
  const versions = $derived(view.revisions.map((r) => r.version));

  let dialog = $state<HTMLDialogElement | null>(null);
  let trigger = $state<HTMLButtonElement | null>(null);
  let status = $state<HTMLElement | null>(null);
  let olderVersion = $state(1);
  let newerVersion = $state(1);
  let compare = $state.raw<Compare>({ status: 'loading' });
  let restoring = $state<number | null>(null);
  let restoredNotice = $state('');
  // Revisions never change, so one fetched for a comparison is kept while the drawer is open.
  let fetched: Record<number, Revision> = {};
  let sequence = 0;

  async function revision(version: number): Promise<Revision | Compare['status']> {
    if (version === view.revision.version) return view.revision;
    const kept = fetched[version];
    if (kept) return kept;
    try {
      const { data, error, response } = await createApiClient(undefined, memberId).GET(
        '/api/v1/documents/{document_id}',
        { params: { path: { document_id: view.document.id }, query: { version } } }
      );
      const refused = refusal(response.status, error);
      if (refused === 'gate') {
        dialog?.close();
        await goto(resolve('/change-password'));
        return 'loading';
      }
      if (refused) return refused;
      if (!data) return 'error';
      fetched[version] = data.revision;
      return data.revision;
    } catch {
      return 'error';
    }
  }

  async function runCompare() {
    const mine = ++sequence;
    compare = { status: 'loading' };
    const sides = await Promise.all([revision(olderVersion), revision(newerVersion)]);
    if (mine !== sequence) return;
    const failed = sides.filter((side) => typeof side === 'string');
    if (failed.length) {
      // A refused account outranks a plain failure, and nothing held from before is kept.
      const refused = failed.find((side) => side === 'member' || side === 'session');
      if (refused) fetched = {};
      compare = { status: refused ?? (failed[0] === 'loading' ? 'loading' : 'error') };
      return;
    }
    const [older, newer] = sides as Revision[];
    const diff = diffDocumentRevisions(older, newer);
    compare = diff ? { status: 'ready', diff } : { status: 'unsupported' };
  }

  function openCompare() {
    if (!dialog || dialog.open) return;
    // Safari does not focus a button on click, so the dialog would have nothing to return to.
    trigger?.focus();
    const other = shown === latest ? Math.max(...versions.filter((v) => v < latest)) : latest;
    olderVersion = Math.min(shown, other);
    newerVersion = Math.max(shown, other);
    dialog.showModal();
    void runCompare();
  }

  // The lower version is always Older, whichever select it was picked in.
  function pick(side: 'older' | 'newer', event: Event) {
    const version = Number((event.currentTarget as HTMLSelectElement).value);
    const other = side === 'older' ? newerVersion : olderVersion;
    olderVersion = Math.min(version, other);
    newerVersion = Math.max(version, other);
    void runCompare();
  }

  function closed() {
    sequence++;
    fetched = {};
    trigger?.focus();
  }

  function discardHeld(kind: 'member' | 'session') {
    sequence++;
    fetched = {};
    compare = { status: kind };
  }

  async function restored(version: number) {
    const from = restoring;
    restoring = null;
    dialog?.close();
    await onrestored();
    restoredNotice = `Restored v${from} as revision ${version}.`;
    await tick();
    status?.focus();
  }
</script>

<section class="panel" aria-labelledby="revisions-heading">
  <h2 id="revisions-heading">Revisions</h2>
  <ul class="revisions">
    {#each view.revisions as item (item.id)}
      <li>
        <a
          class="revision"
          href="{resolve('/documents/[id]', { id: view.document.id })}?version={item.version}"
          aria-current={item.version === shown ? 'true' : undefined}
        >
          <span class="revision-title">
            Revision {item.version}
            {#if item.version === latest}<span class="latest">Latest</span>{/if}
          </span>
          <span>{savedBy(item)}</span>
          <time datetime={item.created_at}>{formatTime(item.created_at)}</time>
        </a>
      </li>
    {/each}
  </ul>

  {#if view.revisions.length > 1}
    <div class="revision-actions">
      <button
        type="button"
        class="button"
        bind:this={trigger}
        onclick={openCompare}
        data-testid="document-compare-open"
      >
        Compare Revisions
      </button>
      {#if shown !== latest && !unsavedEdits}
        <button
          type="button"
          class="button"
          onclick={() => (restoring = shown)}
          data-testid="document-restore"
        >
          Restore this version
        </button>
      {/if}
    </div>
    {#if unsavedEdits}
      <p class="side-note" data-testid="document-restore-blocked">
        Restoring is off while you have unsaved edits. Continue Editing to save or undo them first.
      </p>
    {/if}
  {/if}
  <p
    class="restored"
    role="status"
    tabindex="-1"
    bind:this={status}
    data-testid="document-restored"
  >
    {restoredNotice}
  </p>
  <p class="side-note">Saved revisions never change, even when your profile does.</p>
</section>

<dialog
  class="compare-drawer"
  bind:this={dialog}
  aria-labelledby="document-compare-title"
  onclose={closed}
  data-testid="document-compare"
>
  <header class="compare-header">
    <h2 id="document-compare-title">Compare revisions</h2>
    <button type="button" class="button button--ghost" onclick={() => dialog?.close()}>
      Close
    </button>
  </header>

  <div class="compare-body" aria-busy={compare.status === 'loading'}>
    <div class="compare-pickers">
      {@render picker('older', 'Older', olderVersion)}
      {@render picker('newer', 'Newer', newerVersion)}
    </div>

    {#if olderVersion === newerVersion}
      <p class="side-note" role="status">Pick two different revisions to compare.</p>
    {:else if compare.status === 'loading'}
      <p class="side-note" role="status">Comparing revisions</p>
    {:else if compare.status === 'ready'}
      <!-- The change groups are level 4 headings, so the drawer needs the level between. -->
      <h3 class="visually-hidden">Changes</h3>
      <SnapshotDiffView diff={compare.diff} />
    {:else if compare.status === 'unsupported'}
      <Notice
        kind="error"
        testId="document-compare-unsupported"
        title="Cannot compare these revisions"
        body="One of them uses a newer format than this page can show. Reload to get the latest page."
        actionLabel="Reload"
        onAction={() => window.location.reload()}
      />
    {:else if compare.status === 'member'}
      <Notice
        kind="warning"
        testId="document-compare-member"
        title="Account not confirmed"
        body={MEMBER_CONFLICT_NOTICE}
        actionLabel="Reload"
        onAction={() => window.location.reload()}
      />
    {:else if compare.status === 'session'}
      <Notice
        kind="warning"
        testId="document-compare-session"
        title="Signed out"
        body="Your session has ended. Reload to sign in again."
        actionLabel="Reload"
        onAction={() => window.location.reload()}
      />
    {:else}
      <Notice
        kind="error"
        testId="document-compare-error"
        title="Comparison unavailable"
        body="Could not load these revisions."
        actionLabel="Retry"
        onAction={runCompare}
      />
    {/if}
  </div>

  {#if olderVersion !== newerVersion && compare.status === 'ready'}
    <footer class="compare-footer">
      {#if unsavedEdits}
        <p class="side-note">Restoring is off while you have unsaved edits.</p>
      {:else}
        <button
          type="button"
          class="button button--primary"
          onclick={() => (restoring = olderVersion)}
          data-testid="document-compare-restore"
        >
          Restore v{olderVersion}
        </button>
      {/if}
    </footer>
  {/if}
</dialog>

{#if restoring !== null}
  <DocumentRestoreDialog
    {memberId}
    documentId={view.document.id}
    version={restoring}
    {latest}
    onrestored={restored}
    onstale={onrefresh}
    onrefused={discardHeld}
    ongate={() => {
      restoring = null;
      dialog?.close();
      void goto(resolve('/change-password'));
    }}
    onclose={(uncertain) => {
      restoring = null;
      if (uncertain) void onrefresh();
    }}
  />
{/if}

{#snippet picker(side: 'older' | 'newer', label: string, value: number)}
  <label class="field">
    <span class="field-label">{label}</span>
    <select
      name={side}
      class="input compare-select"
      {value}
      onchange={(event) => pick(side, event)}
    >
      {#each view.revisions as item (item.id)}
        <!-- Short, so the choice is not cut off on a phone. -->
        <option value={item.version}>
          v{item.version} · {item.created_by === 'agent' ? (item.api_token_name ?? 'Agent') : 'You'}
        </option>
      {/each}
    </select>
  </label>
{/snippet}

<style>
  h2 {
    margin: 0;
    font-family: var(--font-display);
    font-size: 1rem;
    font-weight: 600;
  }

  .revisions {
    margin: var(--space-3) 0;
    padding: 0;
    list-style: none;
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }

  .revision {
    display: flex;
    flex-direction: column;
    padding: var(--space-2) var(--space-3);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md);
    color: var(--ink-secondary);
    font-size: 0.8125rem;
    text-decoration: none;
    overflow-wrap: anywhere;
    transition:
      background-color 120ms ease-out,
      border-color 120ms ease-out;
  }

  .revision:hover {
    background-color: var(--bg-subtle);
    color: var(--ink-primary);
  }

  .revision[aria-current='true'] {
    border-color: var(--accent);
    background-color: var(--accent-soft);
    color: var(--ink-primary);
  }

  .revision-title {
    display: flex;
    justify-content: space-between;
    gap: var(--space-2);
    font-size: 0.875rem;
    font-weight: 600;
    color: var(--ink-primary);
  }

  .latest {
    font-size: 0.75rem;
    font-weight: 500;
  }

  .revision-actions {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    margin-bottom: var(--space-3);
  }

  .side-note {
    margin: 0 0 var(--space-2);
    font-size: 0.75rem;
    color: var(--ink-secondary);
  }

  .restored {
    margin: 0;
    font-size: 0.8125rem;
    font-weight: 600;
  }

  .restored:not(:empty) {
    margin-bottom: var(--space-2);
  }

  .visually-hidden {
    position: absolute;
    width: 1px;
    height: 1px;
    margin: 0;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }

  .compare-drawer {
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

  .compare-drawer[open] {
    display: flex;
    flex-direction: column;
  }

  .compare-drawer:modal {
    overscroll-behavior: contain;
  }

  .compare-drawer::backdrop {
    overscroll-behavior: contain;
    background-color: rgb(0 0 0 / 0.4);
  }

  @media (prefers-reduced-motion: no-preference) {
    .compare-drawer {
      transition:
        translate 200ms cubic-bezier(0.2, 0, 0, 1),
        display 200ms allow-discrete,
        overlay 200ms allow-discrete;
      translate: 0 0;
    }

    @starting-style {
      .compare-drawer[open] {
        translate: 100% 0;
      }
    }
  }

  .compare-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-3);
    padding: var(--space-3) var(--space-4);
    border-bottom: 1px solid var(--header-border);
  }

  .compare-header h2 {
    font-size: 1.125rem;
  }

  .compare-body {
    display: flex;
    flex: 1;
    flex-direction: column;
    gap: var(--space-3);
    min-height: 0;
    overflow-y: auto;
    padding: var(--space-4);
  }

  .compare-pickers {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: var(--space-3);
  }

  /* 16px keeps iOS Safari from zooming on focus. */
  .compare-select {
    width: 100%;
    min-height: 44px;
    font-size: 1rem;
  }

  .compare-footer {
    display: flex;
    flex-direction: column;
    padding: var(--space-3) var(--space-4);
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
    .compare-drawer {
      width: 100%;
      border-left: 0;
    }
  }
</style>
