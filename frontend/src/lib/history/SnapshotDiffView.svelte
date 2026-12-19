<script lang="ts">
  import type { SnapshotDiff, Token } from './diff.ts';

  let { diff }: { diff: SnapshotDiff } = $props();

  const KIND_LABEL = { added: 'Added', removed: 'Removed', changed: 'Changed', moved: 'Moved' };
</script>

{#snippet value(tokens: Token[] | null)}
  {#if tokens === null}
    <span class="diff-empty">Not set</span>
  {:else if tokens.length === 0 || tokens.every((t) => t.text === '')}
    <span class="diff-empty">Empty</span>
  {:else}
    {#each tokens as token, i (i)}
      {#if token.kind === 'removed'}
        <del class="diff-removed">{token.text}</del>
      {:else if token.kind === 'added'}
        <ins class="diff-added">{token.text}</ins>
      {:else}
        {token.text}
      {/if}
    {/each}
  {/if}
{/snippet}

{#if diff.identical}
  <p class="diff-muted" data-testid="compare-identical">
    These revisions are identical. Nothing differs between them.
  </p>
{:else}
  <ol class="diff-groups" data-testid="compare-result">
    {#each diff.groups as group (group.key)}
      <li class="diff-group" data-testid="compare-group" data-kind={group.kind}>
        <h4 class="diff-heading">
          <span class="diff-kind">{KIND_LABEL[group.kind]}</span>
          <span class="diff-title">{group.heading}</span>
        </h4>
        {#each group.notes as note (note)}
          <p class="diff-note">{note}</p>
        {/each}
        {#each group.fields as field, i (i)}
          <div class="diff-field" data-testid="compare-field">
            <p class="diff-label">{field.label}</p>
            <dl class="diff-sides">
              <div class="diff-side" data-side="older">
                <dt>Older</dt>
                <dd data-testid="compare-older">{@render value(field.older)}</dd>
              </div>
              <div class="diff-side" data-side="newer">
                <dt>Newer</dt>
                <dd data-testid="compare-newer">{@render value(field.newer)}</dd>
              </div>
            </dl>
          </div>
        {/each}
      </li>
    {/each}
  </ol>
{/if}

<style>
  .diff-groups {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
    margin: 0;
    padding: 0;
    list-style: none;
  }

  .diff-group {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    padding: var(--space-3);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md);
    background-color: var(--bg-surface);
  }

  .diff-heading {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: var(--space-2);
    margin: 0;
    font-size: 0.9375rem;
    font-weight: 600;
  }

  .diff-kind {
    padding: 0 var(--space-2);
    border: 1px solid var(--border-strong);
    border-radius: var(--radius-sm);
    font-size: 0.75rem;
    font-weight: 600;
    color: var(--ink-secondary);
  }

  .diff-title {
    min-width: 0;
    overflow-wrap: anywhere;
  }

  .diff-note,
  .diff-muted {
    margin: 0;
    font-size: 0.875rem;
    line-height: 1.5;
    color: var(--ink-secondary);
  }

  .diff-field {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
  }

  .diff-label {
    margin: 0;
    font-size: 0.8125rem;
    font-weight: 600;
    color: var(--ink-secondary);
  }

  .diff-sides {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
    margin: 0;
  }

  .diff-side {
    display: grid;
    grid-template-columns: 3.5rem minmax(0, 1fr);
    gap: var(--space-2);
    align-items: baseline;
  }

  .diff-side dt {
    font-size: 0.75rem;
    font-weight: 600;
    color: var(--ink-secondary);
    user-select: none;
  }

  /* Values are plain text nodes the member can select and copy; line breaks they hold are kept. */
  .diff-side dd {
    margin: 0;
    font-size: 0.9375rem;
    line-height: 1.55;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    user-select: text;
  }

  /* Colour is never the only cue: removed text is struck through and added text is underlined. */
  .diff-removed {
    background-color: var(--status-error-bg);
    text-decoration: line-through;
    text-decoration-color: var(--status-error);
  }

  .diff-added {
    background-color: var(--status-ok-bg);
    text-decoration: underline;
    text-decoration-color: var(--status-ok);
    text-decoration-thickness: 2px;
  }

  .diff-empty {
    font-style: italic;
    color: var(--ink-secondary);
  }
</style>
