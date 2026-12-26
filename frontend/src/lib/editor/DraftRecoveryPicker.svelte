<script lang="ts">
  import { onMount } from 'svelte';
  import { watchSignOut } from '../drafts/signout.ts';
  import type { DraftRecord } from '../drafts/storage.ts';
  import { formatTime } from '../documents/resume-view.ts';

  let {
    drafts,
    memberId,
    problem = null,
    busy = false,
    onOpen,
    onDiscard
  }: {
    drafts: DraftRecord[];
    memberId: string;
    // Why the last Open did nothing.
    problem?: string | null;
    busy?: boolean;
    onOpen: (draft: DraftRecord) => void;
    onDiscard: (draft: DraftRecord) => void;
  } = $props();

  // Another tab signed this member out, so their titles must not stay on screen.
  let signedOut = $state(false);
  onMount(() => watchSignOut(memberId, () => (signedOut = true)));

  const name = (draft: DraftRecord) => draft.metadata.title.trim() || 'Untitled resume';

  function kind({ operation, base_version }: DraftRecord): string {
    if (operation === 'create') return 'New resume';
    return `${operation === 'copy' ? 'Copy' : 'Edit'} of v${base_version}`;
  }

  function discard(draft: DraftRecord) {
    const question = `Discard the unsaved draft "${name(draft)}"? This cannot be undone.`;
    if (window.confirm(question)) onDiscard(draft);
  }
</script>

{#if drafts.length > 0 && !signedOut}
  <section class="recovery" aria-labelledby="recovery-heading" data-testid="draft-recovery">
    <h2 id="recovery-heading">
      {drafts.length} unsaved local {drafts.length === 1 ? 'draft' : 'drafts'} found
    </h2>
    <ul>
      {#each drafts as draft (draft.draft_id)}
        <li data-testid="recovery-draft" data-draft-id={draft.draft_id}>
          <div class="about">
            <p class="title">
              {name(draft)}
              <span class="kind">{kind(draft)}</span>
            </p>
            <p class="when">
              Saved locally
              <time datetime={draft.updated_at}>{formatTime(draft.updated_at)}</time>
              {#if draft.pending_request}· save not confirmed{/if}
            </p>
          </div>
          <div class="actions">
            <button
              type="button"
              class="button button--primary"
              aria-label="Open {name(draft)}, {kind(draft)}"
              disabled={busy}
              onclick={() => onOpen(draft)}
            >
              Open
            </button>
            <button
              type="button"
              class="button"
              aria-label="Discard {name(draft)}, {kind(draft)}"
              disabled={busy}
              onclick={() => discard(draft)}
            >
              Discard
            </button>
          </div>
        </li>
      {/each}
    </ul>
    {#if problem}
      <p class="problem" role="alert">{problem}</p>
    {/if}
  </section>
{/if}

<style>
  .recovery {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
    margin-block: var(--space-4);
    padding: var(--space-4);
    border: 1px solid var(--status-degraded-border);
    border-radius: var(--radius-lg);
    background-color: var(--status-degraded-bg);
  }

  h2 {
    margin: 0;
    color: var(--status-degraded);
    font-size: 1.125rem;
  }

  ul {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    margin: 0;
    padding: 0;
    list-style: none;
  }

  li {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-3);
    padding: var(--space-3) var(--space-4);
    border: 1px solid var(--status-degraded-border);
    border-radius: var(--radius-md);
    background-color: var(--bg-surface);
  }

  .about {
    min-width: 0;
    overflow-wrap: anywhere;
  }

  p {
    margin: 0;
  }

  .title {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
    font-weight: 600;
  }

  .kind {
    padding: 0 var(--space-2);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-sm);
    color: var(--ink-secondary);
    font-size: 0.75rem;
  }

  .when {
    color: var(--ink-secondary);
    font-size: 0.8125rem;
  }

  .actions {
    display: flex;
    gap: var(--space-2);
  }

  .problem {
    color: var(--status-error);
    font-size: 0.875rem;
  }

  @media (max-width: 600px) {
    .actions {
      flex: 1 1 100%;
    }

    .actions .button {
      flex: 1;
    }
  }
</style>
