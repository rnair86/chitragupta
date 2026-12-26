<script lang="ts">
  import { tick } from 'svelte';
  import type { Edit, Override } from './draft-state.ts';
  import type { EntryRow, FieldRow, Flag, SectionRow } from './editor-view.ts';

  let {
    section,
    flagged,
    onEdit,
    onType
  }: {
    section: SectionRow;
    // Keys of the units the last save was refused for.
    flagged: Set<string>;
    onEdit: (edit: Edit) => void;
    // Typing in one box, named by its key, is a single undo step.
    onType: (key: string, edit: Edit) => void;
  } = $props();

  // A moved row's node is re-inserted and loses focus, so it is put back on the same control.
  async function keepFocus(event: Event, edit: Edit) {
    const control = event.currentTarget as HTMLElement;
    onEdit(edit);
    await tick();
    control.focus();
  }

  // The reset button disappears with the override, so focus returns to the box it cleared.
  async function reset(target: Override, id: string) {
    onEdit({ type: 'override', ...target, value: undefined });
    await tick();
    document.getElementById(id)?.focus();
  }

  function toggle(event: Event, row: { entryId?: string; highlightId?: string }) {
    const on = (event.currentTarget as HTMLInputElement).checked;
    void keepFocus(event, { type: 'toggle', sectionId: section.id, ...row, on });
  }

  const valueOf = (event: Event) =>
    (event.currentTarget as HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement).value;

  // Highlights are one line each.
  const oneLine = (event: Event) => valueOf(event).replace(/[\r\n]+/g, ' ');
</script>

