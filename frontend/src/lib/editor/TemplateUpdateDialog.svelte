<script lang="ts">
  import { onMount, untrack } from 'svelte';
  import type { ApiError } from '#lib/api/client.ts';
  import { createMemberClient } from '#lib/api/member-client.ts';
  import { isRefused } from '#lib/api/refused.svelte.ts';
  import type { paths } from '#lib/api/schema.d.ts';
  import { randomId } from '../drafts/storage.ts';
  import '../ui/notice.css';
  import Notice from '../ui/Notice.svelte';
  import type { Theme } from './draft-state.ts';
  import type { PreviewResult } from './request-builder.ts';

  type ApiPreviewBody =
    paths['/api/v1/documents/preview']['post']['requestBody']['content']['application/json'];
  type Side = 'current' | 'updated';
  type Failure = { side: Side; body: string; retryable: boolean };

  let {
    memberId,
    currentVersion,
    latestVersion,
    build,
    applyUnavailable = null,
    onConfirm,
    onClose
  }: {
    memberId: string;
    currentVersion: number;
    latestVersion: number;
    // Builds the request for the pinned version (no template version) or the updated one.
    build: (opts: { templateVersion?: number }, draftId: string) => PreviewResult;
    // Set when the member cannot save the opt-in yet; the comparison stays readable.
    applyUnavailable?: string | null;
    onConfirm: (version: number, theme: Theme) => void;
    onClose: () => void;
  } = $props();

  // One ephemeral id for both previews, kept in memory only (rest-routes.md section 11.3).
  const draftId = randomId();
  const client = createMemberClient(untrack(() => memberId));
  let dialog = $state<HTMLDialogElement | null>(null);
  let cancelButton = $state<HTMLButtonElement | null>(null);
  let currentUrls = $state.raw<string[]>([]);
  let updatedUrls = $state.raw<string[]>([]);
  let updatedTheme = $state.raw<Theme | null>(null);
  let loading = $state<Side | null>(null);
  let failure = $state.raw<Failure | null>(null);
  let attempt = 0;
  let running: AbortController | null = null;
  let gone = false;
  let accepted = false;

  const ready = $derived(
    loading === null && failure === null && updatedTheme !== null && applyUnavailable === null
  );

  function revoke(urls: string[]) {
    for (const url of urls) URL.revokeObjectURL(url);
  }

  function clearSide(side: Side) {
    if (side === 'current') {
      revoke(currentUrls);
      currentUrls = [];
    } else {
      revoke(updatedUrls);
      updatedUrls = [];
      updatedTheme = null;
    }
  }

  function clearPages() {
    clearSide('current');
    clearSide('updated');
  }

  function blockedText(reason: Extract<PreviewResult, { ok: false }>['reason']): string {
    return reason === 'untitled'
      ? 'Enter a title to compare template versions.'
      : 'Some selected items are no longer in your profile. Review the profile changes to compare.';
  }

  function problemText(status: number, error: ApiError | undefined): string {
    if (status === 503) return 'The preview is busy. Retry shortly.';
    const detail = error?.details?.[0];
    if (status === 409 && detail?.field === 'draft_id') {
      return 'The preview was replaced by a newer request. Retry.';
    }
    if (status === 400 && detail?.field && detail.message) {
      return `${detail.field}: ${detail.message}`;
    }
    return error?.message || `The server could not make a preview (HTTP ${status}).`;
  }

  async function requestSide(
    side: Side,
    opts: { templateVersion?: number },
    mine: number
  ): Promise<boolean> {
    const built = build(opts, draftId);
    if (mine !== attempt) return false;
    if (!built.ok) {
      loading = null;
      failure = { side, body: blockedText(built.reason), retryable: false };
      return false;
    }
    loading = side;
    const call = new AbortController();
    running = call;
    try {
      const { data, error, response } = await client.POST('/api/v1/documents/preview', {
        body: built.body as unknown as ApiPreviewBody,
        signal: call.signal
      });
      if (mine !== attempt || gone) return false;
      if (isRefused()) {
        clearPages();
        loading = null;
        return false;
      }
      if (response.ok && data) {
        const urls = (data.pages ?? []).map((page) =>
          URL.createObjectURL(new Blob([page], { type: 'image/svg+xml' }))
        );
        if (side === 'current') {
          revoke(currentUrls);
          currentUrls = urls;
        } else {
          revoke(updatedUrls);
          updatedUrls = urls;
          updatedTheme = data.theme as unknown as Theme;
        }
        failure = null;
        return true;
      }
      loading = null;
      failure = { side, body: problemText(response.status, error), retryable: true };
      return false;
    } catch {
      if (mine !== attempt || gone) return false;
      if (isRefused()) {
        clearPages();
        loading = null;
        return false;
      }
      if (call.signal.aborted) return false;
      loading = null;
      failure = {
        side,
        body: 'Could not reach the server. Retry when the connection is back.',
        retryable: true
      };
      return false;
    } finally {
      if (running === call) running = null;
    }
  }

  async function loadCurrent() {
    const mine = ++attempt;
    running?.abort();
    loading = null;
    failure = null;
    clearPages();
    const ok = await requestSide('current', {}, mine);
    if (!ok || mine !== attempt) return;
    const updated = await requestSide('updated', { templateVersion: latestVersion }, mine);
    if (updated && mine === attempt) loading = null;
  }

  async function loadUpdated() {
    const mine = ++attempt;
    running?.abort();
    loading = null;
    failure = null;
    clearSide('updated');
    const ok = await requestSide('updated', { templateVersion: latestVersion }, mine);
    if (ok && mine === attempt) loading = null;
  }

  function retry() {
    if (!failure?.retryable) return;
    if (failure.side === 'updated') void loadUpdated();
    else void loadCurrent();
  }

  function confirm() {
    if (!ready || !updatedTheme || applyUnavailable !== null) return;
    accepted = true;
    const theme = updatedTheme;
    dialog?.close();
    onConfirm(latestVersion, theme);
  }

  function closed() {
    if (!accepted) onClose();
  }

  onMount(() => {
    dialog?.showModal();
    cancelButton?.focus();
    void loadCurrent();
    return () => {
      gone = true;
      attempt += 1;
      running?.abort();
      revoke(currentUrls);
      revoke(updatedUrls);
    };
  });
