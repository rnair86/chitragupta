<script lang="ts">
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { onMount, tick, untrack } from 'svelte';
  import { createApiClient, type ApiError, type ProfileSection } from '#lib/api/client.ts';
  import {
    SECTION_STALE_NOTICE,
    SECTION_UNREACHABLE_NOTICE,
    sectionProblem,
    type SectionProblem
  } from './section-response.ts';

  let {
    memberId,
    section,
    idPrefix,
    onSaved,
    onCancel,
    onReloadLatest
  }: {
    memberId: string;
    // Absent for a new section.
    section?: ProfileSection;
    idPrefix: string;
    onSaved: (saved: ProfileSection) => Promise<void> | void;
    onCancel: () => void;
    // Refreshes the page data. On 'reloaded' the parent passes the latest `section`; on 'closed'
    // it has removed this form; on 'failed' nothing changed and the typed title must stay.
    onReloadLatest?: () => Promise<'reloaded' | 'failed' | 'closed'>;
  } = $props();

  // The copy the rename started from; it supplies expected_version and is_hidden.
  let base = $state(untrack(() => section));
  let title = $state(untrack(() => section?.title ?? ''));
  let fieldError = $state<string | null>(null);
  let problem = $state<SectionProblem | null>(null);
  let busy = $state(false);
  let input = $state<HTMLInputElement | null>(null);
  let noticeBox = $state<HTMLDivElement | null>(null);

  const conflicted = $derived(problem?.kind === 'stale' || problem?.kind === 'missing');

  onMount(() => input?.focus());

  async function showProblem(next: SectionProblem) {
    busy = false;
    if (next.kind === 'invalid') {
      fieldError = next.message;
      await tick();
      input?.focus();
      return;
    }
    problem = next;
    await tick();
    noticeBox?.focus();
  }

  function send(value: string) {
    const client = createApiClient(undefined, memberId);
    if (!base) return client.POST('/api/v1/profile/sections', { body: { title: value } });
    // Moving a section raises its version without touching anything this form edits, so the loaded
    // version is used while the title and visibility still match the copy the rename started from.
    const unchanged = section?.title === base.title && section.is_hidden === base.is_hidden;
    const expected_version = unchanged ? section.version : base.version;
    return client.PUT('/api/v1/profile/sections/{section_id}', {
      params: { path: { section_id: base.id } },
      body: { expected_version, title: value, is_hidden: base.is_hidden }
    });
  }

  // Set before any await, so a second submit event cannot send a duplicate request.
  let submitting = false;

  async function handleSubmit(event: SubmitEvent) {
    event.preventDefault();
    if (submitting || busy) return;
    const value = title.trim();
    if (!value) {
      fieldError = 'Enter a section title.';
      input?.focus();
      return;
    }
    submitting = true;
    busy = true;
    fieldError = null;
    problem = null;
    try {
      const { data, error, response } = await send(value);
      const failed = sectionProblem(response.status, error as ApiError | undefined);
      if (failed?.kind === 'gate') {
        await goto(resolve('/change-password'));
      } else if (failed) {
        await showProblem(failed);
      } else if (data) {
        await onSaved(data);
      }
    } catch {
      await showProblem({ kind: 'failed', message: SECTION_UNREACHABLE_NOTICE });
    } finally {
      busy = false;
      submitting = false;
    }
  }

  async function reloadLatest() {
    if (busy || !onReloadLatest) return;
    busy = true;
    const result = await onReloadLatest();
    if (result === 'closed') return;
    busy = false;
    if (result === 'failed') {
      await showProblem({
        kind: 'stale',
        message: 'Could not load the latest section. Try Reload Latest again.'
      });
      return;
    }
    base = section;
    title = section?.title ?? '';
    fieldError = null;
    problem = null;
    await tick();
    input?.focus();
  }
</script>

<form class="section-form" novalidate onsubmit={handleSubmit} data-testid="section-form">
  {#if problem}
    <div
      class={`notice ${conflicted ? 'notice--warning' : 'notice--error'}`}
      role="alert"
      tabindex="-1"
      bind:this={noticeBox}
      data-testid="section-problem"
    >
      <svg class="notice-icon" viewBox="0 0 20 20" aria-hidden="true" focusable="false">
        <path d="M10 3.5 2.5 16.5h15L10 3.5Z" />
        <path d="M10 8.5v3.5" />
        <path d="M10 14.25v.01" />
      </svg>
      <div class="notice-body">
        <p>{problem.message}</p>
        {#if conflicted && problem.message === SECTION_STALE_NOTICE}
          <p>Your title was not saved. Reload Latest replaces it with the saved one.</p>
        {:else if problem.kind === 'member'}
          <p>Your title was not saved.</p>
        {/if}
      </div>
      {#if problem.kind === 'member'}
        <button type="button" class="button notice-action" onclick={() => window.location.reload()}>
          Reload
        </button>
      {:else if conflicted}
        <button type="button" class="button notice-action" onclick={reloadLatest} disabled={busy}>
          Reload Latest
        </button>
      {/if}
    </div>
  {/if}

  <div class="field">
    <label class="field-label" for={`${idPrefix}-title`}>Section title</label>
    <input
      class="input"
      id={`${idPrefix}-title`}
      type="text"
      maxlength="200"
      autocomplete="off"
      bind:this={input}
      bind:value={title}
      readonly={busy}
      aria-invalid={fieldError ? 'true' : 'false'}
      aria-describedby={fieldError ? `${idPrefix}-title-error` : undefined}
      oninput={() => (fieldError = null)}
    />
    {#if fieldError}
      <p class="field-error" id={`${idPrefix}-title-error`} role="alert">{fieldError}</p>
    {/if}
  </div>

  <div class="section-form-actions">
    <button type="button" class="button button--quiet" onclick={onCancel} disabled={busy}>
      Cancel
    </button>
    <button type="submit" class="button button--primary" disabled={busy}>
      {busy ? 'Saving' : section ? 'Save Title' : 'Create Section'}
    </button>
  </div>
</form>

<style>
  .section-form {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
  }

  .field {
    gap: 0.375rem;
    margin: 0;
  }

  .input {
    min-block-size: 44px;
  }

  .input:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 1px;
  }

  .input[aria-invalid='true'] {
    border-color: var(--status-error);
  }

  .field-error {
    margin: 0;
    font-size: 0.75rem;
    font-weight: 500;
    color: var(--status-error);
  }

  .section-form-actions {
    display: flex;
    flex-wrap: wrap;
    justify-content: flex-end;
    gap: var(--space-2);
  }

  @media (max-width: 600px) {
    .section-form-actions .button {
      flex: 1 1 100%;
    }
  }
</style>
