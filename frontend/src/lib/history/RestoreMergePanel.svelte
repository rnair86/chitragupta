<script lang="ts">
  import type { Token } from './diff.ts';
  import type {
    Keep,
    MergeConflict,
    NewerEntryAction,
    RestoreAndMergePreview
  } from './restore-preview.ts';

  let {
    preview,
    version,
    disabled,
    onsectionpair,
    onentryaction,
    onresolve
  }: {
    preview: RestoreAndMergePreview;
    // The target revision's version, for the "older" side's name.
    version: number;
    disabled: boolean;
    onsectionpair: (currentSectionId: string, restoredSectionId: string | null) => void;
    onentryaction: (entryId: string, action: NewerEntryAction) => void;
    onresolve: (entryId: string, keep: Keep) => void;
  } = $props();

  const uid = $props.id();

  const actionValue = (a: NewerEntryAction) => (a.kind === 'pair' ? `pair:${a.restored}` : a.kind);

  function pickAction(entryId: string, value: string) {
    if (value === 'keep' || value === 'remove') onentryaction(entryId, { kind: value });
    else if (value.startsWith('pair:')) {
      onentryaction(entryId, { kind: 'pair', restored: value.slice('pair:'.length) });
    }
  }

  const sides = (c: MergeConflict): { keep: Keep; title: string; name: string }[] => [
    { keep: 'restored', title: 'Use older version', name: `v${version}: ${c.restoredLabel}` },
    { keep: 'current', title: 'Use current version', name: `Now: ${c.currentLabel}` }
  ];

  const nothingToChoose = $derived(
    preview.sectionChoices.length === 0 &&
      preview.entryChoices.length === 0 &&
      preview.conflicts.length === 0
  );
</script>

