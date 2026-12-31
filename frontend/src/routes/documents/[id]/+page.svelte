<script lang="ts">
  import { beforeNavigate, goto, invalidateAll, refreshAll } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { page } from '$app/state';
  import ResumeEditor from '#lib/editor/ResumeEditor.svelte';
  import DraftRecoveryPicker from '#lib/editor/DraftRecoveryPicker.svelte';
  import {
    browserStorage,
    discardDraft,
    scanDrafts,
    type DraftRecord
  } from '#lib/drafts/storage.ts';
  import {
    formatTime,
    parseResumeContent,
    savedBy,
    type CustomValue,
    type ViewLink
  } from '#lib/documents/resume-view.ts';
  import DocumentHistoryPanel from '#lib/documents/DocumentHistoryPanel.svelte';
  import type { Font } from '#lib/editor/theme.ts';
  import type { ResumeContent, Theme } from '#lib/editor/draft-state.ts';
  import { buildCarryPreviewRequest, type PreviewResult } from '#lib/editor/request-builder.ts';
  import TemplateUpdateDialog from '#lib/editor/TemplateUpdateDialog.svelte';
  import { isRefused } from '#lib/api/refused.svelte.ts';
  import type { DocumentView, ProfileData } from '#lib/api/client.ts';
  import { createMemberClient } from '#lib/api/member-client.ts';
  import { createExportRunner } from '#lib/documents/export-runner.svelte.ts';
  import type { PageData } from './$types';

  let { data }: { data: PageData } = $props();

  const view = $derived(data.view);
  const resume = $derived(view ? parseResumeContent(view.revision.content) : null);
  const title = $derived(resume?.title || view?.document.title || 'Document');
  const target = $derived(resume ? [resume.role, resume.company].filter(Boolean).join(' · ') : '');
  const latest = $derived(view?.document.version ?? 0);
  const canEdit = $derived(resume !== null && view?.revision.version === latest);
  const templateUpdate = $derived(
    view &&
      resume &&
      data.profile &&
      view.revision.version === view.document.version &&
      view.document.template.latest_version > view.document.template.version
      ? {
          current: view.revision.template.version,
          latest: view.document.template.latest_version,
          name: view.document.template.name
        }
      : null
  );
  let comparing = $state(false);
  let pendingTemplateUpdate = $state.raw<{ version: number; theme: Theme | null } | null>(null);

  type Editing = {
    documentId: string;
    memberId: string;
    view: DocumentView;
    profile: ProfileData;
    fonts: Font[] | null;
    draftId?: string;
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

  function openEditor() {
    if (!editor) {
      if (!view || !data.profile) return;
      editing = {
        documentId: view.document.id,
        memberId: data.memberId,
        view,
        profile: data.profile,
        fonts: data.fonts
      };
    }
    showOpened();
  }

  function showOpened() {
    editorOpen = true;
    // An export of the revision shown, still unanswered, would navigate away from the editor.
    exporter.cancel();
  }

  function closeEditor(keep: boolean) {
    editorOpen = false;
    if (!keep) editing = null;
  }

  const draftContext = $derived({ storage: browserStorage(), userId: data.memberId });
  // Offered until an editor is open: afterwards its own draft would be among them.
  let drafts = $derived(
    view && !editing && !data.memberConflict
      ? scanDrafts(draftContext, { operation: 'append', documentId: view.document.id })
      : []
  );
  let opening = $state(false);
  let openProblem = $state<string | null>(null);

  const storedFor = (documentId: string) =>
    scanDrafts(draftContext, { operation: 'append', documentId });

  function discardStored(draft: DraftRecord) {
    openProblem = discardDraft(draftContext, draft)
      ? null
      : 'This draft changed in another tab, so it was kept.';
    drafts = storedFor(draft.document_id!);
  }

  // Opens a recovered draft on the revision it was built on, which may no longer be the latest.
  async function openStored(draft: DraftRecord) {
    if (opening || !view) return;
    const { id } = view.document;
    const memberId = data.memberId;
    const profile = data.profile;
    openProblem = null;
    if (!profile) {
      openProblem = 'Your profile could not be loaded, so this draft cannot be opened yet.';
      return;
    }
    let base = view;
    if (view.revision.version !== draft.base_version) {
      opening = true;
      try {
        const { data: found } = await createMemberClient(memberId).GET(
          '/api/v1/documents/{document_id}',
          { params: { path: { document_id: id }, query: { version: draft.base_version! } } }
        );
        if (isRefused()) return;
        if (found) base = found;
        else openProblem = `Could not read revision ${draft.base_version}. Try again.`;
      } catch {
        openProblem = 'Could not reach the server. Try again.';
      } finally {
        opening = false;
      }
    }
    // The member may have moved on, or opened the editor, while the revision was read.
    if (openProblem || editing || page.params.id !== id || data.memberId !== memberId) return;
    const current = storedFor(id).find((d) => d.draft_id === draft.draft_id);
    if (current?.base_version !== draft.base_version) {
      openProblem = 'This draft changed in another tab. Open it again from the list.';
      drafts = storedFor(id);
      return;
    }
    editing = {
      documentId: id,
      memberId,
      view: base,
      profile,
      fonts: data.fonts,
      draftId: draft.draft_id
    };
    showOpened();
  }

  let resumeEditor = $state<ReturnType<typeof ResumeEditor> | null>(null);
  // The editor stays mounted while closed, so it answers for both.
  const unsavedEdits = (inMemory = false) =>
    editor !== null && (resumeEditor?.hasUnsavedEdits(inMemory) ?? false);

  function buildComparison(opts: { templateVersion?: number }, draftId: string): PreviewResult {
    if (editor && resumeEditor) return resumeEditor.buildTemplatePreview(opts, draftId);
    if (!view) return { ok: false, reason: 'untitled' };
    return {
      ok: true,
      body: buildCarryPreviewRequest(
        view.revision.content as ResumeContent,
        view.document.id,
        view.revision.version,
        draftId,
        opts
      )
    };
  }

  function useTemplateUpdate(version: number, theme: Theme) {
    comparing = false;
    pendingTemplateUpdate = { version, theme };
    if (!editor) openEditor();
    else showOpened();
  }

  $effect(() => {
    if (!pendingTemplateUpdate || !showEditor || !resumeEditor) return;
    const update = pendingTemplateUpdate;
    pendingTemplateUpdate = null;
    resumeEditor.applyTemplateUpdate(update.version, update.theme);
  });

  let navigations = 0;
  beforeNavigate((navigation) => {
    // A refused page is leaving, whatever it holds.
    if (isRefused()) return;
    // Another revision of this document keeps the editor.
    const to = navigation.to;
    const stays = to?.route.id === '/documents/[id]' && to.params?.id === page.params.id;
    // Sign in and a required password change must not stop for drafts that are stored.
    const forced = to?.route.id === '/login' || to?.route.id === '/change-password';
    // An ended session redirects to sign in from inside a load, where nothing can stop it, so
    // edits that exist only here are asked about before any load, another revision's included.
    if (unsavedEdits(stays || forced)) {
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
    // `goto` is the page's own move to the revision just saved; the rest are the member's.
    if (navigation.type !== 'goto') resumeEditor?.dropExport();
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

  const exporter = createExportRunner({
    client: () => createMemberClient(data.memberId),
    keepPage: () => unsavedEdits(),
    gate: () => goto(resolve('/change-password'))
  });
  const exporting = $derived(exporter.running);
  const exportError = $derived(exporter.error);

  // Showing another revision, or leaving the page, drops the export of this one.
  $effect(() => {
    void view?.revision.id;
    return () => exporter.cancel();
  });

  function downloadPdf() {
    if (!view) return;
    const { document, revision } = view;
    void exporter.run(() => ({ documentId: document.id, version: revision.version }));
  }
</script>

<svelte:head><title>{title} · Chitragupta</title></svelte:head>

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
      <!-- The editor has its own, which saves first. This one exports the revision shown. -->
      {#if !showEditor}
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
      {/if}
    </div>
    {#if canEdit && !data.profile && !editor}
      <p class="field-hint">Editing is unavailable because your profile could not be loaded.</p>
    {/if}
    {#if exportError && !showEditor}
      <div class="error-box export-error" role="alert" data-testid="export-error">
        <svg class="export-error-icon" viewBox="0 0 20 20" aria-hidden="true" focusable="false">
          <circle cx="10" cy="10" r="7.25" />
          <path d="M10 6.5v4" />
          <path d="M10 13.25v.01" />
        </svg>
        <div class="export-error-text">
          <p class="export-error-title">PDF download failed</p>
          <p data-testid="export-error-message">{exportError}</p>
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

  {#if templateUpdate && !showEditor}
    <section
      class="update-banner"
      aria-labelledby="template-update-heading"
      data-testid="template-update-banner"
    >
      <div class="update-banner-text">
        <h2 id="template-update-heading">Update available</h2>
        <p>
          Template {templateUpdate.name} v{templateUpdate.latest} is available. This resume stays on v{templateUpdate.current}
          unless you choose to update and save.
        </p>
      </div>
      <button
        type="button"
        class="button"
        data-testid="compare-template-update"
        onclick={() => (comparing = true)}
      >
        Compare Update
      </button>
    </section>
  {/if}

  {#if !showEditor}
    <DraftRecoveryPicker
      {drafts}
      memberId={data.memberId}
      problem={openProblem}
      busy={opening}
      onOpen={(draft) => void openStored(draft)}
      onDiscard={discardStored}
    />
  {/if}

  {#if view.revision.toolchain_stale && !showEditor}
    <p class="stale-note" role="status" data-testid="toolchain-stale">
      The stored PDF of this revision was made with an older renderer or fonts. Download PDF still
      gives you that file, unchanged.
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
        fonts={editor.fonts}
        memberId={editor.memberId}
        draftId={editor.draftId}
        active={editorOpen || view === null}
        {onSave}
        onReload={() => void reloadDocument()}
        onClose={closeEditor}
      />
    {/key}
  </div>
{/if}

{#if comparing && view && templateUpdate && !showEditor}
  <TemplateUpdateDialog
    memberId={data.memberId}
    currentVersion={templateUpdate.current}
    latestVersion={templateUpdate.latest}
    build={buildComparison}
    onConfirm={useTemplateUpdate}
    onClose={() => (comparing = false)}
  />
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

  .update-banner {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-3);
    margin-top: var(--space-4);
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

  .stale-note {
    max-width: none;
    margin-top: var(--space-4);
    padding: var(--space-3) var(--space-4);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md);
    background-color: var(--bg-subtle);
    font-size: 0.875rem;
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
