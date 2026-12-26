<script lang="ts">
  import { tick } from 'svelte';
  import '../profile/confirm-dialog.css';
  import type { Unit } from './draft-state.ts';
  import type { Drop, ReviewRow } from './profile-changes.ts';

  let {
    changes,
    conflicts,
    drops,
    onTake,
    onDrop
  }: {
    // What the profile has that this resume does not, with the units that can be taken.
    changes: ReviewRow[];
    // What a refused save reported, shown until the next save.
    conflicts: ReviewRow[];
    onTake: (units: Unit[]) => void;
    // Highlights deleted while a save was out, which block saving until dropped.
    drops: Drop[];
    onDrop: () => void;
  } = $props();

  // Keeps the panel, and the focus on it, once the last change is taken.
  let took = $state(false);
  let confirming = $state.raw<{ units: Unit[]; rows: ReviewRow[] } | null>(null);
  let summary = $state<HTMLElement | null>(null);
  let dialog = $state<HTMLDialogElement | null>(null);
  let safeButton = $state<HTMLButtonElement | null>(null);
  // The button that asked, to return to on Cancel.
  let asked: HTMLElement | null = null;

  const takeable = $derived(changes.filter((c) => c.take !== null));
  const count = $derived(changes.length === 1 ? '1 change' : `${changes.length} changes`);

  async function apply(units: Unit[]) {
    took = true;
    onTake(units);
    await tick();
    summary?.focus();
  }

  async function drop() {
    took = true;
    onDrop();
    await tick();
    summary?.focus();
  }

  async function ask(event: Event, rows: ReviewRow[]) {
    const units = rows.flatMap((r) => r.take ?? []);
    const losing = rows.filter((r) => r.dropped.length > 0);
    if (losing.length === 0) return void apply(units);
    asked = event.currentTarget as HTMLElement;
    confirming = { units, rows: losing };
    await tick();
    dialog?.showModal();
    safeButton?.focus();
  }

  function onClose() {
    confirming = null;
    asked?.focus();
  }

  function confirm() {
    const { units } = confirming!;
    asked = null;
    dialog?.close();
    void apply(units);
  }
</script>