{#snippet value(tokens: Token[] | null)}
  {#if tokens === null}
    <span class="merge-empty">Not set</span>
  {:else if tokens.length === 0 || tokens.every((t) => t.text === '')}
    <span class="merge-empty">Empty</span>
  {:else}
    {#each tokens as token, i (i)}
      {#if token.kind === 'removed'}
        <del class="merge-removed">{token.text}</del>
      {:else if token.kind === 'added'}
        <ins class="merge-added">{token.text}</ins>
      {:else}
        {token.text}
      {/if}
    {/each}
  {/if}
{/snippet}

<div class="merge-panel" data-testid="restore-merge-panel">
  {#if nothingToChoose}
    <p class="merge-hint" data-testid="restore-merge-nothing">
      Nothing here can be paired or kept, and no entry conflicts. Restore and merge does the same as
      Restore only.
    </p>
  {/if}

  {#if preview.sectionChoices.length}
    <section class="merge-block" aria-labelledby={`${uid}-sections`}>
      <h3 id={`${uid}-sections`}>Newer sections</h3>
      <p class="merge-hint">
        A newer section is hidden either way. Pair it with a section from v{version} to keep or pair its
        entries there.
      </p>
      <ul class="merge-list">
        {#each preview.sectionChoices as choice (choice.section.id)}
          <li class="merge-row">
            <label class="merge-label" for={`${uid}-sec-${choice.section.id}`}>
              Pair “{choice.section.title}” with
            </label>
            <select
              id={`${uid}-sec-${choice.section.id}`}
              class="input merge-select"
              value={choice.pairedWith ?? ''}
              {disabled}
              onchange={(event) =>
                onsectionpair(choice.section.id, event.currentTarget.value || null)}
              data-testid="restore-section-pair"
              data-section-id={choice.section.id}
            >
              <option value="">Don’t pair</option>
              {#each choice.options as option (option.id)}
                <option value={option.id}>{option.title} (v{version})</option>
              {/each}
            </select>
          </li>
        {/each}
      </ul>
    </section>
  {/if}

  {#if preview.entryChoices.length}
    <section class="merge-block" aria-labelledby={`${uid}-entries`}>
      <h3 id={`${uid}-entries`}>Newer entries</h3>
      <p class="merge-hint">
        Each entry added since v{version} is removed unless you keep it or pair it. A paired entry keeps
        its current ID in the older entry’s place, with the version you choose under Conflicts.
      </p>
      <ul class="merge-list">
        {#each preview.entryChoices as choice (choice.id)}
          <li class="merge-row">
            <label class="merge-label" for={`${uid}-entry-${choice.id}`}>
              <span class="merge-name">{choice.label}</span>
              <span class="merge-meta">{choice.sectionTitle}</span>
            </label>
            <select
              id={`${uid}-entry-${choice.id}`}
              class="input merge-select"
              value={actionValue(choice.action)}
              {disabled}
              onchange={(event) => pickAction(choice.id, event.currentTarget.value)}
              data-testid="restore-entry-action"
              data-entry-id={choice.id}
            >
              <option value="remove">Remove it</option>
              <option value="keep">Keep it after the restored entries</option>
              {#each choice.pairOptions as option (option.id)}
                <option value={`pair:${option.id}`}>Pair with older “{option.label}”</option>
              {/each}
            </select>
          </li>
        {/each}
      </ul>
    </section>
  {/if}

  {#if preview.conflicts.length}
    <section class="merge-block" aria-labelledby={`${uid}-conflicts`}>
      <h3 id={`${uid}-conflicts`}>Conflicts</h3>
      <p class="merge-hint">
        Choose one whole version of each entry. Fields are never mixed between the two.
      </p>
      <ul class="merge-list">
        {#each preview.conflicts as conflict (conflict.entryId)}
          <li>
            <fieldset
              class="merge-conflict"
              data-testid="restore-conflict"
              data-entry-id={conflict.entryId}
              data-resolved={conflict.choice !== null}
            >
              <legend class="merge-legend">
                <span class="merge-kind">{conflict.kind === 'paired' ? 'Paired' : 'Edited'}</span>
                <span class="merge-name">{conflict.label}</span>
              </legend>
              <div class="merge-sides">
                {#each sides(conflict) as side (side.keep)}
                  <label class="merge-side">
                    <span class="merge-side-head">
                      <input
                        type="radio"
                        name={`${uid}-conflict-${conflict.entryId}`}
                        value={side.keep}
                        checked={conflict.choice === side.keep}
                        {disabled}
                        onchange={() => onresolve(conflict.entryId, side.keep)}
                        data-testid={`restore-use-${side.keep}`}
                      />
                      <span class="merge-side-title">{side.title}</span>
                    </span>
                    <span class="merge-side-name">{side.name}</span>
                    {#if conflict.fields.length}
                      <dl class="merge-fields">
                        {#each conflict.fields as field, i (i)}
                          <div class="merge-field">
                            <dt>{field.label}</dt>
                            <dd>
                              {@render value(side.keep === 'restored' ? field.older : field.newer)}
                            </dd>
                          </div>
                        {/each}
                      </dl>
                    {:else}
                      <span class="merge-empty">Same content as the other version</span>
                    {/if}
                  </label>
                {/each}
              </div>
            </fieldset>
          </li>
        {/each}
      </ul>
    </section>
  {/if}
</div>

<style>
  .merge-panel {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
    container-type: inline-size;
  }

  .merge-block {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }

  .merge-block h3 {
    margin: 0;
    font-size: 0.9375rem;
    font-weight: 600;
  }

  .merge-hint {
    margin: 0;
    font-size: 0.875rem;
    line-height: 1.55;
    color: var(--ink-secondary);
  }

  .merge-list {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
    margin: 0;
    padding: 0;
    list-style: none;
  }

  .merge-row {
    display: grid;
    gap: var(--space-1);
  }

  .merge-label {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: var(--space-2);
    font-size: 0.875rem;
    font-weight: 600;
  }

  .merge-name {
    min-width: 0;
    overflow-wrap: anywhere;
  }

  .merge-meta {
    font-size: 0.8125rem;
    font-weight: 400;
    color: var(--ink-secondary);
  }

  /* 16px text so iOS Safari does not zoom when the select takes focus. */
  .merge-select {
    font-size: 1rem;
  }

  .merge-select:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }

  .merge-conflict {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    min-width: 0;
    margin: 0;
    padding: var(--space-3);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md);
  }

  .merge-legend {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: var(--space-2);
    padding: 0 var(--space-1);
    font-size: 0.9375rem;
    font-weight: 600;
  }

  .merge-kind {
    padding: 0 var(--space-2);
    border: 1px solid var(--border-strong);
    border-radius: var(--radius-sm);
    font-size: 0.75rem;
    font-weight: 600;
    color: var(--ink-secondary);
  }

  .merge-sides {
    display: grid;
    gap: var(--space-2);
  }

  @container (min-width: 36rem) {
    .merge-sides {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
  }

  .merge-side {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    min-height: 44px;
    padding: var(--space-3);
    border: 1px solid var(--border-strong);
    border-radius: var(--radius-md);
    background-color: var(--bg-surface);
    cursor: pointer;
    transition:
      background-color 120ms ease-out,
      border-color 120ms ease-out;
  }

  @media (hover: hover) {
    .merge-side:hover {
      border-color: var(--accent);
      background-color: var(--bg-subtle);
    }
  }

  .merge-side:has(input:focus-visible) {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }

  .merge-side:has(input:checked) {
    border-color: var(--accent);
    background-color: var(--accent-soft);
  }

  .merge-side:has(input:disabled) {
    opacity: 0.6;
    cursor: not-allowed;
  }

  .merge-side-head {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    font-size: 0.9375rem;
    font-weight: 600;
  }

  .merge-side-head input {
    width: 1.25rem;
    height: 1.25rem;
    margin: 0;
    accent-color: var(--accent);
  }

  /* The visible focus ring is drawn on the whole card instead. */
  .merge-side-head input:focus-visible {
    outline: none;
  }

  .merge-side-name {
    font-size: 0.875rem;
    color: var(--ink-secondary);
    overflow-wrap: anywhere;
  }

  .merge-fields {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
    margin: 0;
  }

  .merge-field dt {
    font-size: 0.75rem;
    font-weight: 600;
    color: var(--ink-secondary);
  }

  .merge-field dd {
    margin: 0;
    font-size: 0.875rem;
    line-height: 1.5;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }

  /* Colour is never the only cue: removed text is struck through and added text is underlined. */
  .merge-removed {
    background-color: var(--status-error-bg);
    text-decoration: line-through;
    text-decoration-color: var(--status-error);
  }

  .merge-added {
    background-color: var(--status-ok-bg);
    text-decoration: underline;
    text-decoration-color: var(--status-ok);
    text-decoration-thickness: 2px;
  }

  .merge-empty {
    font-size: 0.875rem;
    font-style: italic;
    color: var(--ink-secondary);
  }

  @media (prefers-reduced-motion: reduce) {
    .merge-side {
      transition: none;
    }
  }
</style>
