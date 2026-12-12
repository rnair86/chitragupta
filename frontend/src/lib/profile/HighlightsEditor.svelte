<script lang="ts">
  import { tick } from 'svelte';
  import {
    MAX_HIGHLIGHTS,
    addHighlight,
    moveHighlight,
    removeHighlight,
    type EntryDraft
  } from './definition-form.ts';

  let {
    draft,
    idPrefix,
    label,
    errors,
    onRowsChanged
  }: {
    draft: EntryDraft;
    idPrefix: string;
    label: string;
    errors: Record<string, string>;
    onRowsChanged: () => void;
  } = $props();

  let status = $state('');

  const textId = (i: number) => `${idPrefix}-highlight-${i}`;
  const errorKey = (i: number) => `data.highlights.text:${i}`;
  const rowError = (i: number) => errors[errorKey(i)];

  async function move(index: number, delta: -1 | 1) {
    if (!moveHighlight(draft, index, delta)) return;
    onRowsChanged();
    const to = index + delta;
    status = `Highlight moved to position ${to + 1} of ${draft.highlights.length}.`;
    await tick();
    // The keyed row moved with focus inside it. At either end the pressed button is now
    // disabled and drops focus, so hand it to the row's other move button.
    const atEnd = delta === -1 ? to === 0 : to === draft.highlights.length - 1;
    if (atEnd) {
      const other = delta === -1 ? 'down' : 'up';
      document.getElementById(`${idPrefix}-highlight-${other}-${to}`)?.focus();
    }
  }

  async function add() {
    addHighlight(draft);
    status = '';
    await tick();
    document.getElementById(textId(draft.highlights.length - 1))?.focus();
  }

  async function remove(index: number) {
    removeHighlight(draft, index);
    onRowsChanged();
    status = `Highlight removed. ${draft.highlights.length} left.`;
    await tick();
    const next = Math.min(index, draft.highlights.length - 1);
    document.getElementById(next >= 0 ? textId(next) : `${idPrefix}-add-highlight`)?.focus();
  }
</script>