{#snippet rowBody(row: ReviewRow)}
  {#if row.removed}<p>
      <span class="status-badge status-badge--degraded">Removed from profile</span>
    </p>
  {/if}
  {#each row.lines as line, i (i)}
    <dl class="line">
      <dt>{line.label}</dt>
      <dd><span class="side">Before</span> {line.before || 'Empty'}</dd>
      <dd><span class="side">Now</span> {line.after || 'Empty'}</dd>
      {#if line.kept}<dd class="field-hint">Your wording stays on the resume.</dd>{/if}
    </dl>
  {/each}
  {#if row.notInResume.length > 0}
    <div>
      <p class="field-hint">Highlights not in this resume</p>
      <ul class="texts">
        {#each row.notInResume as text, i (i)}<li>{text}</li>{/each}
      </ul>
    </div>
  {/if}
  {#if row.dropped.length > 0}
    <div>
      <p class="field-hint">Deleted from your profile, so taking this change drops</p>
      <ul class="texts">
        {#each row.dropped as highlight, i (i)}<li>{highlight.text}</li>{/each}
      </ul>
    </div>
  {/if}
{/snippet}

{#if changes.length > 0 || conflicts.length > 0 || drops.length > 0 || took}
  <section class="panel review" aria-label="Profile changes" data-testid="profile-changes">
    {#if drops.length > 0}
      <div class="row drops" data-testid="profile-drops">
        <h2>Deleted while you were saving</h2>
        <p>
          These highlights are no longer in your profile. Nothing has been removed from this draft.
          Drop them to save, or uncheck their entry.
        </p>
        <ul class="texts">
          {#each drops as highlight (highlight.highlightId)}
            <li>{highlight.label}: {highlight.text}{highlight.edited ? ' (your wording)' : ''}</li>
          {/each}
        </ul>
        <button type="button" class="button button--danger-solid" onclick={drop}>
          Drop Highlights
        </button>
      </div>
    {/if}
    {#if conflicts.length > 0}
      <h2>Changed since you loaded it</h2>
      <ul class="rows" data-testid="profile-conflicts">
        {#each conflicts as row (row.key)}
          <li class="row">
            <h3>{row.label}</h3>
            {@render rowBody(row)}
          </li>
        {/each}
      </ul>
    {/if}
    <details open>
      <summary bind:this={summary}>
        <h2>Profile changes</h2>
        <span class="field-hint">{changes.length > 0 ? count : 'Nothing left to take'}</span>
      </summary>
      {#if takeable.length > 1}
        <button type="button" class="button all" onclick={(event) => void ask(event, takeable)}>
          Take All Changes
        </button>
      {/if}
      <ul class="rows">
        {#each changes as row (row.key)}
          <li class="row" data-testid="profile-change">
            <div class="head">
              <h3>{row.label}</h3>
              {#if row.take}
                <button
                  type="button"
                  class="button"
                  aria-label="Take change to {row.label}"
                  onclick={(event) => void ask(event, [row])}
                >
                  Take Change
                </button>
              {/if}
            </div>
            {@render rowBody(row)}
          </li>
        {/each}
      </ul>
    </details>
  </section>
{/if}

{#if confirming}
  <dialog
    class="confirm-dialog profile-confirm"
    bind:this={dialog}
    aria-labelledby="drop-title"
    aria-describedby="drop-body"
    onclose={onClose}
    data-testid="drop-highlights-dialog"
  >
    <h2 id="drop-title" class="confirm-title">Drop deleted highlights?</h2>
    <div id="drop-body" class="confirm-body">
      <p>
        These highlights are no longer in your profile. Taking the change removes them from this
        resume, with any wording you changed.
      </p>
      {#each confirming.rows as row (row.key)}
        <p><strong>{row.label}</strong></p>
        <ul class="texts">
          {#each row.dropped as highlight, i (i)}
            <li>{highlight.text}{highlight.edited ? ' (your wording)' : ''}</li>
          {/each}
        </ul>
      {/each}
    </div>
    <form method="dialog" class="confirm-actions">
      <button class="button button--quiet" bind:this={safeButton}>Cancel</button>
      <button type="button" class="button button--danger-solid" onclick={confirm}>
        Drop And Take
      </button>
    </form>
  </dialog>
{/if}

<style>
  .review {
    overflow-wrap: anywhere;
    background-color: var(--accent-soft);
  }

  h2 {
    font-size: 1.125rem;
    font-weight: 600;
  }

  h3 {
    min-width: 0;
    font-size: 0.875rem;
    font-weight: 600;
  }

  summary {
    min-height: 44px;
    padding-block: var(--space-2);
    cursor: pointer;
  }

  summary h2 {
    display: inline;
  }

  summary .field-hint {
    margin-left: var(--space-2);
    color: inherit;
  }

  .drops {
    align-items: flex-start;
    margin-bottom: var(--space-3);
    border-color: var(--status-degraded-border);
  }

  .drops .button--danger-solid {
    border-color: var(--status-error);
    background-color: var(--status-error);
    color: var(--bg-surface);
  }

  .all {
    margin-block: var(--space-2);
  }

  .rows,
  .texts {
    margin: 0;
    padding: 0;
  }

  .rows {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    margin-top: var(--space-2);
    list-style: none;
  }

  .texts {
    padding-left: var(--space-4);
  }

  .row {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    padding: var(--space-3) var(--space-4);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md);
    background-color: var(--bg-surface);
    font-size: 0.875rem;
  }

  .head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
  }

  .line {
    margin: 0;
  }

  .line dt {
    font-weight: 500;
  }

  .line dd {
    margin: 0;
    white-space: pre-wrap;
  }

  .side {
    color: var(--ink-secondary);
    font-weight: 500;
  }
</style>
