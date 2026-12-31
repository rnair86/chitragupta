<script lang="ts">
  import { goto, invalidateAll } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { leaveRefused } from '#lib/api/refused.svelte.ts';
  import { parseResumeContent } from '#lib/documents/resume-view.ts';
  import { isEmptyProfile } from '#lib/editor/editor-view.ts';
  import {
    browserStorage,
    discardDraft,
    scanDrafts,
    unconfirmedDraft,
    type DraftRecord
  } from '#lib/drafts/storage.ts';
  import DraftRecoveryPicker from '#lib/editor/DraftRecoveryPicker.svelte';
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

  const context = $derived({ storage: browserStorage(), userId: data.memberId });

  // The member's drafts of new and copied resumes. The one the editor resumes by itself, and
  // other copies of that request, are left out.
  function recoverable(): DraftRecord[] {
    if (!data.profile || data.memberConflict) return [];
    const sourceDocumentId = data.source?.document.id ?? null;
    const resumed = unconfirmedDraft(
      context,
      sourceDocumentId,
      data.source?.revision.version ?? null
    )?.pending_request?.body.request_key;
    return [
      ...scanDrafts(context, { operation: 'create' }),
      ...scanDrafts(context, {
        operation: 'copy',
        ...(sourceDocumentId && { sourceDocumentId })
      })
    ]
      .filter((d) => resumed === undefined || d.pending_request?.body.request_key !== resumed)
      .sort((a, b) => b.updated_at.localeCompare(a.updated_at));
  }

  let drafts = $derived(recoverable());
  // The draft picked in the recovery picker. It may name another resume to copy, or none.
  let chosen = $state.raw<DraftRecord | null>(null);
  const draftId = $derived(
    chosen &&
      chosen.user_id === data.memberId &&
      chosen.source_document_id === (data.source?.document.id ?? null) &&
      chosen.base_version === (data.source?.revision.version ?? null)
      ? chosen.draft_id
      : undefined
  );
  let resumeEditor = $state<ReturnType<typeof ResumeEditor> | null>(null);

  let problem = $state<string | null>(null);

  async function open(draft: DraftRecord) {
    // What storage refused exists only in the editor this would replace.
    if (
      resumeEditor?.hasUnsavedEdits(true) &&
      !window.confirm('Open this draft and lose the edits shown here?')
    ) {
      return;
    }
    chosen = draft;
    const { source_document_id: id, base_version: version } = draft;
    if (draftId) return;
    await goto(
      id === null
        ? resolve('/documents/new')
        : resolve(`/documents/new?copyFrom=${id}&version=${version}`)
    );
    // The page held the member's work, so a refusal takes it all down, not just this read.
    if (data.refused) leaveRefused();
  }

  function discard(draft: DraftRecord) {
    problem = discardDraft(context, draft)
      ? null
      : 'This draft changed in another tab, so it was kept.';
    drafts = recoverable();
  }

  async function reload() {
    chosen = null;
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
  {#if source}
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
  {#if !draftId}
    <DraftRecoveryPicker
      {drafts}
      memberId={data.memberId}
      {problem}
      onOpen={(draft) => void open(draft)}
      onDiscard={discard}
    />
  {/if}
  {#key `${data.memberId}:${source?.revision.id}:${attempt}:${draftId}`}
    <ResumeEditor
      bind:this={resumeEditor}
      {draftId}
      view={source}
      copy={copying}
      profile={data.profile}
      fonts={data.fonts}
      memberId={data.memberId}
      onCreated={showCreated}
      onReload={reload}
      onClose={leave}
    />
  {/key}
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
