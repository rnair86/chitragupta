<script lang="ts">
  let {
    current,
    latest,
    name,
    onCompare
  }: {
    current: number;
    latest: number;
    name: string;
    onCompare: () => void;
  } = $props();
</script>

<section
  class="update-banner"
  aria-labelledby="template-update-heading"
  data-testid="template-update-banner"
>
  <div class="update-banner-text">
    <h2 id="template-update-heading">Update available</h2>
    <p>
      Template {name} v{latest} is available. This resume stays on v{current} unless you update it and
      save.
    </p>
  </div>
  <button type="button" class="button" data-testid="compare-template-update" onclick={onCompare}>
    Compare Update
  </button>
</section>

<style>
  .update-banner {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-3);
    padding: var(--space-3) var(--space-4);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md);
    background-color: var(--accent-soft);
  }

  .update-banner-text {
    flex: 1 1 16rem;
    min-width: 0;
  }

  .update-banner h2 {
    margin: 0 0 var(--space-1);
    font-size: 0.9375rem;
    font-weight: 600;
  }

  .update-banner p {
    margin: 0;
    max-width: none;
    font-size: 0.875rem;
    color: var(--ink-primary);
  }

  .update-banner .button {
    flex: 0 0 auto;
  }

  @media (max-width: 600px) {
    .update-banner {
      flex-direction: column;
      align-items: stretch;
    }

    .update-banner .button {
      width: 100%;
    }
  }
</style>
