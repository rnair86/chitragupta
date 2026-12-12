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
  <p class="highlights-hint" id={`${idPrefix}-highlights-hint`}>
    One achievement per row. Use the arrows to change the order.
  </p>

  {#if draft.highlights.length > 0}
    <ol class="highlight-rows">
      {#each draft.highlights as row, i (row.key)}
        {@const error = rowError(i)}
        <li class="highlight-row" data-testid="highlight-row">
          <div class="highlight-text">
            <label class="visually-hidden" for={textId(i)}>Highlight {i + 1}</label>
            <textarea
              class="input highlight-input"
              id={textId(i)}
              name={`highlight-${i}`}
              data-key={errorKey(i)}
              bind:value={row.text}
              rows="1"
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
                <path d="M10 15V5M5.5 9.5 10 5l4.5 4.5" />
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
                <path d="M10 5v10M5.5 10.5 10 15l4.5-4.5" />
              </svg>
            </button>
            <button
              type="button"
              class="icon-button icon-button--remove"
              onclick={() => remove(i)}
              aria-label={`Remove highlight ${i + 1}`}
            >
              <svg viewBox="0 0 20 20" aria-hidden="true" focusable="false">
                <path d="M5.5 5.5l9 9M14.5 5.5l-9 9" />
              </svg>
            </button>
          </div>
        </li>
      {/each}
    </ol>
  {:else}
    <p class="highlights-empty">No highlights yet.</p>
  {/if}

  {#if draft.highlights.length < MAX_HIGHLIGHTS}
    <button type="button" class="add-highlight" id={`${idPrefix}-add-highlight`} onclick={add}>
      <svg viewBox="0 0 20 20" aria-hidden="true" focusable="false">
        <path d="M10 4.5v11M4.5 10h11" />
      </svg>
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
    gap: var(--space-2);
  }

  .highlights-legend {
    padding: 0;
    font-size: 0.8125rem;
    font-weight: 500;
    color: var(--ink-primary);
  }

  .highlights-hint,
  .highlights-empty {
    margin: 0;
    font-size: 0.75rem;
    line-height: 1.4;
    color: var(--ink-secondary);
  }

  .highlights-empty {
    max-width: none;
    padding: var(--space-3);
    border: 1px dashed var(--border-subtle);
    border-radius: var(--radius-md);
    font-size: 0.8125rem;
  }

  .highlight-rows {
    list-style: none;
    margin: var(--space-1) 0 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }

  .highlight-row {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    align-items: start;
    gap: var(--space-1);
  }

  .highlight-text {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
  }

  /* One line like the mockup's input, growing for longer achievements. */
  .highlight-input {
    resize: none;
    field-sizing: content;
    min-block-size: 44px;
    max-block-size: 10lh;
    line-height: 1.45;
  }

  /* Without field-sizing (Firefox, older Safari) the row cannot grow, so let it be resized. */
  @supports not (field-sizing: content) {
    .highlight-input {
      resize: vertical;
      min-block-size: calc(2lh + 1rem);
    }
  }

  .highlight-input:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 1px;
  }

  .highlight-input[aria-invalid='true'] {
    border-color: var(--status-error);
  }

  .field-error {
    margin: 0;
    font-size: 0.75rem;
    font-weight: 500;
    color: var(--status-error);
  }

  .highlight-actions {
    display: flex;
  }

  .icon-button,
  .add-highlight {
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

  .icon-button svg,
  .add-highlight svg {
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
    color: var(--ink-primary);
  }

  .icon-button--remove:hover:not(:disabled) {
    color: var(--status-error);
  }

  .icon-button:disabled {
    opacity: 0.3;
    cursor: not-allowed;
  }

  .add-highlight {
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

  .add-highlight:hover {
    background-color: var(--accent-soft);
  }

  .icon-button:focus-visible,
  .add-highlight:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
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
    }

    .highlight-actions {
      justify-content: flex-end;
      margin-top: calc(-1 * var(--space-1));
    }
  }

  @media (prefers-reduced-motion: reduce) {
    .icon-button,
    .add-highlight {
      transition: none;
    }
  }
</style>
