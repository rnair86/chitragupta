<script lang="ts">
  import { beforeNavigate, goto, invalidateAll, refreshAll } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { page } from '$app/state';
  import ResumeEditor from '#lib/editor/ResumeEditor.svelte';
  import {
    formatTime,
    parseResumeContent,
    savedBy,
    type CustomValue,
    type ViewLink
  } from '#lib/documents/resume-view.ts';
  import DocumentHistoryPanel from '#lib/documents/DocumentHistoryPanel.svelte';
  import Notice from '#lib/ui/Notice.svelte';
  import {
    MEMBER_CONFLICT_NOTICE,
    createApiClient,
    isPasswordChangeGate,
    type DocumentView,
    type ProfileData
  } from '#lib/api/client.ts';
  import { formatExportError } from '#lib/documents/export.ts';
  import type { PageData } from './$types';

  let { data }: { data: PageData } = $props();

  const view = $derived(data.view);
  const resume = $derived(view ? parseResumeContent(view.revision.content) : null);
  const title = $derived(resume?.title || view?.document.title || 'Document');
  const target = $derived(resume ? [resume.role, resume.company].filter(Boolean).join(' · ') : '');
  const latest = $derived(view?.document.version ?? 0);
  const canEdit = $derived(resume !== null && view?.revision.version === latest);

  type Editing = {
    documentId: string;
    memberId: string;
    view: DocumentView;
    profile: ProfileData;
  };
  // Held apart from the page data, so a later load cannot replace edits in progress.
  let editing = $state.raw<Editing | null>(null);
  let editorOpen = $state(false);
  // Another document, another member or a refused account check drops the editor and its data.
  const editor = $derived(
    editing &&
      !data.memberConflict &&
      editing.memberId === data.memberId &&
      editing.documentId === page.params.id
      ? editing
      : null
  );
  const showEditor = $derived(editor !== null && editorOpen);

  // Set when the history panel is refused; the next load of the page clears it. `unstored` edits
  // would not survive the Reload, so the editor that holds them stays within reach.
  let refused = $derived<{ kind: 'member' | 'session'; unstored: boolean } | null>(
    (void data, null)
  );

  function openEditor() {
    if (!editor) {
      if (!view || !data.profile) return;
      editing = {
        documentId: view.document.id,
        memberId: data.memberId,
        view,
        profile: data.profile
      };
    }
    editorOpen = true;
  }

  function closeEditor(keep: boolean) {
    editorOpen = false;
    if (!keep) editing = null;
  }

  let resumeEditor = $state<ReturnType<typeof ResumeEditor> | null>(null);
  // The editor stays mounted while closed, so it answers for both.
  const unsavedEdits = (inMemory = false) =>
    editor !== null && (resumeEditor?.hasUnsavedEdits(inMemory) ?? false);

  let navigations = 0;
  beforeNavigate((navigation) => {
    // Another revision of this document keeps the editor.
    const to = navigation.to;
    const stays = to?.route.id === '/documents/[id]' && to.params?.id === page.params.id;
    // Sign in and a required password change must not stop for drafts that are stored.
    const forced = to?.route.id === '/login' || to?.route.id === '/change-password';
    // An ended session redirects to sign in from inside a load, where nothing can stop it, so
    // edits that exist only here are asked about before any load, another revision's included.
    // The same goes for the Reload of a refused page.
    if (unsavedEdits(stays || forced || refused !== null)) {
      const question = stays
        ? 'Your edits are only in this tab and are lost if your session has ended. Continue?'
        : 'Leave and lose your unsaved edits?';
      // Leaving the app gets the browser's own prompt, which cancel() asks for.
      if (navigation.willUnload || !window.confirm(question)) {
        navigation.cancel();
        return;
      }
    }
    navigations += 1;
  });

  // An address chosen since the save was asked for is the member's, and is left alone.
  function onSave() {
    const asked = navigations;
    return () => void (navigations === asked ? showSaved() : refreshAll());
  }

  // A version address would now name an older revision than the one just saved.
  async function showSaved() {
    if (!page.url.searchParams.has('version')) return refreshAll();
    await goto(resolve('/documents/[id]', { id: page.params.id! }), {
      refreshAll: true,
      replace: true,
      reset: false
    });
  }

  async function reloadDocument() {
    closeEditor(false);
    await goto(resolve('/documents/[id]', { id: page.params.id! }), { refreshAll: true });
  }

  let exporting = $state(false);
  let exportError = $state<string | null>(null);
  // Bumped whenever the page shows another revision or is left, so a late reply is ignored.
  let attempt = 0;

  $effect(() => {
    void view?.revision.id;
    exporting = false;
    exportError = null;
    return () => {
      attempt += 1;
    };
  });

  // The flag is set before the first await, so a second click in the same tick sends nothing.
  async function downloadPdf() {
    if (exporting || !view) return;
    const mine = ++attempt;
    exporting = true;
    exportError = null;
    const client = createApiClient(undefined, data.memberId);
    try {
      const {
        data: link,
        error,
        response
      } = await client.POST('/api/v1/documents/{document_id}/export', {
        params: { path: { document_id: view.document.id } },
        body: { version: view.revision.version }
      });
      if (mine !== attempt) return;
      if (isPasswordChangeGate(response.status, error)) {
        await goto(resolve('/change-password'));
        return;
      }
      if (!response.ok || !link) {
        exportError = formatExportError(response.status, error);
        return;
      }
      if (!unsavedEdits()) {
        window.location.assign(link.download_url);
        return;
      }
      // Opening the PDF here would leave the page, so it is saved as a file instead.
      const file = document.createElement('a');
      file.href = link.download_url;
      file.download = '';
      file.click();
    } catch {
      if (mine === attempt) {
        exportError = 'Could not reach the server. Verify the service is running and try again.';
      }
    } finally {
      if (mine === attempt) exporting = false;
    }
  }
