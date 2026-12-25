<script lang="ts">
  import { invalidateAll } from '$app/navigation';
  import { resolve } from '$app/paths';
  import type { PageData } from './$types';

  let { data }: { data: PageData } = $props();

  const dateFormat = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium' });
</script>

<svelte:head><title>Documents · Chitragupta</title></svelte:head>

{#snippet newResume()}
  <!-- No preload: it would read the profile before the click, maybe as another account. -->
  <a
    class="button button--primary"
    data-sveltekit-preload-data="false"
    href={resolve('/documents/new')}
  >
    New Resume
  </a>
{/snippet}

<header class="page-header">
  <div class="header-main">
    <div>
      <h1 id="documents-heading">Documents</h1>
      <p class="lead">
        Resumes saved by you or your agents. Each one keeps the text it was saved with.
      </p>
    </div>
    {#if !data.error && data.documents.length > 0}
      {@render newResume()}
    {/if}
  </div>
</header>

<section class="panel" aria-labelledby="documents-heading">
  {#if data.error}
    <div class="error-box" role="alert">
      <p>{data.error}</p>
      {#if data.memberConflict}
        <button type="button" class="button" onclick={() => window.location.reload()}>
          Reload
        </button>
      {:else}
        <button type="button" class="button" onclick={() => invalidateAll()}>Try Again</button>
      {/if}
    </div>
  {:else if data.documents.length === 0}
    <div class="empty" data-testid="documents-empty">
      <p>No saved resumes yet.</p>
      <p class="lead">
        Start one from your profile, or connect an agent with an API token and ask it to tailor a
        resume.
      </p>
      <div class="empty-actions">
        {@render newResume()}
        <a class="button" href={resolve('/tokens')}>Open API Tokens</a>
      </div>
    </div>
  {:else}
    <ul class="document-list">
      {#each data.documents as document (document.id)}
        {@const target = [document.role, document.company].filter(Boolean).join(' · ')}
        <li>
          <a class="document-row" href={resolve('/documents/[id]', { id: document.id })}>
            <span class="document-main">
              <span class="document-title">{document.title}</span>
              {#if target}<span class="document-target">{target}</span>{/if}
            </span>
            <span class="document-meta">
              <span>Revision {document.version}</span>
              <time datetime={document.updated_at}>
                {dateFormat.format(new Date(document.updated_at))}
              </time>
            </span>
          </a>
        </li>
      {/each}
    </ul>
  {/if}
</section>

<style>
  .empty {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }

  .header-main {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-3);
  }

  .empty-actions {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }

  .document-list {
    list-style: none;
    margin: 0;
    padding: 0;
  }

  .document-list li + li {
    border-top: 1px solid var(--header-border);
  }

  .document-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2) var(--space-6);
    min-height: 44px;
    padding: var(--space-3) var(--space-2);
    border-radius: var(--radius-md);
    color: var(--ink-primary);
    text-decoration: none;
    transition: background-color 120ms ease-out;
  }

  .document-row:hover {
    background-color: var(--bg-subtle);
    color: var(--ink-primary);
  }

  .document-main {
    display: flex;
    flex-direction: column;
    min-width: 0;
    overflow-wrap: anywhere;
  }

  .document-title {
    font-weight: 600;
    color: var(--accent);
  }

  .document-target {
    font-size: 0.875rem;
    color: var(--ink-secondary);
  }

  .document-meta {
    display: flex;
    gap: var(--space-4);
    font-family: var(--font-mono);
    font-size: 0.75rem;
    font-variant-numeric: tabular-nums;
    color: var(--ink-secondary);
  }
</style>
