<script lang="ts">
  // The shared banner of docs/DESIGN.md (Notice): icon, title, body and an optional action.
  let {
    kind,
    testId,
    title,
    body,
    actionLabel,
    onAction,
    actionDisabled = false,
    secondaryLabel,
    onSecondary
  }: {
    kind: 'warning' | 'error';
    testId: string;
    title: string;
    body: string;
    actionLabel?: string;
    onAction?: () => void;
    actionDisabled?: boolean;
    secondaryLabel?: string;
    onSecondary?: () => void;
  } = $props();
</script>

<div class={`notice notice--${kind}`} role="alert" data-testid={testId}>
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
  <div class="notice-body">
    <p class="notice-title">{title}</p>
    <p>{body}</p>
  </div>
  {#if actionLabel && onAction}
    <button type="button" class="button notice-action" onclick={onAction} disabled={actionDisabled}>
      {actionLabel}
    </button>
  {/if}
  {#if secondaryLabel && onSecondary}
    <button type="button" class="button notice-action" onclick={onSecondary}>
      {secondaryLabel}
    </button>
  {/if}
</div>
