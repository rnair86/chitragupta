<script lang="ts">
  import type { Direction } from './reorder.ts';

  let {
    rowId,
    label,
    canMoveUp,
    canMoveDown,
    saving,
    onMove,
    menu = false
  }: {
    rowId: string;
    label: string;
    canMoveUp: boolean;
    canMoveDown: boolean;
    saving: boolean;
    onMove: (direction: Direction) => void;
    // Inside a section's menu the actions read as text instead of arrows.
    menu?: boolean;
  } = $props();
</script>

<div class={menu ? 'reorder-menu' : 'reorder-buttons'}>
  <!-- aria-disabled while saving, so the pressed button keeps focus until the row has moved. -->
  <button
    type="button"
    class={menu ? 'button' : 'button reorder-button'}
    id={`move-up-${rowId}`}
    onclick={() => onMove('up')}
    disabled={!canMoveUp}
    aria-disabled={saving || !canMoveUp}
    aria-label={`Move ${label} up`}
  >
    {#if menu}
      Move up
    {:else}
      <svg viewBox="0 0 20 20" aria-hidden="true" focusable="false">
        <path d="M10 15.5v-11M5.5 9 10 4.5 14.5 9" />
      </svg>
    {/if}
  </button>
  <button
    type="button"
    class={menu ? 'button' : 'button reorder-button'}
    id={`move-down-${rowId}`}
    onclick={() => onMove('down')}
    disabled={!canMoveDown}
    aria-disabled={saving || !canMoveDown}
    aria-label={`Move ${label} down`}
  >
    {#if menu}
      Move down
    {:else}
      <svg viewBox="0 0 20 20" aria-hidden="true" focusable="false">
        <path d="M10 4.5v11M5.5 11l4.5 4.5 4.5-4.5" />
      </svg>
    {/if}
  </button>
</div>

<style>
  .reorder-menu {
    display: contents;
  }

  .reorder-buttons {
    display: flex;
    gap: var(--space-1);
  }

  .reorder-button {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    min-inline-size: 44px;
    min-block-size: 44px;
    padding: 0;
    border-color: transparent;
    background-color: transparent;
    color: var(--ink-secondary);
  }

  .reorder-button:hover:not(:disabled) {
    border-color: transparent;
    background-color: var(--bg-subtle);
    color: var(--ink-primary);
  }

  svg {
    inline-size: 16px;
    block-size: 16px;
    fill: none;
    stroke: currentColor;
    stroke-width: 1.6;
    stroke-linecap: round;
    stroke-linejoin: round;
  }
</style>
