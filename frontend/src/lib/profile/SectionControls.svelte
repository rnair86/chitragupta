<script lang="ts">
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { tick } from 'svelte';
  import { createApiClient, type ApiError, type ProfileSection } from '#lib/api/client.ts';
  import SectionTitleForm from './SectionTitleForm.svelte';
  import {
    SECTION_UNREACHABLE_NOTICE,
    sectionProblem,
    type SectionProblem
  } from './section-response.ts';
  import './confirm-dialog.css';

  type ReloadResult = 'reloaded' | 'failed' | 'closed';

  let {
    section,
    memberId,
    deleteDisabled,
    onSaved,
    onDeleted,
    onReload
  }: {
    section: ProfileSection;
    memberId: string;
    // An open entry editor in this section would be lost with it.
    deleteDisabled: boolean;
    onSaved: (saved: ProfileSection, status: string) => Promise<void>;
    onDeleted: (status: string) => Promise<void>;
    onReload: () => Promise<ReloadResult>;
  } = $props();

  let renaming = $state(false);
  let toggling = $state(false);
  let toggleProblem = $state<SectionProblem | null>(null);
  let renameButton = $state<HTMLButtonElement | null>(null);
  let toggleBox = $state<HTMLDivElement | null>(null);

  async function closeRename() {
    renaming = false;
    await tick();
    renameButton?.focus();
  }

  async function renamed(saved: ProfileSection) {
    await onSaved(saved, 'Section renamed.');
    await closeRename();
  }

  async function showToggleProblem(problem: SectionProblem) {
    toggleProblem = problem;
    await tick();
    toggleBox?.focus();
  }

  async function toggleHidden() {
    if (toggling) return;
    toggling = true;
    toggleProblem = null;
    const hide = !section.is_hidden;
    try {
      const { data, error, response } = await createApiClient(undefined, memberId).PUT(
        '/api/v1/profile/sections/{section_id}',
        {
          params: { path: { section_id: section.id } },
          body: { expected_version: section.version, title: section.title, is_hidden: hide }
        }
      );
      const problem = sectionProblem(response.status, error as ApiError | undefined);
      if (problem?.kind === 'gate') {
        await goto(resolve('/change-password'));
      } else if (problem) {
        await showToggleProblem(problem);
      } else if (data) {
        await onSaved(data, hide ? 'Section hidden.' : 'Section shown.');
      }
    } catch {
      await showToggleProblem({ kind: 'failed', message: SECTION_UNREACHABLE_NOTICE });
    } finally {
      toggling = false;
    }
  }

  async function reloadAfterToggle() {
    if ((await onReload()) === 'reloaded') toggleProblem = null;
  }

  let dialog = $state<HTMLDialogElement | null>(null);
  let safeButton = $state<HTMLButtonElement | null>(null);
  let reloadButton = $state<HTMLButtonElement | null>(null);
  let confirming = $state(false);
  let deleting = $state(false);
  let deleteProblem = $state<SectionProblem | null>(null);

  const entryCount = $derived(section.entries.length);
  const titleId = $derived(`delete-section-title-${section.id}`);
  const bodyId = $derived(`delete-section-body-${section.id}`);

  async function askDelete() {
    confirming = true;
    deleteProblem = null;
    toggleProblem = null;
    await tick();
    dialog?.showModal();
    // The safe choice takes focus, so Enter right after opening never deletes.
    safeButton?.focus();
  }

  function onDialogClose() {
    confirming = false;
    deleteProblem = null;
  }

  async function confirmDelete() {
    if (deleting) return;
    deleting = true;
    deleteProblem = null;
    try {
      const { error, response } = await createApiClient(undefined, memberId).DELETE(
        '/api/v1/profile/sections/{section_id}',
        {
          params: { path: { section_id: section.id }, query: { expected_version: section.version } }
        }
      );
      const problem = sectionProblem(response.status, error as ApiError | undefined);
      if (problem?.kind === 'gate') {
        await goto(resolve('/change-password'));
      } else if (problem && problem.kind !== 'missing') {
        deleteProblem = problem;
        // Delete Section is about to disable; move focus to the way forward.
        await tick();
        reloadButton?.focus();
      } else {
        dialog?.close();
        await onDeleted(problem ? 'That section was already deleted.' : 'Section deleted.');
      }
    } catch {
      deleteProblem = { kind: 'failed', message: SECTION_UNREACHABLE_NOTICE };
    } finally {
      deleting = false;
    }
  }

  async function reloadAfterDelete() {
    await onReload();
    dialog?.close();
  }

  const blocksDelete = $derived(
    deleteProblem?.kind === 'stale' ||
      deleteProblem?.kind === 'entries' ||
      deleteProblem?.kind === 'member'
  );
</script>