{#snippet moveButtons(
  name: string,
  row: { canMoveUp: boolean; canMoveDown: boolean },
  target: { entryId?: string; highlightId?: string }
)}
  <div class="moves">
    {#each ['up', 'down'] as const as direction (direction)}
      {const allowed = $derived(direction === 'up' ? row.canMoveUp : row.canMoveDown)}
      <!-- aria-disabled keeps focus on a button that reaches the end of its list. -->
      <button
        type="button"
        class="button button--quiet move"
        aria-label="Move {name} {direction}"
        aria-disabled={!allowed}
        onclick={(event) => {
          if (allowed) {
            void keepFocus(event, { type: 'move', sectionId: section.id, ...target, direction });
          }
        }}
      >
        <svg viewBox="0 0 20 20" width="18" height="18" aria-hidden="true" focusable="false">
          <path d={direction === 'up' ? 'M10 16V4M5 9l5-5 5 5' : 'M10 4v12M5 11l5 5 5-5'} />
        </svg>
      </button>
    {/each}
  </div>
{/snippet}

{#snippet resetButton(name: string, value: { canReset: boolean }, target: Override, id: string)}
  <button
    type="button"
    class="button button--quiet reset"
    aria-label="Reset {name}"
    aria-disabled={!value.canReset}
    title={value.canReset ? undefined : 'The profile text this would restore no longer exists.'}
    onclick={() => value.canReset && void reset(target, id)}
  >
    Reset
  </button>
{/snippet}

{#snippet flag(
  label: string,
  value: Flag,
  target: Extract<Override, { kind: 'display_style' | 'is_featured' }>,
  set: (on: boolean) => Edit
)}
  <div class="flag">
    <label class="check-row">
      <input
        id="{target.kind}-{target.entryId}"
        type="checkbox"
        checked={value.value}
        onchange={(event) => onEdit(set(event.currentTarget.checked))}
      />
      <span>{label}</span>
    </label>
    {#if value.overridden}
      {@render resetButton(label, value, target, `${target.kind}-${target.entryId}`)}
    {/if}
  </div>
{/snippet}

{#snippet field(entry: EntryRow, row: FieldRow)}
  {const id = $derived(`field-${entry.id}-${row.key}`)}
  {const target = $derived({ kind: 'field', entryId: entry.id, key: row.key } as const)}
  {const type = (event: Event) =>
    onType(id, { type: 'override', ...target, value: valueOf(event) })}
  <div class="field">
    <div class="field-head">
      <label class="field-label" for={id}>{row.label}</label>
      {#if row.overridden}{@render resetButton(row.label, row, target, id)}{/if}
    </div>
    {#if row.kind === 'longtext'}
      <textarea
        {id}
        name={id}
        autocomplete="off"
        class="input"
        rows="3"
        value={row.value}
        aria-invalid={row.error !== undefined}
        aria-describedby={row.error ? `${id}-error` : undefined}
        oninput={type}></textarea>
    {:else if row.kind === 'enum'}
      <select
        {id}
        name={id}
        autocomplete="off"
        class="input"
        value={row.value}
        onchange={(event) => onEdit({ type: 'override', ...target, value: valueOf(event) })}
      >
        <option value="">Not set</option>
        {#each row.enum_values ?? [] as option (option)}
          <option value={option}>{option.replaceAll('_', ' ')}</option>
        {/each}
      </select>
    {:else}
      <input
        {id}
        name={id}
        autocomplete="off"
        class="input"
        type="text"
        value={row.value}
        aria-invalid={row.error !== undefined}
        aria-describedby={row.error ? `${id}-error` : undefined}
        oninput={type}
      />
    {/if}
    {#if row.error}<p class="error" id="{id}-error">{row.error}</p>{/if}
  </div>
{/snippet}

{#snippet badges(removed: boolean, changed: boolean)}
  {#if removed}
    <p><span class="status-badge status-badge--degraded">Removed from profile</span></p>
  {/if}
  {#if changed}
    <p><span class="status-badge status-badge--degraded">Changed on your profile</span></p>
  {/if}
{/snippet}

<section
  class={['panel section', { flagged: flagged.has(`title:${section.id}`) }]}
  aria-label="{section.name} section"
  data-testid="editor-section"
>
  <div class="head">
    <label class="check-row name">
      <input type="checkbox" checked={section.included} onchange={(event) => toggle(event, {})} />
      <span>Include {section.name}</span>
    </label>
    {#if section.included}{@render moveButtons(`${section.name} section`, section, {})}{/if}
  </div>
  {#if section.hidden}<p class="field-hint">Hidden on your profile.</p>{/if}
  {@render badges(section.removed, flagged.has(`title:${section.id}`))}

  {#if section.included}
    {const titleId = $derived(`title-${section.id}`)}
    <div class="field">
      <div class="field-head">
        <label class="field-label" for={titleId}>Section title</label>
        {#if section.title.overridden}
          {@render resetButton(
            'section title',
            section.title,
            { kind: 'title', sectionId: section.id },
            titleId
          )}
        {/if}
      </div>
      <input
        id={titleId}
        name={titleId}
        autocomplete="off"
        class="input"
        type="text"
        maxlength="200"
        value={section.title.value}
        aria-invalid={section.title.error !== undefined}
        aria-describedby={section.title.error ? `${titleId}-error` : undefined}
        oninput={(event) =>
          onType(titleId, {
            type: 'override',
            kind: 'title',
            sectionId: section.id,
            value: valueOf(event)
          })}
      />
      {#if section.title.error}<p class="error" id="{titleId}-error">{section.title.error}</p>{/if}
    </div>

    <ul class="entries">
      {#each section.entries as entry (entry.id)}
        {const label = $derived(
          entry.subtitle ? `${entry.heading} · ${entry.subtitle}` : entry.heading
        )}
        <li
          class={['entry', { flagged: flagged.has(`entry:${entry.id}`) }]}
          data-testid="editor-entry"
        >
          <div class="head">
            <label class="check-row name">
              <input
                type="checkbox"
                checked={entry.included}
                onchange={(event) => toggle(event, { entryId: entry.id })}
              />
              <span>{label}</span>
            </label>
            {#if entry.included}{@render moveButtons(label, entry, { entryId: entry.id })}{/if}
          </div>
          {#if entry.dates}<p class="dates">{entry.dates}</p>{/if}
          {@render badges(entry.removed, flagged.has(`entry:${entry.id}`))}

          {#if entry.included}
            {#if entry.compact}
              {@render flag(
                'Compact (one line)',
                entry.compact,
                { kind: 'display_style', entryId: entry.id },
                (on) => ({
                  type: 'override',
                  kind: 'display_style',
                  entryId: entry.id,
                  value: on ? 'compact' : 'full'
                })
              )}
            {/if}
            {#if entry.featured}
              {@render flag(
                'Featured',
                entry.featured,
                { kind: 'is_featured', entryId: entry.id },
                (on) => ({ type: 'override', kind: 'is_featured', entryId: entry.id, value: on })
              )}
            {/if}

            {#if entry.highlights.length}
              <ul class="highlights" aria-label="Highlights of {entry.heading}">
                {#each entry.highlights as highlight, i (highlight.id)}
                  {const id = $derived(`highlight-${highlight.id}`)}
                  <li class="highlight">
                    <label class="pick">
                      <input
                        type="checkbox"
                        aria-label="Include highlight {i + 1}"
                        checked={highlight.selected}
                        disabled={highlight.removed}
                        onchange={(event) =>
                          toggle(event, { entryId: entry.id, highlightId: highlight.id })}
                      />
                    </label>
                    <div class="highlight-text">
                      {#if highlight.selected}
                        <textarea
                          {id}
                          name={id}
                          autocomplete="off"
                          class="input"
                          rows="2"
                          maxlength="2000"
                          aria-label="Highlight {i + 1}"
                          aria-invalid={highlight.error !== undefined}
                          aria-describedby={highlight.error ? `${id}-error` : undefined}
                          value={highlight.value}
                          onkeydown={(event) => event.key === 'Enter' && event.preventDefault()}
                          oninput={(event) =>
                            onType(id, {
                              type: 'override',
                              kind: 'highlight',
                              entryId: entry.id,
                              highlightId: highlight.id,
                              value: oneLine(event)
                            })}></textarea>
                        {#if highlight.error}
                          <p class="error" id="{id}-error">{highlight.error}</p>
                        {/if}
                      {:else}
                        <p class="left-off">{highlight.value}</p>
                        {#if highlight.removed}
                          <p class="field-hint">
                            No longer in your profile, so saving leaves it off.
                          </p>
                        {/if}
                      {/if}
                    </div>
                    {#if highlight.selected}
                      <div class="highlight-actions">
                        {@render moveButtons(`highlight ${i + 1}`, highlight, {
                          entryId: entry.id,
                          highlightId: highlight.id
                        })}
                        {#if highlight.overridden}
                          {@render resetButton(
                            `highlight ${i + 1}`,
                            highlight,
                            { kind: 'highlight', entryId: entry.id, highlightId: highlight.id },
                            id
                          )}
                        {/if}
                      </div>
                    {/if}
                  </li>
                {/each}
              </ul>
            {/if}

            {#if entry.fields.length}
              <details open={entry.fields.some((f) => f.error !== undefined) || undefined}>
                <summary>Edit wording</summary>
                <div class="fields">
                  {#each entry.fields as row (row.key)}
                    {@render field(entry, row)}
                  {/each}
                </div>
              </details>
            {/if}
          {/if}
        </li>
      {/each}
    </ul>
  {/if}
</section>

<style>
  .section {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
    overflow-wrap: anywhere;
  }

  .head,
  .field-head,
  .flag {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
  }

  .flag {
    justify-content: flex-start;
  }

  .name {
    flex: 1;
    min-width: 0;
    color: var(--ink-primary);
    font-weight: 600;
  }

  .name input,
  .pick input {
    flex: 0 0 auto;
    width: 1.25rem;
    height: 1.25rem;
  }

  .moves,
  .highlight-actions {
    display: flex;
    gap: var(--space-2);
  }

  .move {
    width: 44px;
    padding: 0;
  }

  .move svg {
    fill: none;
    stroke: currentColor;
    stroke-width: 1.75;
    stroke-linecap: round;
    stroke-linejoin: round;
  }

  .move[aria-disabled='true'],
  .reset[aria-disabled='true'] {
    opacity: 0.6;
    cursor: not-allowed;
  }

  .entries,
  .highlights {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
    margin: 0;
    padding: 0;
    list-style: none;
  }

  .entry {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
    padding: var(--space-3) var(--space-4);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md);
  }

  .flagged {
    border-color: var(--status-degraded-border);
  }

  .highlight {
    display: grid;
    grid-template-columns: 44px minmax(0, 1fr) auto;
    align-items: start;
    gap: var(--space-2);
  }

  .pick {
    display: flex;
    align-items: center;
    justify-content: center;
    min-height: 44px;
  }

  /* 16px text keeps iOS Safari from zooming on focus. */
  .input {
    font-size: 1rem;
  }

  textarea.input {
    field-sizing: content;
    resize: vertical;
  }

  .dates {
    font-family: var(--font-mono);
    font-size: 0.75rem;
    font-variant-numeric: tabular-nums;
    color: var(--ink-secondary);
  }

  .left-off {
    max-width: none;
    padding-block: var(--space-3);
    color: var(--ink-secondary);
    font-size: 0.875rem;
  }

  summary {
    min-height: 44px;
    padding-block: var(--space-3);
    font-size: 0.875rem;
    font-weight: 600;
    cursor: pointer;
  }

  .fields {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
  }

  .error {
    color: var(--status-error);
    font-size: 0.8125rem;
  }

  @media (max-width: 600px) {
    .highlight {
      grid-template-columns: 44px minmax(0, 1fr);
    }

    .highlight-actions {
      grid-column: 2;
    }
  }
</style>
