<script lang="ts">
  interface Props {
    id: string;
    label: string;
    value: string;
    rows?: number;
    buttonLabel?: string;
    hint?: string;
    primaryAction?: boolean;
    testId?: string;
  }

  let {
    id,
    label,
    value,
    rows = 2,
    buttonLabel = 'Select Value',
    hint = 'Select the text, then copy with Ctrl+C, Cmd+C, or Copy from your touch menu.',
    primaryAction = false,
    testId
  }: Props = $props();

  let textareaEl = $state<HTMLTextAreaElement | null>(null);
  let selectedNotice = $state(false);

  export function selectAll() {
    if (!textareaEl) return;
    textareaEl.focus();
    textareaEl.select();
    textareaEl.setSelectionRange(0, textareaEl.value.length);
    selectedNotice = true;
  }

  export function clear() {
    if (textareaEl) {
      textareaEl.value = '';
    }
    selectedNotice = false;
  }
</script>

<div class="copy-field" data-testid={testId}>
  <label class="field-label copy-label" for={id}>{label}</label>
  <div class="copy-row" class:copy-row--stacked={rows > 2}>
    <textarea
      {id}
      class="secret-field copy-textarea"
      {rows}
      readonly
      spellcheck="false"
      autocapitalize="none"
      autocorrect="off"
      aria-describedby="{id}-hint"
      bind:this={textareaEl}
      onfocus={selectAll}
      onclick={selectAll}
      {value}></textarea>
    <button
      type="button"
      class="button copy-btn"
      class:button--primary={primaryAction}
      onclick={selectAll}
    >
      <svg
        width="18"
        height="18"
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        stroke-width="1.75"
        stroke-linecap="round"
        stroke-linejoin="round"
        aria-hidden="true"
      >
        <rect x="9" y="9" width="13" height="13" rx="2" />
        <path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1" />
      </svg>
      <span>{buttonLabel}</span>
    </button>
  </div>
  <p id="{id}-hint" class="copy-hint" aria-live="polite">
    {#if selectedNotice}
      Selected. Now press Ctrl+C, Cmd+C, or choose Copy from the touch menu.
    {:else}
      {hint}
    {/if}
  </p>
</div>

<style>
  .copy-field {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }

  .copy-label {
    color: var(--ink-primary);
  }

  .copy-row {
    display: flex;
    align-items: stretch;
    gap: var(--space-3);
  }

  .copy-row--stacked {
    flex-direction: column;
  }

  .copy-textarea {
    flex: 1 1 auto;
    min-width: 0;
    min-height: 44px;
    field-sizing: content;
    font-size: max(1rem, 0.875rem);
    word-break: break-all;
    resize: vertical;
  }

  .copy-row--stacked .copy-textarea {
    word-break: normal;
    white-space: pre;
    overflow-x: auto;
  }

  .copy-btn {
    flex: 0 0 auto;
    gap: var(--space-2);
    align-self: flex-start;
  }

  .copy-hint {
    font-size: 0.8125rem;
    color: var(--ink-secondary);
  }

  @media (max-width: 600px) {
    .copy-row {
      flex-direction: column;
    }

    .copy-row:not(.copy-row--stacked) .copy-textarea {
      min-height: 4.5rem;
    }

    .copy-btn {
      width: 100%;
    }
  }
</style>
