<script lang="ts">
  import { invalidateAll } from '$app/navigation';
  import type { PageData } from './$types';

  let { data }: { data: PageData } = $props();
  let refreshing = $state(false);

  let statusClass = $derived.by(() => {
    if (refreshing) return 'status-badge status-badge--loading';
    if (data.error) return 'status-badge status-badge--error';
    if (data.ready?.status === 'ok') return 'status-badge status-badge--ok';
    return 'status-badge status-badge--degraded';
  });

  let statusLabel = $derived.by(() => {
    if (refreshing) return 'Checking';
    if (data.error) return 'Unavailable';
    if (data.ready?.status === 'ok') return 'Ready';
    return data.ready?.status ?? 'Unknown';
  });

  async function checkAgain() {
    refreshing = true;
    try {
      await invalidateAll();
    } finally {
      refreshing = false;
    }
  }
</script>

<section class="page-header" aria-labelledby="app-heading">
  <h1 id="app-heading">Career profile &amp; tailored documents</h1>
  <p class="lead">
    Chitragupta stores your career history and renders tailored resumes and cover letters locally.
    Sign-in and profile views arrive in the next phases.
  </p>
</section>

<section class="panel" aria-labelledby="instance-heading">
  <div class="panel-header">
    <h2 id="instance-heading">Instance status</h2>
    <span class={statusClass} role="status" data-testid="server-status">{statusLabel}</span>
  </div>

  {#if data.error}
    <div class="error-box" role="alert">
      <p>{data.error}</p>
      <button type="button" class="button" onclick={checkAgain} disabled={refreshing}>
        Check again
      </button>
    </div>
  {:else}
    <dl class="meta-list">
      <dt>Server readiness</dt>
      <dd>
        {#if refreshing}
          <span class="skeleton-line" aria-label="Loading server readiness"></span>
        {:else}
          {data.ready?.status}
        {/if}
      </dd>

      <dt>Build version</dt>
      <dd>
        {#if refreshing}
          <span class="skeleton-line" aria-label="Loading build version"></span>
        {:else}
          <span class="code-value" data-testid="build-version">{data.ready?.buildVersion}</span>
        {/if}
      </dd>
    </dl>
  {/if}
</section>
