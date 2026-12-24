<script lang="ts">
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { tick, type Snippet } from 'svelte';
  import { MediaQuery } from 'svelte/reactivity';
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
    onReload,
    moves,
    add
  }: {
    section: ProfileSection;
    memberId: string;
    // An open entry editor in this section would be lost with it.
    deleteDisabled: boolean;
    onSaved: (saved: ProfileSection, status: string) => Promise<void>;
    onDeleted: (status: string) => Promise<void>;
    onReload: () => Promise<ReloadResult>;
    // The page owns reordering and new entries; they render here so DOM order matches the layout.
    moves: Snippet;
    add: Snippet;
  } = $props();

  // Phones show the menu button beside the title and Add Entry below it, the reverse of desktop.
  // The 600px width is repeated in this file's CSS and in the profile page's `.section-add` rule.
  const phone = new MediaQuery('max-width: 600px');
  const menuId = $derived(`section-menu-${section.id}`);
  let trigger = $state<HTMLButtonElement | null>(null);
  let menu = $state<HTMLDivElement | null>(null);

  // Safari does not focus buttons on click, so focus the trigger explicitly.
  function closeMenu() {
    menu?.hidePopover();
    trigger?.focus();
  }

  function onMenuToggle(event: ToggleEvent) {
    const active = document.activeElement;
    // Some browsers report the toggle before focus has left the closing menu.
    if (event.newState === 'closed' && (active === document.body || menu?.contains(active))) {
      trigger?.focus({ preventScroll: true });
    }
  }

  // Tabbing past the last action closes the menu instead of leaving it over the page.
  function onMenuFocusOut(event: FocusEvent) {
    const next = event.relatedTarget;
    if (next instanceof Node && next !== trigger && !menu?.contains(next)) menu?.hidePopover();
  }

  let renaming = $state(false);
  let toggling = $state(false);
  let toggleProblem = $state<SectionProblem | null>(null);
  let toggleBox = $state<HTMLDivElement | null>(null);

  async function closeRename() {
    renaming = false;
    await tick();
    trigger?.focus();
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
    closeMenu();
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
    closeMenu();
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

{#if !phone.current}
  {@render add()}
{/if}
<button
  type="button"
  class="button button--quiet section-menu-trigger"
  bind:this={trigger}
  popovertarget={menuId}
  onfocusout={onMenuFocusOut}
  style:anchor-name={`--${menuId}`}
  aria-label={`Actions for section ${section.title}`}
>
  <svg viewBox="0 0 20 20" aria-hidden="true" focusable="false">
    <circle cx="10" cy="4.5" r="1.4" />
    <circle cx="10" cy="10" r="1.4" />
    <circle cx="10" cy="15.5" r="1.4" />
  </svg>
</button>
<div
  id={menuId}
  class="section-menu"
  popover="auto"
  bind:this={menu}
  style:position-anchor={`--${menuId}`}
  ontoggle={onMenuToggle}
  onfocusout={onMenuFocusOut}
>
  {#if !renaming}
    <button
      type="button"
      class="button"
      onclick={() => {
        closeMenu();
        toggleProblem = null;
        renaming = true;
      }}
      aria-label={`Rename section ${section.title}`}
    >
      Rename
    </button>
    <button
      type="button"
      class="button"
      onclick={toggleHidden}
      aria-disabled={toggling}
      aria-label={`${section.is_hidden ? 'Show' : 'Hide'} section ${section.title}`}
    >
      {section.is_hidden ? 'Show' : 'Hide'}
    </button>
  {/if}
  {@render moves()}
  {#if !renaming && section.is_custom}
    <button
      type="button"
      class="button button--danger"
      onclick={askDelete}
      disabled={deleteDisabled}
      aria-label={`Delete section ${section.title}`}
    >
      Delete
    </button>
  {/if}
</div>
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

{#if phone.current}
  {@render add()}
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
  /* The rename form and the refusal notice take a full line of the header. */
  .section-rename,
  .section-notice {
    flex: 1 0 100%;
  }

  .section-menu-trigger {
    padding: 0;
    color: var(--ink-secondary);
  }

  .section-menu-trigger:has(+ .section-menu:popover-open) {
    background-color: var(--bg-subtle);
  }

  .section-menu-trigger svg {
    inline-size: 18px;
    block-size: 18px;
    fill: currentColor;
  }

  .section-menu {
    margin: auto;
    padding: var(--space-1) 0;
    min-inline-size: 11rem;
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md);
    background-color: var(--bg-surface);
    color: var(--ink-primary);
    box-shadow: var(--shadow-menu);
  }

  .section-menu:popover-open {
    display: flex;
    flex-direction: column;
  }

  /* Covers the move actions too, which the page passes in. */
  .section-menu :global(.button) {
    justify-content: flex-start;
    border: none;
    border-radius: 0;
    background-color: transparent;
    font-weight: 500;
  }

  .section-menu :global(.button:hover:not(:disabled)),
  .section-menu :global(.button:focus-visible) {
    background-color: var(--bg-subtle);
  }

  .section-menu :global(.button:active:not(:disabled)) {
    background-color: var(--accent-soft);
  }

  .section-menu :global(.button:focus-visible) {
    outline-offset: -2px;
  }

  .section-menu .button--danger {
    border-block-start: 1px solid var(--header-border);
    color: var(--status-error);
  }

  @supports (position-area: block-end) {
    .section-menu {
      inset: auto;
      margin: var(--space-1) 0;
      position-area: block-end span-inline-start;
      position-try-fallbacks: flip-block;
    }
  }

  /* Without anchor positioning (iOS Safari before 26) the menu is a sheet at the bottom. */
  @supports not (position-area: block-end) {
    .section-menu {
      inset: auto var(--space-3) var(--space-3);
      inline-size: auto;
      margin: 0;
    }
  }

  @media (max-width: 600px) {
    .section-menu-trigger {
      border-color: transparent;
    }
  }
</style>