<fieldset class="highlights" aria-describedby={`${idPrefix}-highlights-hint`}>
  <legend class="highlights-legend">{label}</legend>
  <p class="field-hint" id={`${idPrefix}-highlights-hint`}>
    One achievement per row. Use the arrows to change the order.
  </p>

  {#if draft.highlights.length > 0}
    <ol class="highlight-rows">
      {#each draft.highlights as row, i (row.key)}
        {@const error = rowError(i)}
        <li class="highlight-row" data-testid="highlight-row">
          <span class="highlight-number" aria-hidden="true">{i + 1}</span>
          <div class="highlight-text">
            <label class="visually-hidden" for={textId(i)}>Highlight {i + 1}</label>
            <textarea
              class="input highlight-input"
              id={textId(i)}
              name={`highlight-${i}`}
              data-key={errorKey(i)}
              bind:value={row.text}
              rows="2"
              maxlength="2000"
              aria-invalid={error ? 'true' : 'false'}
              aria-describedby={error ? `${textId(i)}-error` : undefined}></textarea>
            {#if error}
              <p class="field-error" id={`${textId(i)}-error`}>{error}</p>
            {/if}
          </div>
          <div class="highlight-actions">
            <button
              type="button"
              class="icon-button"
              id={`${idPrefix}-highlight-up-${i}`}
              onclick={() => move(i, -1)}
              disabled={i === 0}
              aria-label={`Move highlight ${i + 1} up`}
            >
              <svg viewBox="0 0 20 20" aria-hidden="true" focusable="false">
                <path d="M10 15V5M5 10l5-5 5 5" />
              </svg>
            </button>
            <button
              type="button"
              class="icon-button"
              id={`${idPrefix}-highlight-down-${i}`}
              onclick={() => move(i, 1)}
              disabled={i === draft.highlights.length - 1}
              aria-label={`Move highlight ${i + 1} down`}
            >
              <svg viewBox="0 0 20 20" aria-hidden="true" focusable="false">
                <path d="M10 5v10M5 10l5 5 5-5" />
              </svg>
            </button>
            <button
              type="button"
              class="icon-button icon-button--remove"
              onclick={() => remove(i)}
              aria-label={`Remove highlight ${i + 1}`}
            >
              <svg viewBox="0 0 20 20" aria-hidden="true" focusable="false">
                <path d="M5 5l10 10M15 5L5 15" />
              </svg>
            </button>
          </div>
        </li>
      {/each}
    </ol>
  {:else}
    <p class="field-hint">No highlights yet.</p>
  {/if}

  {#if draft.highlights.length < MAX_HIGHLIGHTS}
    <button
      type="button"
      class="button button--quiet add-highlight"
      id={`${idPrefix}-add-highlight`}
      onclick={add}
    >
      Add Highlight
    </button>
  {/if}

  <p class="visually-hidden" role="status">{status}</p>
</fieldset>

<style>
  .highlights {
    margin: 0;
    padding: 0;
    border: none;
    min-inline-size: 0;
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
  }

  .highlights-legend {
    padding: 0;
    margin-bottom: var(--space-1);
    font-size: 0.8125rem;
    font-weight: 500;
    color: var(--ink-secondary);
  }

  .field-hint {
    margin: 0;
    font-size: 0.8125rem;
    color: var(--ink-secondary);
  }

  .highlight-rows {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }

  .highlight-row {
    display: grid;
    grid-template-columns: 1.5rem minmax(0, 1fr) auto;
    align-items: start;
    gap: var(--space-2);
  }

  .highlight-number {
    padding-top: 0.75rem;
    font-family: var(--font-mono);
    font-size: 0.75rem;
    font-variant-numeric: tabular-nums;
    color: var(--ink-secondary);
    text-align: end;
  }

  .highlight-text {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
  }

  .highlight-input {
    resize: vertical;
    field-sizing: content;
    min-block-size: calc(2lh + 1rem);
    line-height: 1.45;
  }

  .highlight-input:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }

  .highlight-input[aria-invalid='true'] {
    border-color: var(--status-error);
  }

  .field-error {
    margin: 0;
    font-size: 0.8125rem;
    font-weight: 500;
    color: var(--status-error);
  }

  .highlight-actions {
    display: flex;
    gap: var(--space-1);
  }

  .icon-button {
    display: inline-grid;
    place-items: center;
    inline-size: 44px;
    block-size: 44px;
    padding: 0;
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md);
    background-color: var(--bg-surface);
    color: var(--ink-secondary);
    cursor: pointer;
    transition:
      background-color 120ms ease-out,
      border-color 120ms ease-out,
      color 120ms ease-out;
  }

  .icon-button svg {
    inline-size: 18px;
    block-size: 18px;
    fill: none;
    stroke: currentColor;
    stroke-width: 1.75;
    stroke-linecap: round;
    stroke-linejoin: round;
  }

  .icon-button:hover:not(:disabled) {
    background-color: var(--bg-subtle);
    border-color: var(--accent);
    color: var(--ink-primary);
  }

  .icon-button--remove:hover:not(:disabled) {
    border-color: var(--status-error);
    color: var(--status-error);
  }

  .icon-button:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }

  .icon-button:disabled {
    opacity: 0.4;
    cursor: not-allowed;
  }

  .add-highlight {
    align-self: flex-start;
  }

  .visually-hidden {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }

  @media (max-width: 600px) {
    .highlight-row {
      grid-template-columns: minmax(0, 1fr);
      padding-bottom: var(--space-3);
      border-bottom: 1px solid var(--header-border);
    }

    .highlight-number {
      display: none;
    }
  }

  @media (prefers-reduced-motion: reduce) {
    .icon-button {
      transition: none;
    }
  }
</style>
