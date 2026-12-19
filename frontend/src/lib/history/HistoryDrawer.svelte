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
  import { appendRevisions, groupRevisionBursts, type RevisionBurst } from './burst.ts';

  type Problem = 'error' | 'member' | null;
  type PageResult = { page: RevisionList } | { problem: 'error' | 'member' };

  // refreshKey changes after a profile save; the drawer then reloads its first page on next view.
  let { memberId, refreshKey = 0 }: { memberId: string; refreshKey?: number } = $props();

  let dialog = $state<HTMLDialogElement | null>(null);
  let trigger = $state<HTMLButtonElement | null>(null);
  let revisions = $state<RevisionSummary[]>([]);
  let nextBeforeVersion = $state<number | null>(null);
  let loaded = $state(false);
  let loading = $state(false);
  let loadingMore = $state(false);
  let initialProblem = $state<Problem>(null);
  let moreProblem = $state<Problem>(null);
  let selectedRevisionId = $state<string | null>(null);
  let expanded = $state<Record<string, boolean>>({});
  let stale = $state(false);
  // A reload or an older request can resolve late; only the newest request may write state.
  let requestSeq = 0;
  let seenRefreshKey = untrack(() => refreshKey);

  const bursts = $derived(groupRevisionBursts(revisions));
  const stamp = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' });

  $effect.pre(() => {
    if (refreshKey !== seenRefreshKey) {
      seenRefreshKey = refreshKey;
      stale = true;
    }
  });

  function resetForMember() {
    // The held list may belong to another account once the member check refuses a request.
    revisions = [];
    nextBeforeVersion = null;
    selectedRevisionId = null;
    expanded = {};
    loaded = false;
  }

  async function fetchPage(beforeVersion: number | null) {
    const client = createApiClient(undefined, memberId);
    return client.GET('/api/v1/profile/revisions', {
      params: { query: beforeVersion === null ? {} : { before_version: beforeVersion } }
    });
  }

  // Returns the page, or the problem that stopped it. A password gate redirects and returns null.
  async function request(beforeVersion: number | null): Promise<PageResult | null> {
    try {
      const { data, error, response } = await fetchPage(beforeVersion);
      if (isPasswordChangeGate(response.status, error)) {
        dialog?.close();
        await goto(resolve('/change-password'));
        return null;
      }
      if (isMemberConflict(response.status, error)) return { problem: 'member' as const };
      if (!response.ok || !data) return { problem: 'error' as const };
      return { page: data };
    } catch {
      return { problem: 'error' as const };
    }
  }

  async function loadFirst() {
    const seq = ++requestSeq;
    loading = true;
    loadingMore = false;
    initialProblem = null;
    moreProblem = null;
    const result = await request(null);
    if (seq !== requestSeq) return;
    loading = false;
    if (!result) return;
    if ('problem' in result) {
      if (result.problem === 'member') resetForMember();
      initialProblem = result.problem;
      return;
    }
    revisions = result.page.revisions;
    nextBeforeVersion = result.page.next_before_version;
    loaded = true;
    stale = false;
    // A selection that fell outside the reloaded first page keeps its place only if still listed.
    if (selectedRevisionId && !revisions.some((r) => r.id === selectedRevisionId)) {
      selectedRevisionId = null;
    }
  }

  async function loadOlder() {
    if (nextBeforeVersion === null || loadingMore) return;
    const seq = ++requestSeq;
    loadingMore = true;
    moreProblem = null;
    const result = await request(nextBeforeVersion);
    if (seq !== requestSeq) return;
    loadingMore = false;
    if (!result) return;
    if ('problem' in result) {
      if (result.problem === 'member') {
        resetForMember();
        initialProblem = 'member';
      } else {
        moreProblem = result.problem;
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
    if (!loaded || stale || initialProblem) {
      await loadFirst();
    }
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
      <div class="history-notice history-notice--warning" role="alert" data-testid="history-member">
        <p>{MEMBER_CONFLICT_NOTICE}</p>
        <button type="button" class="button" onclick={() => window.location.reload()}>
          Reload
        </button>
      </div>
    {:else if initialProblem === 'error'}
      <div class="history-notice history-notice--error" role="alert" data-testid="history-error">
        <p>Could not load your profile history.</p>
        <button type="button" class="button" onclick={loadFirst} disabled={loading}>
          {loading ? 'Loading' : 'Retry'}
        </button>
      </div>
    {:else if loading && !loaded}
      <p class="history-muted" role="status">Loading history</p>
    {:else if loaded && revisions.length === 0}
      <p class="history-muted" data-testid="history-empty">
        No saved revisions yet. Each save to your profile appears here.
      </p>
    {:else if loaded}
      <ol class="history-list" data-testid="history-list">
        {#each bursts as burst (burst.key)}
          {@const newest = burst.revisions[0]}
          <li class="history-group" data-testid="history-burst">
            {#if burst.revisions.length > 1}
              <button
                type="button"
                class="history-row history-burst-toggle"
                aria-expanded={!!expanded[burst.key]}
                aria-controls={`burst-${burst.key}`}
                onclick={() => toggle(burst)}
                data-selected={(burstContainsSelection(burst) && !expanded[burst.key]) || undefined}
              >
                <span class="history-row-main">
                  <span class="history-row-title">
                    {burst.revisions.length} saves by {actor(burst.createdBy, burst.tokenName)}
                  </span>
                  <span class="history-row-meta">
                    {when(newest.created_at)}
                    {#if burstContainsSelection(burst) && !expanded[burst.key]}
                      · Selected
                    {/if}
                  </span>
                </span>
                <span class="history-chevron" aria-hidden="true">
                  {expanded[burst.key] ? '−' : '+'}
                </span>
              </button>
              {#if expanded[burst.key]}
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
        <div
          class="history-notice history-notice--error"
          role="alert"
          data-testid="history-more-error"
        >
          <p>Could not load older revisions. The ones above are still here.</p>
          <button type="button" class="button" onclick={loadOlder} disabled={loadingMore}>
            {loadingMore ? 'Loading' : 'Retry'}
          </button>
        </div>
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
    transition:
      background-color 120ms ease-out,
      border-color 120ms ease-out;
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
    gap: 0.125rem;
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

  .history-notice {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: var(--space-2);
    margin-top: var(--space-4);
    padding: var(--space-3);
    border: 1px solid;
    border-radius: var(--radius-md);
    font-size: 0.875rem;
  }

  .history-notice:first-child {
    margin-top: 0;
  }

  .history-notice p {
    margin: 0;
  }

  .history-notice--warning {
    background-color: var(--status-degraded-bg);
    border-color: var(--status-degraded-border);
    color: var(--status-degraded);
  }

  .history-notice--error {
    background-color: var(--status-error-bg);
    border-color: var(--status-error-bg);
    color: var(--status-error);
  }
</style>
