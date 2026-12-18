<script lang="ts">
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { tick, untrack } from 'svelte';
  import {
    createApiClient,
    MEMBER_CONFLICT_NOTICE,
    isMemberConflict,
    isPasswordChangeGate,
    type ApiError,
    type EntryTypeDefinition,
    type FieldDefinition,
    type ProfileEntry
  } from '#lib/api/client.ts';
  import { detailKey, type FieldIssue } from './basics-form.ts';
  import {
    draftFromEntry,
    entryFieldMessage,
    enumLabel,
    fieldHint,
    layoutFields,
    pruneBlankHighlights,
    serializeEntryBody,
    toEntryData,
    validateEntryDraft,
    type EntryDraft
  } from './definition-form.ts';
  import HighlightsEditor from './HighlightsEditor.svelte';

  let {
    definition,
    memberId,
    sectionId,
    sectionTitle,
    entry,
    idPrefix,
    onSaved,
    onCancel,
    onReloadLatest
  }: {
    definition: EntryTypeDefinition;
    memberId: string;
    sectionId: string;
    sectionTitle: string;
    // Absent for a new entry.
    entry?: ProfileEntry;
    idPrefix: string;
    onSaved: (saved: ProfileEntry) => Promise<void> | void;
    onCancel: () => void;
    // Refreshes the page data. On 'reloaded' the parent passes the latest `entry`; on 'closed' it
    // has removed this form; on 'failed' nothing changed and the draft must stay.
    onReloadLatest: () => Promise<'reloaded' | 'failed' | 'closed'>;
  } = $props();

  // The copy the edit started from; it supplies expected_version and the custom map.
  let base = $state(untrack(() => entry));
  let draft = $state<EntryDraft>(untrack(() => draftFromEntry(definition, entry)));
  let errors = $state<Record<string, string>>({});
  let formError = $state<string | null>(null);
  let conflict = $state<'changed' | 'deleted' | null>(null);
  let memberConflict = $state(false);
  let memberConflictBox = $state<HTMLDivElement | null>(null);
  let saving = $state(false);
  let reloading = $state(false);
  let conflictBox = $state<HTMLDivElement | null>(null);
  let formErrorBox = $state<HTMLDivElement | null>(null);
  let formEl = $state<HTMLFormElement | null>(null);

  const isNew = $derived(base === undefined);
  const headingId = $derived(`${idPrefix}-heading`);
  const fieldId = (key: string) => `${idPrefix}-${key}`;
  const busy = $derived(saving || reloading);

  function describedBy(key: string, hintId?: string): string | undefined {
    const ids = [hintId, errors[`data.${key}`] ? `${fieldId(key)}-error` : undefined].filter(
      Boolean
    );
    return ids.length > 0 ? ids.join(' ') : undefined;
  }

  async function showIssues(issues: FieldIssue[], fallback?: string) {
    const next: Record<string, string> = {};
    const unplaced: string[] = [];
    for (const issue of issues) {
      // A highlight's ID has no control of its own; its row's text field carries the error.
      const field = issue.field === 'data.highlights.id' ? 'data.highlights.text' : issue.field;
      const key = detailKey(field, issue.index);
      const placed =
        formEl?.querySelector(`[data-key="${CSS.escape(key)}"]`) ??
        formEl?.querySelector(`[data-key="${CSS.escape(field)}"]`);
      if (placed && !next[(placed as HTMLElement).dataset.key ?? key]) {
        next[(placed as HTMLElement).dataset.key ?? key] = issue.message;
      } else if (!placed) {
        unplaced.push(issue.message);
      }
    }
    errors = next;
    formError =
      unplaced.length > 0
        ? unplaced.join(' ')
        : (fallback ?? 'Some fields need attention. Fix the marked fields and save again.');
    await tick();
    const target = formEl?.querySelector<HTMLElement>('[aria-invalid="true"]') ?? formErrorBox;
    target?.focus();
  }

  function clearFieldError(event: Event) {
    const key = (event.target as HTMLElement | null)?.dataset.key;
    if (key && errors[key]) {
      errors = Object.fromEntries(Object.entries(errors).filter(([k]) => k !== key));
    }
  }

  // Highlight errors are keyed by row position, so they go stale once rows move.
  function clearHighlightErrors() {
    errors = Object.fromEntries(
      Object.entries(errors).filter(([k]) => !k.startsWith('data.highlights.'))
    );
  }

  function browserIssues(): FieldIssue[] {
    const issues: FieldIssue[] = [];
    for (const el of formEl?.querySelectorAll<HTMLInputElement>('input[type="url"]') ?? []) {
      if (el.validity.typeMismatch) {
        const field = definition.fields.find((f) => `data.${f.key}` === el.dataset.key);
        issues.push({
          field: el.dataset.key ?? '',
          message: `${field?.label ?? 'URL'} must be a full address starting with http:// or https://.`
        });
      }
    }
    return issues;
  }

  async function releaseForm() {
    saving = false;
    await tick();
  }

  async function send() {
    const data = toEntryData(definition, draft, base);
    const client = createApiClient(undefined, memberId);
    if (base === undefined) {
      return client.POST('/api/v1/profile/sections/{section_id}/entries', {
        params: { path: { section_id: sectionId } },
        body: { data },
        bodySerializer: serializeEntryBody
      });
    }
    return client.PUT('/api/v1/profile/entries/{entry_id}', {
      params: { path: { entry_id: base.id } },
      body: { expected_version: base.version, data },
      bodySerializer: serializeEntryBody
    });
  }

  async function showConflict(kind: 'changed' | 'deleted') {
    conflict = kind;
    await tick();
    conflictBox?.focus();
  }

  // Set synchronously on submit, before any await, so a second submit event cannot slip into the
  // gap before `saving` is set and send a duplicate request.
  let submitting = false;

  async function handleSubmit(event: SubmitEvent) {
    event.preventDefault();
    if (busy || submitting) return;
    submitting = true;
    try {
      await submitEntry();
    } finally {
      submitting = false;
    }
  }

  async function submitEntry() {
    // Blank rows are never sent, so drop them first and the server's highlight indexes match.
    pruneBlankHighlights(draft);
    await tick();
    const issues = [...validateEntryDraft(definition, draft), ...browserIssues()];
    if (issues.length > 0) {
      await showIssues(issues);
      return;
    }
    saving = true;
    errors = {};
    formError = null;
    memberConflict = false;
    try {
      const { data, error, response } = await send();
      if (isPasswordChangeGate(response.status, error as ApiError | undefined)) {
        await goto(resolve('/change-password'));
        return;
      }
      const ok = response.status === 200 || response.status === 201;
      if (!ok || !data) await releaseForm();
      if (isMemberConflict(response.status, error as ApiError | undefined)) {
        conflict = null;
        memberConflict = true;
        await tick();
        memberConflictBox?.focus();
        return;
      }
      if (response.status === 409) {
        await showConflict('changed');
        return;
      }
      if (response.status === 404 && !isNew) {
        await showConflict('deleted');
        return;
      }
      const apiError = error as ApiError | undefined;
      if (response.status === 400 && apiError?.details?.length) {
        await showIssues(
          apiError.details.map((d) => ({
            field: d.field ?? '',
            index: d.index ?? undefined,
            message: entryFieldMessage(definition, d)
          }))
        );
        return;
      }
      if (!ok || !data) {
        formError =
          response.status === 401
            ? 'Your session ended. Sign in again in another tab, then save; your edits are still here.'
            : response.status === 404
              ? `The ${sectionTitle} section is no longer available. Reload the page to continue.`
              : `Could not save this entry (HTTP ${response.status}). Your edits are still here; try again.`;
        await tick();
        formErrorBox?.focus();
        return;
      }
      await onSaved(data);
    } catch {
      await releaseForm();
      formError = 'Could not reach the server. Your edits are still here; try again.';
      await tick();
      formErrorBox?.focus();
    } finally {
      saving = false;
    }
  }

  async function reloadLatest() {
    if (reloading) return;
    reloading = true;
    try {
      const result = await onReloadLatest();
      if (result === 'closed') return;
      if (result === 'failed') {
        formError =
          'Could not load the latest entry. Your edits are still here; try Reload Latest again.';
        reloading = false;
        await tick();
        formErrorBox?.focus();
        return;
      }
      base = entry;
      draft = draftFromEntry(definition, entry);
      errors = {};
      formError = null;
      conflict = null;
      reloading = false;
      await tick();
      formEl?.querySelector<HTMLElement>('input, select, textarea')?.focus();
    } finally {
      reloading = false;
    }
  }
