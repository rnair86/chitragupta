<script lang="ts">
  import '../ui/notice.css';
  import Notice from '../ui/Notice.svelte';
  import type { PreviewBlock, PreviewProblem } from './preview-controller.svelte.ts';

  let {
    pages,
    problem,
    blocked,
    loading,
    onRetry
  }: {
    // Blob URLs, one per page. SVG is only ever shown through <img>.
    pages: string[];
    problem: PreviewProblem | null;
    blocked: PreviewBlock | null;
    loading: boolean;
    onRetry: () => void;
  } = $props();
</script>

<!-- Focusable so a keyboard can scroll it when the pages are taller than the screen. -->
<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
<section class="preview" aria-labelledby="preview-heading" aria-busy={loading} tabindex="0">
  <header class="preview-head">
    <h2 id="preview-heading">Preview</h2>
    <p class="field-hint" data-testid="preview-count">
      {#if pages.length}
        {pages.length === 1 ? '1 page' : `${pages.length} pages`}{loading ? ' · Updating…' : ''}
      {/if}
    </p>
  </header>

  {#if blocked === 'untitled'}
    <p class="preview-note" role="status">Enter a title to preview.</p>
  {:else if blocked === 'missing'}
    <p class="preview-note" role="status">
      Some selected items are no longer in your profile. Review the profile changes to preview.
    </p>
  {:else if problem}
    <Notice
      kind="warning"
      testId="preview-notice"
      title={pages.length ? 'Preview is out of date' : 'Preview unavailable'}
      body={problem.body}
      actionLabel="Retry Preview"
      onAction={onRetry}
      actionDisabled={loading}
    >
      {#if problem.items}
        <ul class="changed">
          <!-- Keyed by place: two entries can share a name. -->
          {#each problem.items as item, i (i)}<li>{item}</li>{/each}
        </ul>
      {/if}
    </Notice>
  {:else if loading && !pages.length}
    <p class="preview-note" role="status">Preparing preview…</p>
  {/if}

  {#each pages as url, i (url)}
    <div class="paper">
      <img src={url} alt="Page {i + 1} of {pages.length}" />
    </div>
  {/each}
</section>

<style>
  .preview {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
  }

  .preview-head {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: var(--space-2);
  }

  .preview-head h2 {
    font-size: 1.125rem;
  }

  .preview-note {
    color: var(--ink-secondary);
    font-size: 0.875rem;
  }

  .changed {
    margin: 0;
    padding-left: var(--space-4);
  }

  /* Paper stays white in both themes; the document's own colours are drawn on it. */
  .paper {
    background-color: var(--paper);
    box-shadow: var(--shadow-card);
    border: 1px solid var(--border-subtle);
  }

  .paper img {
    display: block;
    width: 100%;
    height: auto;
  }
</style>