{#if renaming}
  <div class="section-rename">
    <SectionTitleForm
      {memberId}
      {section}
      idPrefix={`section-rename-${section.id}`}
      onSaved={renamed}
      onCancel={closeRename}
      onReloadLatest={onReload}
    />
  </div>
{:else}
  <div class="section-controls">
    <button
      type="button"
      class="button button--ghost"
      bind:this={renameButton}
      onclick={() => {
        toggleProblem = null;
        renaming = true;
      }}
      aria-label={`Rename section ${section.title}`}
    >
      Rename
    </button>
    <button
      type="button"
      class="button button--ghost"
      onclick={toggleHidden}
      aria-disabled={toggling}
      aria-label={`${section.is_hidden ? 'Show' : 'Hide'} section ${section.title}`}
    >
      {section.is_hidden ? 'Show' : 'Hide'}
    </button>
    {#if section.is_custom}
      <button
        type="button"
        class="button button--ghost button--danger"
        onclick={askDelete}
        disabled={deleteDisabled}
        aria-label={`Delete section ${section.title}`}
      >
        Delete
      </button>
    {/if}
  </div>
{/if}

{#if toggleProblem}
  <div
    class={`notice ${toggleProblem.kind === 'stale' ? 'notice--warning' : 'notice--error'} section-notice`}
    role="alert"
    tabindex="-1"
    bind:this={toggleBox}
    data-testid="section-problem"
  >
    <svg class="notice-icon" viewBox="0 0 20 20" aria-hidden="true" focusable="false">
      <path d="M10 3.5 2.5 16.5h15L10 3.5Z" />
      <path d="M10 8.5v3.5" />
      <path d="M10 14.25v.01" />
    </svg>
    <div class="notice-body">
      <p>{toggleProblem.message}</p>
    </div>
    {#if toggleProblem.kind === 'member'}
      <button type="button" class="button notice-action" onclick={() => window.location.reload()}>
        Reload
      </button>
    {:else if toggleProblem.kind === 'stale' || toggleProblem.kind === 'missing'}
      <button type="button" class="button notice-action" onclick={reloadAfterToggle}>
        Reload Latest
      </button>
    {/if}
  </div>
{/if}

{#if confirming}
  <dialog
    class="confirm-dialog profile-confirm"
    bind:this={dialog}
    aria-labelledby={titleId}
    aria-describedby={bodyId}
    onclose={onDialogClose}
    oncancel={(event) => {
      if (deleting) event.preventDefault();
    }}
    data-testid="section-delete-dialog"
  >
    {#if entryCount > 0}
      <h2 id={titleId} class="confirm-title">This section has entries</h2>
      <p id={bodyId} class="confirm-body">
        Remove the {entryCount}
        {entryCount === 1 ? 'entry' : 'entries'} in {section.title} first, then delete the section.
      </p>
      <form method="dialog" class="confirm-actions">
        <button class="button button--quiet" bind:this={safeButton}>Close</button>
      </form>
    {:else}
      <h2 id={titleId} class="confirm-title">Delete this section?</h2>
      <p id={bodyId} class="confirm-body">
        {section.title} will be removed from your profile. Earlier profile revisions keep their copy.
      </p>
      {#if deleteProblem}
        <div
          class={`confirm-notice confirm-notice--${deleteProblem.kind === 'failed' || deleteProblem.kind === 'invalid' ? 'error' : 'warning'}`}
          role="alert"
        >
          <p>{deleteProblem.message}</p>
          {#if deleteProblem.kind === 'member'}
            <button
              type="button"
              class="button"
              bind:this={reloadButton}
              onclick={() => window.location.reload()}
            >
              Reload
            </button>
          {:else if blocksDelete}
            <button
              type="button"
              class="button"
              bind:this={reloadButton}
              onclick={reloadAfterDelete}
            >
              Reload Latest
            </button>
          {/if}
        </div>
      {/if}
      <form method="dialog" class="confirm-actions">
        <button
          type="button"
          class="button button--danger-solid"
          onclick={confirmDelete}
          disabled={deleting || blocksDelete}
        >
          {deleting ? 'Deleting' : 'Delete Section'}
        </button>
        <button class="button button--quiet" disabled={deleting} bind:this={safeButton}>
          Keep Section
        </button>
      </form>
    {/if}
  </dialog>
{/if}

<style>
  /* These sit in the card header beside the section title, so they read as acting on the section. */
  .section-controls {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-1);
    /* Ghost buttons: keep the first label close to the title, or to the edge once wrapped. */
    margin-inline-start: calc(-1 * var(--space-2));
  }

  /* The rename form and the refusal notice take a full line of the header. */
  .section-rename,
  .section-notice {
    flex: 1 0 100%;
  }

  .button--ghost {
    min-inline-size: 44px;
    padding-inline: var(--space-3);
    border-color: transparent;
    background-color: transparent;
    color: var(--ink-secondary);
  }

  .button--ghost:hover:not(:disabled) {
    border-color: transparent;
    background-color: var(--bg-subtle);
    color: var(--ink-primary);
  }

  .button--danger,
  .button--danger:hover:not(:disabled) {
    color: var(--status-error);
  }
</style>