</script>

<svelte:head><title>{refused ? 'Document' : title} · Chitragupta</title></svelte:head>

{#snippet linkValue(link: ViewLink)}
  {#if link.href}
    <a class="contact-link" href={link.href} rel="external noopener noreferrer" target="_blank">
      {link.label}
    </a>
  {:else}
    <span>{link.label === link.url ? link.url : `${link.label}: ${link.url}`}</span>
  {/if}
{/snippet}

{#snippet customList(values: CustomValue[])}
  {#if values.length}
    <dl class="custom-list">
      {#each values as item (item.key)}
        <dt>{item.key}</dt>
        <dd>{item.value}</dd>
      {/each}
    </dl>
  {/if}
{/snippet}

<a class="back-link" href={resolve('/documents')}>
  <svg viewBox="0 0 20 20" width="18" height="18" aria-hidden="true" focusable="false">
    <path d="M16 10H4M9 5l-5 5 5 5" />
  </svg>
  Back to Documents
</a>

{#if data.notFound}
  <section class="panel" data-testid="document-not-found">
    <h1>Document not found</h1>
    <p class="lead">
      It does not exist, or it belongs to someone else. Go back to Documents to pick another.
    </p>
  </section>
{:else if refused}
  <section class="panel">
    <h1>Document</h1>
    <Notice
      kind="warning"
      testId="document-refused"
      title={refused.kind === 'member' ? 'Account not confirmed' : 'Signed out'}
      body={refused.kind === 'member'
        ? MEMBER_CONFLICT_NOTICE
        : 'Your session has ended. Reload to sign in again.'}
      actionLabel="Reload"
      onAction={() => window.location.reload()}
    />
    {#if refused.unstored && !showEditor}
      <button type="button" class="button recover" onclick={openEditor}>Continue Editing</button>
    {/if}
  </section>
{:else if !view && !editor}
  <section class="panel">
    <h1>Document</h1>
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
{:else if view}
  <header class="page-header">
    <div class="header-main">
      <div class="header-text">
        <h1>{title}</h1>
        {#if target}<p class="lead">{target}</p>{/if}
        <p class="provenance" data-testid="document-provenance">
          <span>{savedBy(view.revision)}</span>
          <span>Revision {view.revision.version}</span>
          <span>Template: {view.document.template.name} v{view.revision.template.version}</span>
          <time datetime={view.revision.created_at}>{formatTime(view.revision.created_at)}</time>
        </p>
      </div>
      {#if !showEditor && (editor || (canEdit && data.profile))}
        <button type="button" class="button edit" data-testid="edit-resume" onclick={openEditor}>
          {editor ? 'Continue Editing' : 'Edit Resume'}
        </button>
      {/if}
      {#if resume && !showEditor}
        <a
          class="button edit"
          data-testid="copy-resume"
          data-sveltekit-preload-data="false"
          href="{resolve('/documents/new')}?copyFrom={view.document.id}&version={view.revision
            .version}"
        >
          Copy Resume
        </a>
      {/if}
      <button
        type="button"
        class="button button--primary download"
        data-testid="download-pdf"
        disabled={exporting}
        aria-busy={exporting}
        onclick={downloadPdf}
      >
        {exporting ? 'Preparing PDF…' : 'Download PDF'}
      </button>
    </div>
    {#if canEdit && !data.profile && !editor}
      <p class="field-hint">Editing is unavailable because your profile could not be loaded.</p>
    {/if}
    {#if exportError}
      <div class="error-box export-error" role="alert" data-testid="export-error">
        <svg class="export-error-icon" viewBox="0 0 20 20" aria-hidden="true" focusable="false">
          <circle cx="10" cy="10" r="7.25" />
          <path d="M10 6.5v4" />
          <path d="M10 13.25v.01" />
        </svg>
        <div class="export-error-text">
          <p class="export-error-title">PDF download failed</p>
          <p data-testid="export-error-message">{exportError}</p>
          {#if exportError === MEMBER_CONFLICT_NOTICE}
            <button type="button" class="button" onclick={() => window.location.reload()}>
              Reload
            </button>
          {/if}
        </div>
      </div>
    {/if}
  </header>

  {#if view.revision.version !== latest}
    <p class="older-note" role="status" data-testid="older-revision">
      You are viewing revision {view.revision.version}.
      <a href={resolve('/documents/[id]', { id: view.document.id })}>
        Show the latest, revision {latest}
      </a>
    </p>
  {/if}

  <div class="document-layout" hidden={showEditor}>
    <article class="panel sheet" aria-label="Saved resume content">
      {#if !resume}
        <p>
          This revision uses a newer format than this page can show. Reload to get the latest page.
        </p>
      {:else}
        <header class="sheet-header">
          {#if resume.name}<h2>{resume.name}</h2>{/if}
          {#if resume.headline}<p class="headline">{resume.headline}</p>{/if}
          {#if resume.contacts.length || resume.links.length}
            <ul class="contacts">
              {#each resume.contacts as contact, i (i)}
                <li>{contact}</li>
              {/each}
              {#each resume.links as link, i (i)}
                <li>{@render linkValue(link)}</li>
              {/each}
            </ul>
          {/if}
          {@render customList(resume.custom)}
        </header>

        {#if resume.summary}
          <section>
            <h3>Summary</h3>
            <p class="prose">{resume.summary}</p>
          </section>
        {/if}

        {#each resume.sections as section (section.id)}
          <section>
            <h3>{section.title}</h3>
            {#each section.entries as entry (entry.id)}
              <div class="entry">
                <div class="entry-head">
                  <h4>
                    {entry.heading}
                    {#if entry.subtitle}<span class="entry-subtitle">· {entry.subtitle}</span>{/if}
                  </h4>
                  {#if entry.dates}<p class="entry-dates">{entry.dates}</p>{/if}
                </div>
                {#if entry.details.length || entry.link}
                  <ul class="contacts">
                    {#each entry.details as detail, i (i)}
                      <li>{detail}</li>
                    {/each}
                    {#if entry.link}<li>{@render linkValue(entry.link)}</li>{/if}
                  </ul>
                {/if}
                {#if entry.summary}<p class="prose">{entry.summary}</p>{/if}
                {#if entry.highlights.length}
                  <ul class="highlights">
                    {#each entry.highlights as highlight, i (highlight.id || i)}
                      <li>{highlight.text}</li>
                    {/each}
                  </ul>
                {/if}
                {#if entry.tags.length}<p class="tags">{entry.tags.join(' · ')}</p>{/if}
                {@render customList(entry.custom)}
              </div>
            {/each}
          </section>
        {/each}
      {/if}
    </article>

    <aside class="side">
      {#key view.document.id}
        <DocumentHistoryPanel
          memberId={data.memberId}
          {view}
          unsavedEdits={editor !== null}
          onrestored={showSaved}
          onrefresh={() => refreshAll()}
          onrefused={(kind) => (refused = { kind, unstored: unsavedEdits(true) })}
        />
      {/key}

      {#if view.document.jd_text}
        <details class="panel job">
          <summary>Job description</summary>
          <p class="job-text">{view.document.jd_text}</p>
        </details>
      {/if}
    </aside>
  </div>
{/if}

{#if editor}
  <!-- Stays mounted while closed or while the page cannot be read, so no edit is lost. -->
  <div hidden={!editorOpen && view !== null}>
    {#key editor}
      <ResumeEditor
        bind:this={resumeEditor}
        view={editor.view}
        profile={editor.profile}
        memberId={editor.memberId}
        {onSave}
        onReload={() => void reloadDocument()}
        onClose={closeEditor}
      />
    {/key}
  </div>
{/if}

<style>
  .recover {
    margin-top: var(--space-3);
  }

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

  .header-main {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-start;
    justify-content: space-between;
    gap: var(--space-4);
  }

  .header-text {
    flex: 1 1 20rem;
    min-width: 0;
  }

  .download,
  .edit {
    flex: 0 0 auto;
  }

  .export-error {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr);
    align-items: start;
    gap: var(--space-3);
    margin-top: var(--space-4);
    padding: var(--space-3) var(--space-4);
    border-radius: var(--radius-md);
  }

  .export-error p {
    max-width: none;
  }

  .export-error-icon {
    inline-size: 20px;
    block-size: 20px;
    fill: none;
    stroke: currentColor;
    stroke-width: 1.75;
    stroke-linecap: round;
    stroke-linejoin: round;
  }

  .export-error-title {
    font-weight: 600;
  }

  .page-header h1,
  .page-header .lead {
    overflow-wrap: anywhere;
  }

  .provenance {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-1) var(--space-4);
    max-width: none;
    font-size: 0.8125rem;
    color: var(--ink-secondary);
    font-variant-numeric: tabular-nums;
  }

  .older-note {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    column-gap: var(--space-2);
    max-width: none;
    margin-top: var(--space-4);
    padding: var(--space-1) var(--space-4);
    border: 1px solid var(--status-degraded-border);
    border-radius: var(--radius-md);
    background-color: var(--status-degraded-bg);
    font-size: 0.875rem;
  }

  .older-note a {
    display: inline-flex;
    align-items: center;
    min-height: 44px;
  }

  .document-layout {
    display: grid;
    grid-template-columns: minmax(0, 1fr) 17rem;
    align-items: start;
    gap: 0 var(--space-6);
  }

  .document-layout[hidden] {
    display: none;
  }

  .sheet {
    display: flex;
    flex-direction: column;
    gap: var(--space-6);
    overflow-wrap: anywhere;
  }

  .sheet-header h2 {
    font-size: 1.75rem;
    line-height: 1.3;
  }

  .headline {
    color: var(--ink-secondary);
  }

  .sheet h3 {
    margin-bottom: var(--space-3);
    padding-bottom: var(--space-2);
    border-bottom: 1px solid var(--header-border);
    font-size: 1.125rem;
  }

  .entry {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }

  .entry + .entry {
    margin-top: var(--space-4);
  }

  .entry-head {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    justify-content: space-between;
    gap: 0 var(--space-4);
  }

  .entry-head h4 {
    margin: 0;
    font-size: 0.9375rem;
  }

  .entry-subtitle {
    font-weight: 400;
    color: var(--ink-secondary);
  }

  .entry-dates {
    font-family: var(--font-mono);
    font-size: 0.75rem;
    font-variant-numeric: tabular-nums;
    color: var(--ink-secondary);
  }

  .contacts {
    display: flex;
    flex-wrap: wrap;
    gap: 0 var(--space-4);
    margin: var(--space-1) 0 0;
    padding: 0;
    list-style: none;
    font-size: 0.875rem;
    color: var(--ink-secondary);
  }

  .contact-link {
    display: inline-flex;
    align-items: center;
    min-height: 44px;
    min-width: 44px;
  }

  .prose {
    font-size: 0.9375rem;
    white-space: pre-line;
  }

  .highlights {
    margin: 0;
    padding-inline-start: 1.25rem;
    max-width: 68ch;
    font-size: 0.875rem;
    white-space: pre-line;
  }

  .tags {
    font-size: 0.875rem;
  }

  .custom-list {
    display: grid;
    grid-template-columns: fit-content(40%) minmax(0, 1fr);
    gap: 0 var(--space-3);
    margin: var(--space-2) 0 0;
    font-size: 0.8125rem;
    color: var(--ink-secondary);
  }

  .custom-list dd {
    margin: 0;
  }

  .job summary {
    font-family: var(--font-display);
    font-size: 1rem;
    font-weight: 600;
    min-height: 44px;
    padding-block: var(--space-3);
    cursor: pointer;
  }

  .job-text {
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    font-size: 0.875rem;
  }

  @media (max-width: 768px) {
    .download,
    .edit {
      flex: 1 1 100%;
    }

    .document-layout {
      grid-template-columns: minmax(0, 1fr);
    }
  }
</style>
