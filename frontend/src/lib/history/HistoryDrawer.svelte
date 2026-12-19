<script lang="ts">
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { untrack } from 'svelte';
  import {
    MEMBER_CONFLICT_NOTICE,
    createApiClient,
    isMemberConflict,
    isPasswordChangeGate,
    type RevisionList,
    type RevisionSummary
  } from '#lib/api/client.ts';
  import {
    appendRevisions,
    groupRevisionBursts,
    mergeFirstPage,
    type RevisionBurst
  } from './burst.ts';

  type Problem = 'error' | 'member' | 'session' | null;
  type PageResult = { page: RevisionList } | { problem: 'error' | 'member' | 'session' };

  // refreshKey changes after a profile save completes.
  let { memberId, refreshKey = 0 }: { memberId: string; refreshKey?: number } = $props();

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
  // Each request takes a number; only the newest may write state, redirect or close the dialog.
  let requestSeq = 0;
  let seenRefreshKey = untrack(() => refreshKey);

  const bursts = $derived(groupRevisionBursts(revisions));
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
      gate = isPasswordChangeGate(response.status, error);
      if (isMemberConflict(response.status, error)) result = { problem: 'member' };
      else if (response.status === 401) result = { problem: 'session' };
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
    revisions = merged.revisions;
    nextBeforeVersion = merged.nextBeforeVersion;
    validated = true;
    if (selectedRevisionId && !revisions.some((r) => r.id === selectedRevisionId)) {
      selectedRevisionId = null;
    }
  }

  async function loadOlder() {
    if (nextBeforeVersion === null || loadingMore) return;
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
    revisions = appendRevisions(revisions, result.page.revisions);
    nextBeforeVersion = result.page.next_before_version;
  }

  async function openDrawer() {
    if (!dialog || dialog.open) return;
    // Safari does not focus a button on click, so the dialog would have nothing to return to.
    trigger?.focus();
    dialog.showModal();
    // Every open asks again: another tab or an agent may have saved, and the session may have changed.
    validated = false;
    await loadFirst();
  }

  function onClose() {
    trigger?.focus();
    // Abandon in-flight work so a late response cannot flip state under a closed drawer.
    requestSeq++;
    loading = false;
    loadingMore = false;
  }

  // The newest revision is the live profile; the History list never selects it implicitly.
  function select(revision: RevisionSummary) {
    selectedRevisionId = revision.id;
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
        () => window.location.reload(),
        false
      )}
    {:else if initialProblem === 'session'}
      {@render notice(
        'warning',
        'history-session',
        'Signed out',
        'Your session has ended. Reload to sign in again.',
        'Reload',
        () => window.location.reload(),
        false
      )}
    {:else if initialProblem === 'error'}
      {@render notice(
        'error',
        'history-error',
        'History unavailable',
        'Could not load your profile history.',
        loading ? 'Loading' : 'Retry',
        loadFirst,
        loading
      )}
    {:else if !validated}
      <p class="history-muted" role="status">Loading history</p>
    {:else if revisions.length === 0}
      <p class="history-muted" data-testid="history-empty">
        No saved revisions yet. Each save to your profile appears here.
      </p>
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
          loadingMore ? 'Loading' : 'Retry',
          loadOlder,
          loadingMore
        )}
      {:else if nextBeforeVersion !== null}
        <button
          type="button"
          class="button history-more"
          onclick={loadOlder}
          disabled={loadingMore}
          data-testid="history-load-older"
        >
          {loadingMore ? 'Loading' : 'Load older'}
        </button>
      {/if}
    {/if}
  </div>
</dialog>

{#snippet notice(
  kind: 'warning' | 'error',
  testId: string,
  title: string,
  body: string,
  actionLabel: string,
  onAction: () => void,
  disabled: boolean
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
    <button type="button" class="button notice-action" onclick={onAction} {disabled}>
      {actionLabel}
    </button>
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

  .notice {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr) auto;
    align-items: start;
    gap: var(--space-3);
    padding: var(--space-3) var(--space-4);
    border: 1px solid;
    border-radius: var(--radius-md);
    font-size: 0.875rem;
    line-height: 1.5;
  }

  .notice-icon {
    inline-size: 20px;
    block-size: 20px;
    margin-top: 1px;
    fill: none;
    stroke: currentColor;
    stroke-width: 1.6;
    stroke-linecap: round;
    stroke-linejoin: round;
  }

  .notice-body {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
  }

  .notice p {
    margin: 0;
    max-width: 68ch;
  }

  .notice-title {
    font-weight: 600;
  }

  .notice-action {
    align-self: center;
    border-color: currentColor;
    background-color: transparent;
    color: inherit;
    white-space: nowrap;
  }

  /* The global pressed state would put amber text on blue; keep the banner's own colours. */
  .notice-action:hover:not(:disabled),
  .notice-action:active:not(:disabled) {
    border-color: currentColor;
    background-color: transparent;
    color: inherit;
  }

  .notice--warning {
    background-color: var(--status-degraded-bg);
    border-color: var(--status-degraded-border);
    color: var(--status-degraded);
  }

  .notice--error {
    background-color: var(--status-error-bg);
    border-color: var(--status-error-bg);
    color: var(--status-error);
  }
</style>
