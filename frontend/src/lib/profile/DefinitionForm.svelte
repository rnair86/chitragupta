<script lang="ts">
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { tick, untrack } from 'svelte';
  import {
    apiClient,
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
    pruneBlankHighlights,
    serializeEntryBody,
    toEntryData,
    validateEntryDraft,
    type EntryDraft
  } from './definition-form.ts';
  import HighlightsEditor from './HighlightsEditor.svelte';

  let {
    definition,
    sectionId,
    sectionTitle,
    entry,
    idPrefix,
    onSaved,
    onCancel,
    onReloadLatest
  }: {
    definition: EntryTypeDefinition;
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
    if (base === undefined) {
      return apiClient.POST('/api/v1/profile/sections/{section_id}/entries', {
        params: { path: { section_id: sectionId } },
        body: { data },
        bodySerializer: serializeEntryBody
      });
    }
    return apiClient.PUT('/api/v1/profile/entries/{entry_id}', {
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
    try {
      const { data, error, response } = await send();
      if (isPasswordChangeGate(response.status, error as ApiError | undefined)) {
        await goto(resolve('/change-password'));
        return;
      }
      const ok = response.status === 200 || response.status === 201;
      if (!ok || !data) await releaseForm();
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

{#snippet control(field: FieldDefinition)}
  {@const id = fieldId(field.key)}
  {@const key = `data.${field.key}`}
  {@const hint = fieldHint(definition.entry_type, field)}
  {@const hintId = hint ? `${id}-hint` : undefined}
  {@const invalid = errors[key] ? 'true' : 'false'}
  <div class="field" class:field--wide={field.kind === 'longtext' || field.kind === 'list'}>
    <label class="field-label" for={id}>
      {field.label}{#if field.required}<span class="required-mark" aria-hidden="true"> *</span>{/if}
    </label>
    {#if hint}
      <span class="field-hint" id={hintId}>{hint}</span>
    {/if}
    {#if field.kind === 'longtext' || field.kind === 'list'}
      <textarea
        class="input text-area"
        class:text-area--list={field.kind === 'list'}
        {id}
        name={field.key}
        data-key={key}
        bind:value={draft.values[field.key]}
        maxlength={field.kind === 'longtext' ? 10000 : undefined}
        rows={field.kind === 'longtext' ? 4 : 3}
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
        placeholder={field.kind === 'url' ? 'https://' : undefined}
        autocapitalize={field.kind === 'url' || field.kind === 'date' ? 'none' : undefined}
        spellcheck={field.kind === 'url' || field.kind === 'date' ? false : undefined}
        required={field.required}
        aria-invalid={invalid}
        aria-describedby={describedBy(field.key, hintId)}
      />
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
    <p class="field-hint">Fields marked * are required.</p>
  </div>

  {#if conflict}
    <div
      class="notice notice--warning"
      role="alert"
      tabindex="-1"
      bind:this={conflictBox}
      data-testid="entry-conflict"
    >
      {#if conflict === 'changed'}
        <p class="notice-title">This entry changed elsewhere. Reload to continue.</p>
        <p>
          Your edits are still in the form, but they were not saved. Reload Latest loads the saved
          entry and discards your edits, so copy anything you want to keep first.
        </p>
      {:else}
        <p class="notice-title">This entry was deleted elsewhere.</p>
        <p>
          Your edits are still in the form, but they were not saved. Reload Latest closes this form,
          so copy anything you want to keep first.
        </p>
      {/if}
      <button type="button" class="button" onclick={reloadLatest} disabled={reloading}>
        {reloading ? 'Reloading' : 'Reload Latest'}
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
      <p>{formError}</p>
    </div>
  {/if}

  <!-- Disabled while a request is in flight so later typing cannot be lost on success. -->
  <fieldset class="form-body" disabled={busy}>
    <div class="field-grid">
      {#each definition.fields as field (field.key)}
        {#if field.kind !== 'highlights'}
          {@render control(field)}
        {/if}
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
    <button type="submit" class="button button--primary" disabled={busy}>
      {saving ? 'Saving' : isNew ? 'Add Entry' : 'Save Entry'}
    </button>
    <button type="button" class="button button--quiet" onclick={onCancel} disabled={busy}>
      Cancel
    </button>
  </div>
</form>

<style>
  .entry-form {
    display: flex;
    flex-direction: column;
    gap: var(--space-6);
    padding: var(--space-4);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md);
    background-color: var(--bg-subtle);
  }

  .entry-form-head {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    justify-content: space-between;
    gap: var(--space-1) var(--space-4);
  }

  .entry-form-title {
    margin: 0;
    font-size: 0.9375rem;
    font-weight: 600;
    color: var(--ink-primary);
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

  .field-grid {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 15rem), 1fr));
    gap: var(--space-4) var(--space-6);
  }

  .field--wide {
    grid-column: 1 / -1;
  }

  .field-hint {
    margin: 0;
    font-size: 0.8125rem;
    color: var(--ink-secondary);
  }

  .required-mark {
    color: var(--status-error);
  }

  .input:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }

  .input[aria-invalid='true'] {
    border-color: var(--status-error);
  }

  .input--mono {
    font-family: var(--font-mono);
    font-variant-numeric: tabular-nums;
  }

  .select {
    cursor: pointer;
  }

  .text-area {
    resize: vertical;
    field-sizing: content;
    min-block-size: 4lh;
    max-block-size: 20lh;
    line-height: 1.5;
  }

  .text-area--list {
    min-block-size: 3lh;
  }

  .field-error {
    margin: 0;
    font-size: 0.8125rem;
    font-weight: 500;
    color: var(--status-error);
  }

  .notice {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: var(--space-2);
    padding: var(--space-4);
    border: 1px solid;
    border-radius: var(--radius-md);
    font-size: 0.875rem;
    line-height: 1.5;
  }

  .notice p {
    margin: 0;
    max-width: 68ch;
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
    flex-wrap: wrap;
    gap: var(--space-3);
    padding-top: var(--space-4);
    border-top: 1px solid var(--border-subtle);
  }

  @media (max-width: 600px) {
    .entry-form {
      padding: var(--space-3);
    }

    .form-actions .button {
      flex: 1 1 100%;
    }
  }
</style>
