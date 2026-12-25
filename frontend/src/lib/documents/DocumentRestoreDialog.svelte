<script lang="ts">
  import { onMount } from 'svelte';
  import { MEMBER_CONFLICT_NOTICE, createApiClient } from '#lib/api/client.ts';
  import { randomId } from '../drafts/storage.ts';
  import { refusal } from '../history/refusal.ts';
  import Notice from '#lib/ui/Notice.svelte';

  let {
    memberId,
    documentId,
    version,
    latest,
    onrestored,
    onstale,
    onrefused,
    ongate,
    onclose
  }: {
    memberId: string;
    documentId: string;
    // The revision to bring back.
    version: number;
    // The head's version as the page shows it now.
    latest: number;
    onrestored: (restored: number) => void;
    // The head moved: the caller reads the page again, which updates `latest`.
    onstale: () => Promise<void>;
    ongate: () => void;
    // Another account or an ended session: whatever the caller holds must go.
    onrefused: (kind: 'member' | 'session') => void;
    // `uncertain` when a reply was lost, so the restore may have been applied.
    onclose: (uncertain: boolean) => void;
  } = $props();

  type Problem =
    { kind: 'stale' | 'member' | 'session' | 'lost' } | { kind: 'rejected'; status: number };

  let dialog = $state<HTMLDialogElement | null>(null);
  let cancelButton = $state<HTMLButtonElement | null>(null);
  let submitting = $state(false);
  let problem = $state.raw<Problem | null>(null);
  // One per attempt. A lost reply keeps it, so Retry replays the request and cannot restore twice.
  let attempt: { request_key: string; expected_version: number } | null = null;
  let uncertain = false;
  let gone = false;

  const signedOut = $derived(problem?.kind === 'member' || problem?.kind === 'session');

  onMount(() => {
    dialog?.showModal();
    cancelButton?.focus();
    return () => {
      gone = true;
    };
  });

  async function confirm() {
    if (submitting || signedOut) return;
    submitting = true;
    problem = null;
    attempt ??= { request_key: randomId(), expected_version: latest };
    try {
      const { data, error, response } = await createApiClient(undefined, memberId).POST(
        '/api/v1/documents/{document_id}/revisions/{version}/restore',
        {
          params: { path: { document_id: documentId, version: String(version) } },
          body: attempt
        }
      );
      if (gone) return;
      // The member check comes first: a 409 on `member` is not a stale head.
      const refused = refusal(response.status, error);
      if (refused === 'gate') {
        ongate();
        return;
      }
      if (refused) {
        problem = { kind: refused };
        onrefused(refused);
      } else if (response.ok && data) {
        uncertain = false;
        onrestored(data.revision.version);
        return;
      } else if (response.status === 409 && error?.details?.[0]?.field === 'expected_version') {
        attempt = null;
        uncertain = false;
        await onstale();
        problem = { kind: 'stale' };
        cancelButton?.focus();
      } else if (response.status >= 500) {
        uncertain = true;
        problem = { kind: 'lost' };
      } else {
        attempt = null;
        problem = { kind: 'rejected', status: response.status };
      }
    } catch {
      if (gone) return;
      uncertain = true;
      problem = { kind: 'lost' };
    }
    submitting = false;
  }
</script>

<dialog
  class="restore-dialog"
  bind:this={dialog}
  aria-labelledby="document-restore-title"
  onclose={() => onclose(uncertain)}
  oncancel={(event) => {
    // Closing mid-request would hide the answer of a restore that may still apply.
    if (submitting) event.preventDefault();
  }}
  data-testid="document-restore-dialog"
>
  <h2 id="document-restore-title">Restore v{version}?</h2>
  <div class="restore-body" aria-busy={submitting}>
    <p>
      A new revision is added with the content, title, company, role and template of v{version}. No
      earlier revision is changed or removed, and the job description stays as it is now.
    </p>

    {#if problem?.kind === 'stale'}
      <Notice
        kind="warning"
        testId="document-restore-stale"
        title="This resume changed elsewhere"
        body="Nothing was restored. Revision {latest} is now the latest. Confirm again to restore v{version} on top of it."
      />
    {:else if problem?.kind === 'member'}
      <Notice
        kind="warning"
        testId="document-restore-member"
        title="Account not confirmed"
        body={MEMBER_CONFLICT_NOTICE}
        actionLabel="Reload"
        onAction={() => window.location.reload()}
      />
    {:else if problem?.kind === 'session'}
      <Notice
        kind="warning"
        testId="document-restore-session"
        title="Signed out"
        body="Your session has ended. Reload to sign in again."
        actionLabel="Reload"
        onAction={() => window.location.reload()}
      />
    {:else if problem?.kind === 'lost'}
      <Notice
        kind="error"
        testId="document-restore-error"
        title="Restore not confirmed"
        body="The restore may already have applied. Retry sends the same request, so it cannot restore twice."
        actionLabel="Retry"
        onAction={confirm}
        actionDisabled={submitting}
      />
    {:else if problem?.kind === 'rejected'}
      <Notice
        kind="error"
        testId="document-restore-error"
        title="Restore failed"
        body="Nothing was restored. The server answered with HTTP {problem.status}."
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
    >
      {signedOut ? 'Close' : 'Cancel'}
    </button>
    {#if !signedOut}
      <button
        type="button"
        class="button button--primary"
        onclick={confirm}
        disabled={submitting}
        data-testid="document-restore-confirm"
      >
        {submitting ? 'Restoring' : `Restore v${version}`}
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

  h2 {
    margin: 0;
    font-size: 1.125rem;
    font-weight: 600;
  }

  .restore-body {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
    min-height: 0;
    overflow-y: auto;
    font-size: 0.875rem;
    line-height: 1.55;
  }

  .restore-body > p {
    margin: 0;
    color: var(--ink-secondary);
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
