<script lang="ts">
  import { goto, invalidateAll } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { parseResumeContent } from '#lib/documents/resume-view.ts';
  import { isEmptyProfile } from '#lib/editor/editor-view.ts';
  import AccountLock from '#lib/documents/AccountLock.svelte';
  import ResumeEditor from '#lib/editor/ResumeEditor.svelte';
  import type { PageData } from './$types';

  let { data }: { data: PageData } = $props();

  const copying = $derived(data.copyFrom !== null);
  const source = $derived(data.source);
  const content = $derived(source ? parseResumeContent(source.revision.content) : null);
  const heading = $derived(copying ? 'Copy Resume' : 'New Resume');
  const emptyProfile = $derived(!copying && data.profile !== null && isEmptyProfile(data.profile));
  // Bumped to drop the editor and open a new one on freshly read data.
  let attempt = $state(0);

  let resumeEditor = $state<ReturnType<typeof ResumeEditor> | null>(null);
  // Set when the server refuses the account or session; nothing of the member shows while it is.
  let refused = $derived<'member' | 'session' | null>((void data, null));

  function unlock() {
    resumeEditor?.accountConfirmed();
    refused = null;
  }

  async function reload() {
    await invalidateAll();
    attempt += 1;
  }

  function leave() {
    void goto(
      source
        ? resolve(`/documents/[id]?version=${source.revision.version}`, { id: source.document.id })
        : resolve('/documents')
    );
  }

  // Replaces this address, so Back does not return to a blank form.
  function showCreated(id: string) {
    void goto(resolve('/documents/[id]', { id }), { replace: true });
  }
</script>

<svelte:head><title>{heading} · Chitragupta</title></svelte:head>

<a class="back-link" href={resolve('/documents')}>
  <svg viewBox="0 0 20 20" width="18" height="18" aria-hidden="true" focusable="false">
    <path d="M16 10H4M9 5l-5 5 5 5" />
  </svg>
  Back to Documents
</a>

<header class="page-header">
  <h1>{heading}</h1>
  {#if refused}
    <!-- The source's name is the member's, so it goes too. -->
  {:else if source}
    <p class="lead">
      Starts from revision {source.revision.version} of {content?.title || source.document.title}.
      The original is not changed.
    </p>
  {:else if !copying && data.profile && !emptyProfile}
    <p class="lead">Name the resume and pick what to include from your profile.</p>
  {/if}
</header>

{#if data.notFound}
  <section class="panel" data-testid="document-not-found">
    <h2>Document not found</h2>
    <p class="lead">
      It does not exist, or it belongs to someone else. Go back to Documents to pick another.
    </p>
  </section>
{:else if !data.profile}
  <section class="panel">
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
  </section>
{:else if source && !content}
  <section class="panel">
    <p>This revision uses a newer format than this page can copy. Reload to get the latest page.</p>
  </section>
{:else if emptyProfile}
  <section class="panel empty-profile" data-testid="empty-profile">
    <p>Add your profile details first.</p>
    <p class="lead">
      A resume is built from your profile, and yours has no name, headline or entries yet.
    </p>
    <a class="button button--primary" href={resolve('/profile')}>Open Profile</a>
  </section>
{:else}
  {#if refused}
    <section class="panel">
      <AccountLock
        kind={refused}
        memberId={data.memberId}
        holding
        onconfirmed={unlock}
        ondiscard={resumeEditor?.canDiscard() ? () => resumeEditor?.discard() : undefined}
      />
    </section>
  {/if}
  <div hidden={refused !== null}>
    {#key `${data.memberId}:${source?.revision.id}:${attempt}`}
      <ResumeEditor
        bind:this={resumeEditor}
        view={source}
        copy={copying}
        profile={data.profile}
        memberId={data.memberId}
        onCreated={showCreated}
        onReload={reload}
        onClose={leave}
        onRefused={(kind) => (refused = kind)}
      />
    {/key}
  </div>
{/if}

<style>
  .back-link {
    display: inline-flex;
    align-items: center;
    gap: var(--space-2);
    min-height: 44px;
    margin-bottom: var(--space-2);
    font-size: 0.875rem;
    font-weight: 600;
    text-decoration: none;
  }

  .back-link svg {
    fill: none;
    stroke: currentColor;
    stroke-width: 1.75;
    stroke-linecap: round;
    stroke-linejoin: round;
  }

  .empty-profile {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: var(--space-2);
  }
</style>