</script>

{#snippet control(field: FieldDefinition, span: string, narrowSpan: string)}
  {@const id = fieldId(field.key)}
  {@const key = `data.${field.key}`}
  {@const hint = fieldHint(definition.entry_type, field)}
  {@const hintId = hint ? `${id}-hint` : undefined}
  {@const invalid = errors[key] ? 'true' : 'false'}
  <div class={`field field--${span} field--narrow-${narrowSpan}`}>
    <label class="field-label" for={id}>
      {field.label}{#if field.required}<span class="required-mark" aria-hidden="true"> *</span>{/if}
    </label>
    {#if field.kind === 'longtext' || field.kind === 'list'}
      <textarea
        class="input text-area"
        class:text-area--list={field.kind === 'list'}
        {id}
        name={field.key}
        data-key={key}
        bind:value={draft.values[field.key]}
        maxlength={field.kind === 'longtext' ? 10000 : undefined}
        rows={field.kind === 'longtext' ? 3 : 2}
        required={field.required}
        aria-invalid={invalid}
        aria-describedby={describedBy(field.key, hintId)}></textarea>
    {:else if field.kind === 'enum'}
      <select
        class="input select"
        {id}
        name={field.key}
        data-key={key}
        bind:value={draft.values[field.key]}
        required={field.required}
        aria-invalid={invalid}
        aria-describedby={describedBy(field.key, hintId)}
      >
        <option value="">{field.required ? 'Choose one' : 'Not set'}</option>
        {#each field.enum_values ?? [] as value (value)}
          <option {value}>{enumLabel(value)}</option>
        {/each}
      </select>
    {:else}
      <input
        class="input"
        class:input--mono={field.kind === 'date'}
        {id}
        name={field.key}
        data-key={key}
        type={field.kind === 'url' ? 'url' : 'text'}
        bind:value={draft.values[field.key]}
        maxlength={field.kind === 'url' ? 2048 : field.kind === 'date' ? 10 : 200}
        inputmode={field.kind === 'date' ? 'numeric' : undefined}
        placeholder={field.kind === 'url'
          ? 'https://'
          : field.kind === 'date'
            ? 'YYYY-MM'
            : undefined}
        autocapitalize={field.kind === 'url' || field.kind === 'date' ? 'none' : undefined}
        spellcheck={field.kind === 'url' || field.kind === 'date' ? false : undefined}
        required={field.required}
        aria-invalid={invalid}
        aria-describedby={describedBy(field.key, hintId)}
      />
    {/if}
    {#if hint}
      <p class="field-hint" id={hintId}>{hint}</p>
    {/if}
    {#if errors[key]}
      <p class="field-error" id={`${id}-error`}>{errors[key]}</p>
    {/if}
  </div>
{/snippet}

<form
  class="entry-form"
  novalidate
  bind:this={formEl}
  aria-labelledby={headingId}
  oninput={clearFieldError}
  onsubmit={handleSubmit}
  data-testid="entry-form"
>
  <div class="entry-form-head">
    <h3 id={headingId} class="entry-form-title">
      {isNew ? `New ${sectionTitle} Entry` : `Edit ${sectionTitle} Entry`}
    </h3>
    <p class="required-note"><span aria-hidden="true">*</span> Required</p>
  </div>

  {#if conflict}
    <div
      class="notice notice--warning"
      role="alert"
      tabindex="-1"
      bind:this={conflictBox}
      data-testid="entry-conflict"
    >
      <svg class="notice-icon" viewBox="0 0 20 20" aria-hidden="true" focusable="false">
        <path d="M10 3.5 2.5 16.5h15L10 3.5Z" />
        <path d="M10 8.5v3.5" />
        <path d="M10 14.25v.01" />
      </svg>
      <div class="notice-body">
        {#if conflict === 'changed'}
          <p class="notice-title">This entry changed elsewhere. Reload to continue.</p>
          <p>
            Your edits are still in the form, but they were not saved. Reload Latest loads the saved
            entry and discards your edits, so copy anything you want to keep first.
          </p>
        {:else}
          <p class="notice-title">This entry was deleted elsewhere.</p>
          <p>
            Your edits are still in the form, but they were not saved. Reload Latest closes this
            form, so copy anything you want to keep first.
          </p>
        {/if}
      </div>
      <button
        type="button"
        class="button notice-action"
        onclick={reloadLatest}
        disabled={reloading}
      >
        {reloading ? 'Reloading' : 'Reload Latest'}
      </button>
    </div>
  {/if}

  {#if memberConflict}
    <div
      class="notice notice--error"
      role="alert"
      tabindex="-1"
      bind:this={memberConflictBox}
      data-testid="entry-member-conflict"
    >
      <svg class="notice-icon" viewBox="0 0 20 20" aria-hidden="true" focusable="false">
        <circle cx="10" cy="10" r="7.25" />
        <path d="M10 6.5v4" />
        <path d="M10 13.25v.01" />
      </svg>
      <div class="notice-body">
        <p>{MEMBER_CONFLICT_NOTICE}</p>
        <p>Your edits are still in the form but were not saved.</p>
      </div>
      <button type="button" class="button notice-action" onclick={() => window.location.reload()}>
        Reload
      </button>
    </div>
  {/if}

  {#if formError}
    <div
      class="notice notice--error"
      role="alert"
      tabindex="-1"
      bind:this={formErrorBox}
      data-testid="entry-form-error"
    >
      <svg class="notice-icon" viewBox="0 0 20 20" aria-hidden="true" focusable="false">
        <circle cx="10" cy="10" r="7.25" />
        <path d="M10 6.5v4" />
        <path d="M10 13.25v.01" />
      </svg>
      <div class="notice-body">
        <p>{formError}</p>
      </div>
    </div>
  {/if}

  <!-- Disabled while a request is in flight so later typing cannot be lost on success. -->
  <fieldset class="form-body" disabled={busy}>
    <div class="field-grid">
      {#each layoutFields(definition) as item (item.field.key)}
        {@render control(item.field, item.span, item.narrowSpan)}
      {/each}
    </div>
    {#each definition.fields as field (field.key)}
      {#if field.kind === 'highlights'}
        <HighlightsEditor
          {draft}
          {idPrefix}
          label={field.label}
          {errors}
          onRowsChanged={clearHighlightErrors}
        />
      {/if}
    {/each}
  </fieldset>

  <div class="form-actions">
    <button type="button" class="button button--ghost" onclick={onCancel} disabled={busy}>
      Cancel
    </button>
    <button type="submit" class="button button--primary" disabled={busy}>
      {saving ? 'Saving' : isNew ? 'Add Entry' : 'Save Entry'}
    </button>
  </div>
</form>

<style>
  .entry-form {
    display: flex;
    flex-direction: column;
    gap: var(--space-6);
    padding: var(--space-6);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-lg);
    background-color: var(--bg-surface);
    box-shadow: var(--shadow-card);
  }

  .entry-form-head {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: var(--space-4);
    padding-bottom: var(--space-3);
    border-bottom: 1px solid var(--header-border);
  }

  .entry-form-title {
    margin: 0;
    font-size: 1rem;
    font-weight: 600;
    letter-spacing: -0.01em;
    color: var(--ink-primary);
  }

  .required-note {
    margin: 0;
    font-size: 0.75rem;
    color: var(--ink-secondary);
  }

  .required-note span,
  .required-mark {
    color: var(--status-error);
  }

  .form-body {
    margin: 0;
    padding: 0;
    border: none;
    min-inline-size: 0;
    display: flex;
    flex-direction: column;
    gap: var(--space-6);
  }

  /* Six tracks: text fields take three (pairs), dates and choices two (rows of three). */
  .field-grid {
    display: grid;
    grid-template-columns: repeat(6, minmax(0, 1fr));
    gap: var(--space-4);
    align-items: start;
  }

  .field {
    gap: 0.375rem;
  }

  .field--full {
    grid-column: span 6;
  }

  .field--half {
    grid-column: span 3;
  }

  .field--third {
    grid-column: span 2;
  }

  .field-label {
    color: var(--ink-primary);
  }

  .field-hint {
    margin: 0;
    font-size: 0.75rem;
    line-height: 1.4;
    color: var(--ink-secondary);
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

  .input--mono {
    font-family: var(--font-mono);
    font-size: 0.875rem;
    font-variant-numeric: tabular-nums;
    letter-spacing: 0.02em;
  }

  .input--mono::placeholder {
    letter-spacing: 0.02em;
  }

  .select {
    cursor: pointer;
  }

  .text-area {
    resize: vertical;
    field-sizing: content;
    min-block-size: calc(3lh + 1rem);
    max-block-size: 20lh;
    line-height: 1.5;
  }

  .text-area--list {
    min-block-size: calc(2lh + 1rem);
  }

  .field-error {
    margin: 0;
    font-size: 0.75rem;
    font-weight: 500;
    line-height: 1.4;
    color: var(--status-error);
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

  .notice:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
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

  .notice-title {
    font-weight: 600;
  }

  .form-actions {
    display: flex;
    justify-content: flex-end;
    gap: var(--space-2);
    padding-top: var(--space-4);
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

  @media (max-width: 600px) {
    .entry-form {
      padding: var(--space-4);
    }

    .field--narrow-full {
      grid-column: span 6;
    }

    .field--narrow-half {
      grid-column: span 3;
    }

    .notice {
      grid-template-columns: auto minmax(0, 1fr);
    }

    .notice-action {
      grid-column: 2;
      justify-self: start;
    }

    /* Same order on screen as in the DOM, so keyboard and visual order agree. */
    .form-actions {
      flex-direction: column;
    }

    .form-actions .button {
      width: 100%;
    }
  }
</style>
