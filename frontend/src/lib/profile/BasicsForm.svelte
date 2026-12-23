<script lang="ts">
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { tick, untrack } from 'svelte';
  import {
    MEMBER_CONFLICT_NOTICE,
    createApiClient,
    isMemberConflict,
    isPasswordChangeGate,
    type ProfileBasics
  } from '#lib/api/client.ts';
  import {
    MAX_LINKS,
    MAX_VARIANTS,
    constraintMessage,
    detailKey,
    draftFromBasics,
    emptyLink,
    fieldMessage,
    keptVariants,
    newVariant,
    pruneBlankRows,
    rekeyVariantErrors,
    toPutBody,
    validateDraft,
    type BasicsDraft,
    type FieldIssue,
    type VariantDraft
  } from './basics-form.ts';

  type TextKey = Exclude<keyof BasicsDraft, 'links' | 'variants'>;
  const MARKED_FIELDS_MESSAGE = 'Some fields need attention. Fix the marked fields and save again.';

  let {
    basics,
    memberId,
    onSaved,
    onCancel,
    onReloadLatest
  }: {
    basics: ProfileBasics;
    memberId: string;
    onSaved: (saved: ProfileBasics) => Promise<void> | void;
    onCancel: () => void;
    onReloadLatest: () => Promise<void>;
  } = $props();

  // The copy the edit started from; it supplies expected_version and the fields the form hides.
  let base = $state(untrack(() => basics));
  let draft = $state<BasicsDraft>(untrack(() => draftFromBasics(basics)));
  let errors = $state<Record<string, string>>({});
  let formError = $state<string | null>(null);
  let conflict = $state(false);
  let memberConflict = $state(false);
  let saving = $state(false);
  let reloading = $state(false);
  let conflictBox = $state<HTMLDivElement | null>(null);
  let memberConflictBox = $state<HTMLDivElement | null>(null);
  let formErrorBox = $state<HTMLDivElement | null>(null);
  let formEl = $state<HTMLFormElement | null>(null);
  let kept = $derived(keptVariants(draft));
  let atVariantLimit = $derived(kept.length >= MAX_VARIANTS);

  const fieldIds: Record<string, string> = {
    name: 'basics-name',
    title: 'basics-title',
    email: 'basics-email',
    phone: 'basics-phone',
    'location.city': 'basics-city',
    'location.region': 'basics-region',
    'location.countryCode': 'basics-country',
    'custom.seeking': 'basics-seeking',
    'custom.monogram': 'basics-monogram'
  };

  function idFor(key: string): string | undefined {
    const link = /^links\.(label|url):(\d+)$/.exec(key);
    if (link) return `basics-link-${link[1]}-${link[2]}`;
    const variant = /^summary_variants\.(name|headline|summary):(\d+)$/.exec(key);
    if (variant) {
      const row = kept[Number(variant[2])];
      return row && variantId(variant[1], row);
    }
    return fieldIds[key];
  }

  function variantId(part: string, variant: VariantDraft): string {
    return `basics-variant-${part}-${variant.key}`;
  }

  function describedBy(key: string, hintId?: string): string | undefined {
    const ids = [hintId, errors[key] ? `${idFor(key)}-error` : undefined].filter(Boolean);
    return ids.length > 0 ? ids.join(' ') : undefined;
  }

  async function showIssues(issues: FieldIssue[]) {
    const next: Record<string, string> = {};
    const unplaced: string[] = [];
    for (const issue of issues) {
      const key = detailKey(issue.field, issue.index);
      if (idFor(key) && !next[key]) next[key] = issue.message;
      else if (!idFor(key)) unplaced.push(issue.message);
    }
    errors = next;
    formError = unplaced.length > 0 ? unplaced.join(' ') : MARKED_FIELDS_MESSAGE;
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

  // Error paths re-enable the fields before moving focus into them; a disabled field cannot
  // take focus. A successful save stays disabled until the page refresh closes the form.
  async function releaseForm() {
    saving = false;
    await tick();
  }

  async function handleSubmit(event: SubmitEvent) {
    event.preventDefault();
    if (saving || reloading) return;
    pruneBlankRows(draft);
    await tick();
    const issues: FieldIssue[] = [];
    for (const el of formEl?.querySelectorAll<HTMLInputElement | HTMLTextAreaElement>(
      '[data-key]'
    ) ?? []) {
      if (el.validity.valid) continue;
      const [field, index] = (el.dataset.key ?? '').split(':');
      issues.push({
        field,
        index: index === undefined ? undefined : Number(index),
        message: constraintMessage(el.dataset.key ?? '', el.validationMessage)
      });
    }
    issues.push(...validateDraft(draft));
    if (issues.length > 0) {
      await showIssues(issues);
      return;
    }
    saving = true;
    errors = {};
    formError = null;
    memberConflict = false;
    try {
      const { data, error, response } = await createApiClient(undefined, memberId).PUT(
        '/api/v1/profile/basics',
        {
          body: toPutBody(draft, base)
        }
      );
      if (isPasswordChangeGate(response.status, error)) {
        await goto(resolve('/change-password'));
        return;
      }
      if (response.status !== 200 || !data) await releaseForm();
      if (isMemberConflict(response.status, error)) {
        conflict = false;
        memberConflict = true;
        await tick();
        memberConflictBox?.focus();
        return;
      }
      if (response.status === 409) {
        conflict = true;
        await tick();
        conflictBox?.focus();
        return;
      }
      if (response.status === 400 && error?.details?.length) {
        await showIssues(
          error.details.map((d) => ({
            field: d.field ?? '',
            index: d.index ?? undefined,
            message: fieldMessage(d)
          }))
        );
        return;
      }
      if (!response.ok || !data) {
        formError =
          response.status === 401
            ? 'Your session ended. Sign in again in another tab, then save; your edits are still here.'
            : `Could not save your basics (HTTP ${response.status}). Your edits are still here; try again.`;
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
      await onReloadLatest();
      base = basics;
      draft = draftFromBasics(basics);
      errors = {};
      formError = null;
      conflict = false;
      reloading = false;
      await tick();
      document.getElementById('basics-name')?.focus();
    } finally {
      reloading = false;
    }
  }

  async function addLink() {
    draft.links.push(emptyLink());
    await tick();
    document.getElementById(`basics-link-label-${draft.links.length - 1}`)?.focus();
  }

  async function removeLink(index: number) {
    draft.links.splice(index, 1);
    errors = {};
    await tick();
    const next = Math.min(index, draft.links.length - 1);
    document.getElementById(next >= 0 ? `basics-link-label-${next}` : 'basics-add-link')?.focus();
  }

  async function addVariant() {
    const variant = newVariant(draft.variants);
    draft.variants.push(variant);
    await tick();
    document.getElementById(variantId('name', variant))?.focus();
  }

  async function setRemoved(variant: VariantDraft, removed: boolean) {
    const before = kept;
    variant.removed = removed;
    errors = rekeyVariantErrors(errors, before, keptVariants(draft));
    if (formError === MARKED_FIELDS_MESSAGE && Object.keys(errors).length === 0) formError = null;
    await tick();
    document.getElementById(variantId(removed ? 'restore' : 'name', variant))?.focus();
  }
</script>

{#snippet textField(
  key: string,
  prop: TextKey,
  label: string,
  attrs: Record<string, string | number | boolean>,
  hint?: string
)}
  {@const id = idFor(key) ?? key}
  <div class="field">
    <label class="field-label" for={id}>{label}</label>
    <input
      class="input"
      {id}
      name={prop}
      data-key={key}
      bind:value={draft[prop]}
      aria-invalid={errors[key] ? 'true' : 'false'}
      aria-describedby={describedBy(key, hint ? `${id}-hint` : undefined)}
      {...attrs}
    />
    {#if hint}
      <p class="field-hint" id={`${id}-hint`}>{hint}</p>
    {/if}
    {#if errors[key]}
      <p class="field-error" id={`${id}-error`}>{errors[key]}</p>
    {/if}
  </div>
{/snippet}

{#snippet fieldError(key: string)}
  {#if errors[key]}
    <p class="field-error" id={`${idFor(key)}-error`}>{errors[key]}</p>
  {/if}
{/snippet}

{#snippet variantCard(variant: VariantDraft, number: number)}
  {const position = $derived(kept.indexOf(variant))}
  {const nameKey = $derived(`summary_variants.name:${position}`)}
  {const headlineKey = $derived(`summary_variants.headline:${position}`)}
  {const summaryKey = $derived(`summary_variants.summary:${position}`)}
  <div class="intro" role="group" aria-labelledby={variantId('title', variant)}>
    <div class="intro-head">
      <p class="intro-title" id={variantId('title', variant)}>Introduction {number}</p>
      <button
        type="button"
        class="icon-button"
        onclick={() => setRemoved(variant, true)}
        aria-label={`Remove introduction ${number}${variant.name.trim() ? `, ${variant.name.trim()}` : ''}`}
      >
        <svg viewBox="0 0 20 20" aria-hidden="true" focusable="false">
          <path d="M5.5 5.5l9 9M14.5 5.5l-9 9" />
        </svg>
      </button>
    </div>
    <div class="field">
      <label class="field-label" for={variantId('name', variant)}>Introduction Name</label>
      <input
        class="input"
        id={variantId('name', variant)}
        name={`introduction-name-${variant.key}`}
        data-key={nameKey}
        bind:value={variant.name}
        autocomplete="off"
        maxlength="100"
        aria-required="true"
        aria-invalid={errors[nameKey] ? 'true' : 'false'}
        aria-describedby={describedBy(nameKey)}
      />
      {@render fieldError(nameKey)}
    </div>
    <div class="field">
      <label class="field-label" for={variantId('headline', variant)}>Tagline</label>
      <input
        class="input"
        id={variantId('headline', variant)}
        name={`introduction-tagline-${variant.key}`}
        data-key={headlineKey}
        bind:value={variant.headline}
        autocomplete="off"
        maxlength="200"
        aria-invalid={errors[headlineKey] ? 'true' : 'false'}
        aria-describedby={describedBy(headlineKey)}
      />
      {@render fieldError(headlineKey)}
    </div>
    <div class="field">
      <label class="field-label" for={variantId('summary', variant)}>Summary</label>
      <textarea
        class="input summary-input"
        id={variantId('summary', variant)}
        name={`introduction-summary-${variant.key}`}
        data-key={summaryKey}
        bind:value={variant.summary}
        maxlength="10000"
        rows="6"
        aria-required="true"
        aria-invalid={errors[summaryKey] ? 'true' : 'false'}
        aria-describedby={describedBy(summaryKey, 'basics-introductions-hint')}></textarea>
      {@render fieldError(summaryKey)}
    </div>
  </div>
{/snippet}

{#snippet removedCard(variant: VariantDraft, number: number)}
  {const title = $derived(variant.name.trim() || `Introduction ${number}`)}
  <div class="intro intro--removed">
    <p><strong>{title}</strong> will be removed when you save.</p>
    <button
      type="button"
      class="button button--quiet"
      id={variantId('restore', variant)}
      onclick={() => setRemoved(variant, false)}
      disabled={atVariantLimit}
      aria-label={`Undo removing ${title}`}
    >
      Undo
    </button>
  </div>
{/snippet}

{#snippet noticeIcon(kind: 'warning' | 'error')}
  <svg class="notice-icon" viewBox="0 0 20 20" aria-hidden="true" focusable="false">
    {#if kind === 'warning'}
      <path d="M10 3.5 2.5 16.5h15L10 3.5Z" />
      <path d="M10 8.5v3.5" />
      <path d="M10 14.25v.01" />
    {:else}
      <circle cx="10" cy="10" r="7.25" />
      <path d="M10 6.5v4" />
      <path d="M10 13.25v.01" />
    {/if}
  </svg>
{/snippet}

<form
  class="basics-form"
  novalidate
  bind:this={formEl}
  aria-labelledby="basics-heading"
  oninput={clearFieldError}
  onsubmit={handleSubmit}
  data-testid="basics-form"
>
  {#if conflict}
    <div
      class="notice notice--warning"
      role="alert"
      tabindex="-1"
      bind:this={conflictBox}
      data-testid="basics-conflict"
    >
      {@render noticeIcon('warning')}
      <div class="notice-body">
        <p class="notice-title">These basics changed elsewhere</p>
        <p>
          Your edits are still in the form, but they were not saved. Reload Latest loads the saved
          version and discards your edits, so copy anything you want to keep first.
        </p>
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
      data-testid="basics-member-conflict"
    >
      {@render noticeIcon('error')}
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
      data-testid="basics-form-error"
    >
      {@render noticeIcon('error')}
      <div class="notice-body">
        <p>{formError}</p>
      </div>
    </div>
  {/if}

  <!-- Disabled while a request is in flight so later typing cannot be lost on success. -->
  <fieldset class="form-body" disabled={saving || reloading}>
    <div class="field-grid">
      {@render textField('name', 'name', 'Name', { autocomplete: 'name', maxlength: 200 })}
      {@render textField('email', 'email', 'Email', {
        type: 'email',
        autocomplete: 'email',
        maxlength: 254,
        autocapitalize: 'none',
        spellcheck: false
      })}
      {@render textField('phone', 'phone', 'Phone', {
        type: 'tel',
        autocomplete: 'tel',
        maxlength: 50
      })}
      {@render textField('title', 'title', 'Headline', {
        autocomplete: 'organization-title',
        maxlength: 200
      })}
    </div>

    <fieldset class="group">
      <legend class="group-legend">Location</legend>
      <div class="field-grid field-grid--location">
        {@render textField('location.city', 'city', 'City', {
          autocomplete: 'address-level2',
          maxlength: 200
        })}
        {@render textField('location.region', 'region', 'Region', {
          autocomplete: 'address-level1',
          maxlength: 200
        })}
        {@render textField(
          'location.countryCode',
          'countryCode',
          'Country Code',
          {
            autocomplete: 'country',
            maxlength: 2,
            pattern: '[A-Za-z]{2}',
            autocapitalize: 'characters',
            spellcheck: false
          },
          'Two letters, such as US.'
        )}
      </div>
    </fieldset>

    <fieldset class="group">
      <legend class="group-legend">Links</legend>
      {#if draft.links.length === 0}
        <p class="group-empty">No links yet. Add a portfolio, profile or code host.</p>
      {:else}
        <ol class="link-rows">
          {#each draft.links as link, i (i)}
            {@const labelKey = `links.label:${i}`}
            {@const urlKey = `links.url:${i}`}
            <li class="link-row">
              <div class="field">
                <label class="field-label" for={`basics-link-label-${i}`}>Label</label>
                <input
                  class="input"
                  id={`basics-link-label-${i}`}
                  name={`link-label-${i}`}
                  data-key={labelKey}
                  bind:value={link.label}
                  maxlength="100"
                  aria-invalid={errors[labelKey] ? 'true' : 'false'}
                  aria-describedby={describedBy(labelKey)}
                />
                {#if errors[labelKey]}
                  <p class="field-error" id={`basics-link-label-${i}-error`}>{errors[labelKey]}</p>
                {/if}
              </div>
              <div class="field">
                <label class="field-label" for={`basics-link-url-${i}`}>URL</label>
                <input
                  class="input"
                  id={`basics-link-url-${i}`}
                  name={`link-url-${i}`}
                  type="url"
                  data-key={urlKey}
                  bind:value={link.url}
                  maxlength="2048"
                  autocapitalize="none"
                  spellcheck="false"
                  placeholder="https://"
                  aria-invalid={errors[urlKey] ? 'true' : 'false'}
                  aria-describedby={describedBy(urlKey)}
                />
                {#if errors[urlKey]}
                  <p class="field-error" id={`basics-link-url-${i}-error`}>{errors[urlKey]}</p>
                {/if}
              </div>
              <button
                type="button"
                class="icon-button link-remove"
                onclick={() => removeLink(i)}
                aria-label={`Remove link ${i + 1}${link.label ? `, ${link.label}` : ''}`}
              >
                <svg viewBox="0 0 20 20" aria-hidden="true" focusable="false">
                  <path d="M5.5 5.5l9 9M14.5 5.5l-9 9" />
                </svg>
              </button>
            </li>
          {/each}
        </ol>
      {/if}
      {#if draft.links.length < MAX_LINKS}
        <button type="button" class="text-action" id="basics-add-link" onclick={addLink}>
          <svg viewBox="0 0 20 20" aria-hidden="true" focusable="false">
            <path d="M10 4.5v11M4.5 10h11" />
          </svg>
          Add Link
        </button>
      {/if}
    </fieldset>

    <fieldset class="group">
      <legend class="group-legend">Introductions</legend>
      <p class="field-hint" id="basics-introductions-hint">
        Keep a one-line tagline and a summary for each kind of role. Blank lines between paragraphs
        are kept.
      </p>
      {#if draft.variants.length === 0}
        <p class="group-empty">No introductions yet.</p>
      {:else}
        <ol class="intro-rows">
          {#each draft.variants as variant, i (variant.key)}
            <li>
              {#if variant.removed}
                {@render removedCard(variant, i + 1)}
              {:else}
                {@render variantCard(variant, i + 1)}
              {/if}
            </li>
          {/each}
        </ol>
      {/if}
      {#if atVariantLimit}
        <p class="field-hint">You have {MAX_VARIANTS} introductions, the most you can keep.</p>
      {:else}
        <button type="button" class="text-action" id="basics-add-introduction" onclick={addVariant}>
          <svg viewBox="0 0 20 20" aria-hidden="true" focusable="false">
            <path d="M10 4.5v11M4.5 10h11" />
          </svg>
          Add Introduction
        </button>
      {/if}
    </fieldset>

    <div class="field-grid">
      {@render textField(
        'custom.seeking',
        'seeking',
        'Seeking',
        { maxlength: 200 },
        'The roles you are looking for.'
      )}
      {@render textField(
        'custom.monogram',
        'monogram',
        'Monogram',
        { maxlength: 4, autocapitalize: 'characters' },
        'Up to 4 characters, shown on some templates.'
      )}
    </div>
  </fieldset>

  <div class="form-actions">
    <button
      type="button"
      class="button button--ghost"
      onclick={onCancel}
      disabled={saving || reloading}
    >
      Cancel
    </button>
    <button type="submit" class="button button--primary" disabled={saving || reloading}>
      {saving ? 'Saving' : 'Save Basics'}
    </button>
  </div>
</form>

<style>
  .basics-form {
    display: flex;
    flex-direction: column;
    gap: var(--space-6);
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
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: var(--space-4);
  }

  .field-grid--location {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }

  .group {
    margin: 0;
    padding: var(--space-6) 0 0;
    border: none;
    border-top: 1px solid var(--header-border);
    min-inline-size: 0;
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
  }

  /* Floated so the legend sits inside the group, below its divider, instead of on the border. */
  .group-legend {
    float: left;
    width: 100%;
    padding: 0;
    font-size: 0.875rem;
    font-weight: 600;
    color: var(--ink-primary);
  }

  .group-legend + * {
    clear: both;
  }

  .group-empty {
    margin: 0;
    padding: var(--space-3);
    border: 1px dashed var(--border-subtle);
    border-radius: var(--radius-md);
    font-size: 0.8125rem;
    color: var(--ink-secondary);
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

  .input:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 1px;
  }

  .input:user-invalid,
  .input[aria-invalid='true'] {
    border-color: var(--status-error);
  }

  .field-error {
    margin: 0;
    font-size: 0.75rem;
    font-weight: 500;
    line-height: 1.4;
    color: var(--status-error);
  }

  .summary-input {
    resize: vertical;
    field-sizing: content;
    min-block-size: 6lh;
    max-block-size: 24lh;
    line-height: 1.55;
  }

  .intro-rows,
  .link-rows {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
  }

  .intro {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
    padding: var(--space-4);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md);
  }

  .intro-head,
  .intro--removed {
    display: flex;
    flex-direction: row;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-3);
  }

  .intro-title,
  .intro--removed p {
    margin: 0;
    min-width: 0;
    overflow-wrap: anywhere;
    font-size: 0.875rem;
    color: var(--ink-primary);
  }

  .intro-title {
    font-weight: 600;
  }

  .intro--removed {
    border-style: dashed;
  }

  .link-row {
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(0, 2fr) auto;
    align-items: start;
    gap: var(--space-3);
  }

  /* Line the remove button up with the inputs, below the labels. */
  .link-remove {
    margin-top: calc(0.8125rem * 1.4 + var(--space-1));
  }

  .icon-button,
  .text-action {
    border: none;
    border-radius: var(--radius-md);
    background-color: transparent;
    cursor: pointer;
    transition:
      background-color 120ms ease-out,
      color 120ms ease-out;
  }

  .icon-button {
    display: inline-grid;
    place-items: center;
    inline-size: 44px;
    block-size: 44px;
    padding: 0;
    color: var(--ink-secondary);
  }

  .icon-button:hover:not(:disabled) {
    background-color: var(--bg-subtle);
    color: var(--status-error);
  }

  .icon-button svg,
  .text-action svg {
    inline-size: 18px;
    block-size: 18px;
    fill: none;
    stroke: currentColor;
    stroke-width: 1.75;
    stroke-linecap: round;
    stroke-linejoin: round;
  }

  .text-action {
    align-self: flex-start;
    /* Optical alignment: the icon, not the hover box, lines up with the inputs. */
    margin-inline-start: calc(-1 * var(--space-2));
    display: inline-flex;
    align-items: center;
    gap: var(--space-2);
    min-block-size: 44px;
    padding: 0 var(--space-3) 0 var(--space-2);
    font: inherit;
    font-size: 0.875rem;
    font-weight: 600;
    color: var(--accent);
  }

  .text-action:hover:not(:disabled) {
    background-color: var(--accent-soft);
  }

  .icon-button:focus-visible,
  .text-action:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }

  .icon-button:disabled,
  .text-action:disabled {
    opacity: 0.4;
    cursor: not-allowed;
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
    .field-grid {
      grid-template-columns: minmax(0, 1fr);
    }

    /* City and Region pair up; the country code takes its own row. */
    .field-grid--location {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }

    .field-grid--location > :last-child {
      grid-column: 1 / -1;
    }

    .link-row {
      grid-template-columns: minmax(0, 1fr) auto;
      padding-bottom: var(--space-3);
      border-bottom: 1px solid var(--header-border);
    }

    .link-row > :nth-child(2) {
      grid-column: 1 / -1;
    }

    .link-remove {
      grid-column: 2;
      grid-row: 1;
    }

    /* Same order on screen as in the DOM, so keyboard and visual order agree. */
    .form-actions {
      flex-direction: column;
    }

    .form-actions .button {
      width: 100%;
    }
  }

  @media (prefers-reduced-motion: reduce) {
    .icon-button,
    .text-action {
      transition: none;
    }
  }
</style>
