<script lang="ts">
  import { onMount, tick } from 'svelte';
  import type { DocumentView } from '#lib/api/client.ts';
  import { diffDocumentRevisions, type ComparedRevision } from '../documents/diff.ts';
  import { savedBy } from '../documents/resume-view.ts';
  import SnapshotDiffView from '../history/SnapshotDiffView.svelte';
  import '../history/diff-marks.css';
  import '../profile/confirm-dialog.css';

  let {
    latest,
    draft,
    baseVersion,
    jdEdited,
    busy,
    onSaveMine,
    onDiscard,
    onClose
  }: {
    // The newer saved head the draft has not seen.
    latest: DocumentView;
    draft: ComparedRevision;
    baseVersion: number;
    jdEdited: boolean;
    busy: boolean;
    onSaveMine: () => void;
    onDiscard: () => void;
    onClose: () => void;
  } = $props();

  const head = $derived(latest.document.version);
  const diff = $derived(diffDocumentRevisions(latest.revision, draft));

  let dialog: HTMLDialogElement;
  let confirming = $state(false);
  let discardButton = $state<HTMLButtonElement | null>(null);
  let keepButton = $state<HTMLButtonElement | null>(null);
  let editButton = $state<HTMLButtonElement | null>(null);

  onMount(() => {
    dialog.showModal();
    // The safe action, not the first button, takes focus.
    editButton?.focus();
  });

  async function ask(next: boolean) {
    confirming = next;
    await tick();
    (next ? keepButton : discardButton)?.focus();
  }
</script>

<dialog
  class="profile-confirm stale-dialog"
  bind:this={dialog}
  aria-labelledby="stale-title"
  aria-describedby="stale-summary"
  data-testid="stale-compare"
  onclose={onClose}
>
  <header>
    <h2 id="stale-title">Compare before saving</h2>
    <span class="versions">v{baseVersion} &rarr; v{head}</span>
  </header>

  <div class="stale-body">
    <p class="summary" id="stale-summary">
      This resume changed while you were editing. Revision {head} is the latest ({savedBy(
        latest.revision
      ).toLowerCase()}), and your draft is based on revision {baseVersion}. Nothing has been saved.
    </p>

    <section aria-labelledby="stale-differences">
      <h3 id="stale-differences">Differences</h3>
      {#if diff}
        {#if !diff.identical}
          <p class="note">
            <del class="diff-removed">Struck-through</del> text is only in revision {head}.
            <ins class="diff-added">Underlined</ins> text is only in your draft.
          </p>
        {/if}
        <SnapshotDiffView
          {diff}
          columns
          labels={{ older: `Saved v${head}`, newer: `Your draft (from v${baseVersion})` }}
          identical={`Your draft reads the same as revision ${head}.`}
        />
      {:else}
        <p class="note">
          Revision {head} uses a newer format than this page can compare. Keep editing, then reload to
          get the latest page.
        </p>
      {/if}
    </section>

    <p class="note">
      The saved job description stays unchanged.
      {#if jdEdited}
        Your job description edit stays in the draft, to save afterwards.
      {/if}
    </p>
  </div>

  {#if confirming}
    <p class="question" role="alert">
      Discard your draft? Its unsaved edits are deleted and revision {head} stays the latest.
    </p>
    <div class="confirm-actions">
      <button type="button" class="button" bind:this={keepButton} onclick={() => ask(false)}>
        Keep Draft
      </button>
      <button type="button" class="button button--danger-solid" disabled={busy} onclick={onDiscard}>
        Discard Draft
      </button>
    </div>
  {:else}
    <div class="confirm-actions">
      <button
        type="button"
        class="button discard"
        bind:this={discardButton}
        disabled={busy}
        onclick={() => ask(true)}
      >
        Discard My Draft
      </button>
      <button type="button" class="button" bind:this={editButton} onclick={() => dialog.close()}>
        Keep Editing
      </button>
      <button
        type="button"
        class="button button--primary"
        disabled={busy || !diff}
        onclick={() => {
          // Closed first, so focus goes back to what opened the comparison.
          dialog.close();
          onSaveMine();
        }}
      >
        Save Mine as v{head + 1}
      </button>
    </div>
  {/if}
</dialog>

<style>
  .stale-dialog {
    width: min(100% - 2 * var(--space-4), 52rem);
    max-height: min(90dvh, 48rem);
  }

  .stale-dialog[open] {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
  }

  header {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
  }

  h2 {
    margin: 0;
    font-size: 1.125rem;
  }

  h3 {
    margin: 0 0 var(--space-2);
    font-size: 0.9375rem;
  }

  .versions {
    padding: 0 var(--space-2);
    border: 1px solid var(--status-degraded-border);
    border-radius: var(--radius-sm);
    background-color: var(--status-degraded-bg);
    color: var(--status-degraded);
    font-family: var(--font-mono);
    font-size: 0.75rem;
  }

  .stale-body {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
    min-height: 0;
    overflow-y: auto;
  }

  .summary {
    padding: var(--space-3) var(--space-4);
    border: 1px solid var(--status-degraded-border);
    border-radius: var(--radius-md);
    background-color: var(--status-degraded-bg);
    color: var(--status-degraded);
    font-size: 0.875rem;
  }

  .note,
  .question {
    margin-block: 0 var(--space-2);
    font-size: 0.875rem;
    line-height: 1.5;
    color: var(--ink-secondary);
  }

  .stale-body p {
    max-width: none;
  }

  .question {
    color: var(--ink-primary);
  }

  .discard {
    margin-right: auto;
    color: var(--status-error);
  }

  @media (max-width: 40rem) {
    .confirm-actions {
      flex-direction: column;
    }

    .confirm-actions .button {
      width: 100%;
    }
  }
</style>
