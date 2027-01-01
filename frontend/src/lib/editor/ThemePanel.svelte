<script lang="ts">
  import { tick, untrack } from 'svelte';
  import type { Edit, PartialTheme, Theme, ThemeField, ThemeSetting } from './draft-state.ts';
  import { clamp, fontOptions, hasOverrides, hexColor, themeValue, type Font } from './theme.ts';

  let {
    overrides,
    defaults,
    fonts,
    defaultsPending = false,
    onEdit,
    onType
  }: {
    overrides: PartialTheme;
    defaults: Theme;
    // Null when the list could not be read.
    fonts: Font[] | null;
    // True while a selected template version's defaults have not arrived with a preview yet.
    defaultsPending?: boolean;
    onEdit: (edit: Edit) => void;
    // Edits under one key in a row are undone in one step.
    onType: (key: string, edit: Edit) => void;
  } = $props();

  const margins = [
    ['page.margins_mm.top', 'Top margin'],
    ['page.margins_mm.right', 'Right margin'],
    ['page.margins_mm.bottom', 'Bottom margin'],
    ['page.margins_mm.left', 'Left margin']
  ] as const;
  const families = [
    ['fonts.body', 'Body font'],
    ['fonts.heading', 'Heading font']
  ] as const;
  const colors = [
    ['colors.text', 'Text color'],
    ['colors.accent', 'Accent color']
  ] as const;

  const get = <F extends ThemeField>(field: F) => themeValue(overrides, defaults, field);
  const set = (setting: ThemeSetting) => onEdit({ type: 'themeOverride', ...setting });
  const controlId = (field: ThemeField) => `theme-${field.replaceAll('.', '-')}`;
  // Font selects stay open while defaults load so a member can override an unavailable font and
  // let the preview return the updated defaults.
  const locked = (field: ThemeField) =>
    defaultsPending &&
    !get(field).overridden &&
    field !== 'fonts.body' &&
    field !== 'fonts.heading';

  const chosen = $derived(
    families.map(([field, label]) => {
      const options = fontOptions(fonts, get(field).value);
      const current = options.find((o) => o.family === get(field).value)!;
      return { field, label, options, unavailable: current.unavailable };
    })
  );
  const unavailable = $derived(chosen.some((c) => c.unavailable));

  let open = $state(untrack(() => unavailable));
  let summary: HTMLElement;
  // Color fields holding text that is not a color, by the value they kept. Once that value changes,
  // by Reset, Undo or the picker, the text is replaced and the error no longer applies.
  let badColor = $state<Partial<Record<ThemeField, string>>>({});
  const isBad = (field: (typeof colors)[number][0]) => badColor[field] === get(field).value;

  async function reset(field: ThemeField) {
    onEdit({ type: 'resetThemeOverride', field });
    await tick();
    document.getElementById(controlId(field))?.focus();
  }

  function resetAll() {
    onEdit({ type: 'resetAllThemeOverrides' });
    summary.focus();
  }

  function setNumber(
    field: 'fonts.size_pt' | (typeof margins)[number][0],
    input: HTMLInputElement,
    min: number,
    max: number
  ) {
    if (!Number.isNaN(input.valueAsNumber)) {
      set({ field, value: clamp(input.valueAsNumber, min, max) });
    }
    // Shows what was kept, which an unchanged draft would not redraw.
    input.value = String(get(field).value);
  }

  function setColorText(field: (typeof colors)[number][0], input: HTMLInputElement) {
    const value = hexColor(input.value);
    badColor[field] = value === null ? get(field).value : undefined;
    if (value === null) return;
    set({ field, value });
    input.value = value;
  }
</script>