</script>

<dialog
  class="update-dialog"
  bind:this={dialog}
  aria-labelledby="template-update-title"
  onclose={closed}
  data-testid="template-update-dialog"
>
  <header class="update-header">
    <h2 id="template-update-title">Template update</h2>
    <span class="versions">v{currentVersion} &rarr; v{latestVersion}</span>
  </header>

  <div class="update-body" aria-busy={loading !== null}>
    <p class="lead-text">
      Compare the current and updated layout before choosing. This resume stays on v{currentVersion}
      unless you choose to update and save.
    </p>

    {#if applyUnavailable}
      <Notice
        kind="warning"
        testId="template-update-unavailable"
        title="Editing is unavailable"
        body={applyUnavailable}
      />
    {/if}

    {#if failure}
      <Notice
        kind="warning"
        testId="template-update-notice"
        title={failure.side === 'updated'
          ? 'Updated preview unavailable'
          : 'Current preview unavailable'}
        body={failure.body}
        actionLabel={failure.retryable ? 'Retry' : undefined}
        onAction={failure.retryable ? retry : undefined}
      />
    {/if}

    <div class="compare-grid">
      <section class="side" data-testid="template-current" aria-labelledby="template-current-title">
        <h3 id="template-current-title">Current (v{currentVersion})</h3>
        {#if currentUrls.length}
          {#each currentUrls as url, i (url)}
            <div class="paper">
              <img src={url} alt="Current template page {i + 1} of {currentUrls.length}" />
            </div>
          {/each}
        {:else if loading === 'current' || loading === 'updated'}
          <p class="status" role="status">Preparing preview…</p>
        {/if}
      </section>

      <section class="side" data-testid="template-updated" aria-labelledby="template-updated-title">
        <h3 id="template-updated-title">Updated (v{latestVersion})</h3>
        {#if updatedUrls.length}
          {#each updatedUrls as url, i (url)}
            <div class="paper">
              <img src={url} alt="Updated template page {i + 1} of {updatedUrls.length}" />
            </div>
          {/each}
        {:else if loading === 'current'}
          <p class="status">Waiting for the current preview…</p>
        {:else if loading === 'updated'}
          <p class="status" role="status">Preparing preview…</p>
        {/if}
      </section>
    </div>
  </div>

  <footer class="actions">
    <button
      type="button"
      class="button button--ghost"
      bind:this={cancelButton}
      onclick={() => dialog?.close()}
    >
      Cancel
    </button>
    <button
      type="button"
      class="button button--primary"
      disabled={!ready}
      onclick={confirm}
      data-testid="use-template-update"
    >
      Use Template v{latestVersion}
    </button>
  </footer>
</dialog>

<style>
  .update-dialog {
    width: min(100% - 2 * var(--space-4), 52rem);
    max-height: min(92dvh, 60rem);
    padding: var(--space-6);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-lg);
    background-color: var(--bg-surface);
    color: var(--ink-primary);
    box-shadow: var(--shadow-menu);
  }

  .update-dialog[open] {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
  }

  .update-dialog:modal {
    overscroll-behavior: contain;
  }

  .update-dialog::backdrop {
    overscroll-behavior: contain;
    background-color: rgb(0 0 0 / 0.4);
  }

  @media (prefers-reduced-motion: no-preference) {
    .update-dialog {
      transition:
        opacity 200ms cubic-bezier(0.2, 0, 0, 1),
        scale 200ms cubic-bezier(0.2, 0, 0, 1),
        display 200ms allow-discrete,
        overlay 200ms allow-discrete;
      opacity: 1;
      scale: 1;
    }

    @starting-style {
      .update-dialog[open] {
        opacity: 0;
        scale: 0.96;
      }
    }
  }

  .update-header {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
  }

  .update-header h2 {
    margin: 0;
    font-size: 1.125rem;
    font-weight: 600;
  }

  .versions {
    padding: 0 var(--space-2);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-sm);
    background-color: var(--bg-subtle);
    color: var(--ink-secondary);
    font-family: var(--font-mono);
    font-size: 0.75rem;
  }

  .update-body {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
    flex: 1;
    min-height: 0;
    overflow-y: auto;
  }

  .lead-text {
    margin: 0;
    font-size: 0.875rem;
    line-height: 1.5;
    color: var(--ink-secondary);
  }

  .compare-grid {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    align-items: start;
    gap: var(--space-4);
  }

  .side {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
    min-width: 0;
  }

  .side h3 {
    margin: 0;
    font-size: 0.9375rem;
    font-weight: 600;
  }

  .status {
    margin: 0;
    font-size: 0.875rem;
    color: var(--ink-secondary);
  }

  /* Paper stays white in both themes; the SVG draws the document's own colours. */
  .paper {
    background-color: var(--paper);
    box-shadow: var(--shadow-card);
    border: 1px solid var(--border-subtle);
  }

  .paper img {
    display: block;
    width: 100%;
    height: auto;
  }

  .actions {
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
    /* A full-screen sheet: the title and actions stay put while the previews scroll. */
    .update-dialog {
      width: 100%;
      max-width: 100%;
      height: 100dvh;
      max-height: 100dvh;
      margin: 0;
      padding: var(--space-4);
      border: 0;
      border-radius: 0;
    }

    .compare-grid {
      grid-template-columns: minmax(0, 1fr);
    }

    .actions {
      flex-direction: column;
    }

    .actions .button {
      width: 100%;
    }
  }
</style>