{#snippet head(field: ThemeField, label: string)}
  <div class="field-head">
    <label class="field-label" for={controlId(field)}>{label}</label>
    {#if get(field).overridden}
      <button
        type="button"
        class="button button--quiet"
        aria-label="Reset {label.toLowerCase()}"
        disabled={defaultsPending}
        onclick={() => void reset(field)}
      >
        Reset
      </button>
    {:else}
      <span class="inherited">
        {defaultsPending ? 'Loading template default…' : 'Template default'}
      </span>
    {/if}
  </div>
{/snippet}

{#snippet number(field: (typeof margins)[number][0] | 'fonts.size_pt', label: string)}
  {const [min, max, step] = $derived(field === 'fonts.size_pt' ? [8, 14, 0.5] : [5, 40, 1])}
  <div class="field">
    {@render head(field, label)}
    <input
      id={controlId(field)}
      name={controlId(field)}
      autocomplete="off"
      class="input"
      type="number"
      inputmode="decimal"
      {min}
      {max}
      {step}
      value={get(field).value}
      disabled={locked(field)}
      aria-describedby="{controlId(field)}-hint"
      onchange={(event) => setNumber(field, event.currentTarget, min, max)}
    />
    <span class="field-hint" id="{controlId(field)}-hint">
      {min} to {max}
      {field === 'fonts.size_pt' ? 'points' : 'mm'}
    </span>
  </div>
{/snippet}

<details class="panel theme" data-testid="theme-panel" bind:open>
  <summary bind:this={summary}>
    <h2>Theme</h2>
    {#if unavailable}
      <span class="status-badge status-badge--degraded">Font unavailable</span>
    {:else if hasOverrides(overrides)}
      <span class="status-badge status-badge--loading">Customized</span>
    {/if}
  </summary>

  <div class="controls">
    {#if defaultsPending}
      <p class="field-hint defaults-pending" role="status" data-testid="theme-defaults-pending">
        The updated template defaults are not loaded yet. They arrive with the preview; inherited
        controls are held until then, while font choices stay available.
      </p>
    {/if}
    <div class="field">
      {@render head('page.paper', 'Paper size')}
      <select
        id={controlId('page.paper')}
        name={controlId('page.paper')}
        autocomplete="off"
        class="input"
        value={get('page.paper').value}
        disabled={locked('page.paper')}
        onchange={(event) =>
          set({
            field: 'page.paper',
            value: event.currentTarget.value as Theme['page']['paper']
          })}
      >
        <option value="us-letter">US Letter</option>
        <option value="a4">A4</option>
      </select>
    </div>

    <div class="grid">
      {#each margins as [field, label] (field)}
        {@render number(field, label)}
      {/each}
    </div>

    <div class="grid">
      {#each chosen as { field, label, options, unavailable: missing } (field)}
        <div class="field">
          {@render head(field, label)}
          <select
            id={controlId(field)}
            name={controlId(field)}
            autocomplete="off"
            class="input"
            value={get(field).value}
            disabled={locked(field)}
            aria-invalid={missing}
            aria-describedby={missing ? `${controlId(field)}-warning` : undefined}
            onchange={(event) => set({ field, value: event.currentTarget.value })}
          >
            {#each options as option (option.family)}
              <option value={option.family}>{option.label}</option>
            {/each}
          </select>
          {#if missing}
            <span class="error" id="{controlId(field)}-warning" role="alert">
              This font is no longer available. Pick another to preview and save.
            </span>
          {/if}
        </div>
      {/each}
      {#if fonts === null}
        <p class="field-hint">The font list could not be loaded. Reload to pick another font.</p>
      {/if}
      {@render number('fonts.size_pt', 'Text size')}
    </div>

    <div class="grid">
      {#each colors as [field, label] (field)}
        <div class="field">
          {@render head(field, label)}
          <div class="color">
            <input
              type="color"
              class="swatch"
              aria-label="{label} picker"
              value={get(field).value}
              disabled={locked(field)}
              oninput={(event) =>
                onType(field, {
                  type: 'themeOverride',
                  field,
                  value: event.currentTarget.value
                })}
            />
            <input
              id={controlId(field)}
              name={controlId(field)}
              autocomplete="off"
              class="input hex"
              type="text"
              spellcheck="false"
              maxlength="7"
              value={get(field).value}
              disabled={locked(field)}
              aria-invalid={isBad(field)}
              aria-describedby={isBad(field) ? `${controlId(field)}-error` : undefined}
              oninput={(event) => {
                // Previews as soon as the color is whole; anything shorter waits for the change.
                const { value } = event.currentTarget;
                if (value.length === 7 && hexColor(value)) {
                  setColorText(field, event.currentTarget);
                }
              }}
              onchange={(event) => setColorText(field, event.currentTarget)}
            />
          </div>
          {#if isBad(field)}
            <span class="error" id="{controlId(field)}-error" role="alert">
              Use a color like #1e3a5f. The last valid color is kept.
            </span>
          {/if}
        </div>
      {/each}
    </div>

    <div class="field">
      {@render head('layout.company_grouping', 'Company grouping')}
      <span class="check-row">
        <input
          id={controlId('layout.company_grouping')}
          name={controlId('layout.company_grouping')}
          autocomplete="off"
          type="checkbox"
          checked={get('layout.company_grouping').value}
          disabled={locked('layout.company_grouping')}
          onchange={(event) =>
            set({ field: 'layout.company_grouping', value: event.currentTarget.checked })}
        />
        <label class="group-label" for={controlId('layout.company_grouping')}>
          Group roles at the same company
        </label>
      </span>
    </div>

    {#if hasOverrides(overrides)}
      <button type="button" class="button reset-all" disabled={defaultsPending} onclick={resetAll}>
        Reset All Theme Overrides
      </button>
    {/if}
  </div>
</details>

<style>
  summary {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
    min-height: 44px;
    cursor: pointer;
  }

  summary::before {
    content: '';
    width: 0.5rem;
    height: 0.5rem;
    border: solid currentColor;
    border-width: 0 1.75px 1.75px 0;
    rotate: -45deg;
  }

  .theme[open] summary::before {
    rotate: 45deg;
  }

  h2 {
    font-size: 1.125rem;
  }

  .controls {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
    padding-top: var(--space-4);
  }

  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(14rem, 1fr));
    align-items: start;
    gap: var(--space-4);
  }

  /* One height with or without Reset, so fields do not jump as they change. */
  .field-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
    min-height: 44px;
  }

  .inherited {
    font-size: 0.75rem;
    color: var(--ink-secondary);
  }

  /* 16px text keeps iOS Safari from zooming on focus. */
  .input {
    font-size: 1rem;
  }

  .color {
    display: flex;
    gap: var(--space-2);
  }

  .swatch {
    flex: 0 0 auto;
    width: 44px;
    height: 44px;
    padding: var(--space-1);
    border: 1px solid var(--border-strong);
    border-radius: var(--radius-md);
    background-color: var(--bg-surface);
    cursor: pointer;
  }

  .hex {
    font-family: var(--font-mono);
  }

  .group-label {
    display: inline-flex;
    align-items: center;
    min-height: 44px;
  }

  .error {
    color: var(--status-error);
    font-size: 0.8125rem;
  }

  .reset-all {
    align-self: flex-start;
  }
</style>
