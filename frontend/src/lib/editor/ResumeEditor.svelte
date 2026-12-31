<script lang="ts">
  import { onMount, tick, untrack } from 'svelte';
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import type { DocumentView, ProfileData } from '#lib/api/client.ts';
  import { createMemberClient } from '#lib/api/member-client.ts';
  import {
    browserStorage,
    dropRequest,
    newDraft,
    openDraft,
    restoreDraft,
    resumeUnconfirmed,
    type DraftRecord
  } from '../drafts/storage.ts';
  import { watchSignOut } from '../drafts/signout.ts';
  import '../ui/notice.css';
  import Notice from '../ui/Notice.svelte';
  import {
    createDraft,
    openRevision,
    redo,
    undo,
    type DraftState,
    type PartialTheme,
    type ResumeContent,
    type Theme,
    type Unit
  } from './draft-state.ts';
  import { draftContent, introductionValues, titleError, unprovenJdText } from './editor-view.ts';
  import { savedTarget } from '../documents/export.ts';
  import { createExportRunner } from '../documents/export-runner.svelte.ts';
  import { createEditorController, storedDraft } from './editor-controller.svelte.ts';
  import { createPreviewController } from './preview-controller.svelte.ts';
  import PreviewPane from './PreviewPane.svelte';
  import { documentSender, SaveController } from './save-controller.ts';
  import {
    draftNotOpenedMessage,
    movedInOtherTabMessage,
    saveStatusText,
    unconfirmedSaveMessage
  } from './save-messages.ts';
  import { reviewRows } from './profile-changes.ts';
  import ProfileChangesPanel from './ProfileChangesPanel.svelte';
  import SectionEditor from './SectionEditor.svelte';
  import StaleSaveCompare from './StaleSaveCompare.svelte';
  import TemplateUpdateDialog from './TemplateUpdateDialog.svelte';
  import ThemePanel from './ThemePanel.svelte';
  import type { PreviewResult } from './request-builder.ts';
  import { BUILTIN_DEFAULT_THEME, draftTheme, hasOverrides, type Font } from './theme.ts';

  let {
    view = null,
    copy = false,
    profile,
    fonts = null,
    memberId,
    draftId,
    active = true,
    onSave = () => () => {},
    onCreated,
    onReload,
    onClose
  }: {
    // The revision opened. Null starts a new resume from the profile.
    view?: DocumentView | null;
    // Saves `view` as another resume, leaving it unchanged.
    copy?: boolean;
    profile: ProfileData;
    // The font families the server has, null when they could not be read.
    fonts?: Font[] | null;
    memberId: string;
    // A stored draft picked for recovery. `view` must then be the revision it was built on.
    draftId?: string;
    // False while the editor stays mounted but closed, which pauses the preview.
    active?: boolean;
    // Called as the member asks to save or to read back; returns what to run once that is done.
    onSave?: () => () => void;
    // Given for a new or copied resume: leaves for the saved document once nothing is unsaved.
    onCreated?: (documentId: string) => void;
    // Drops this editor and reads the document again.
    onReload: () => void;
    onClose: (keep: boolean) => void;
  } = $props();

  // The editor keeps the revision it was opened on; later page data does not replace it.
  const opened = untrack(() => ({ view, copy, memberId, profile, draftId }));
  const client = createMemberClient(opened.memberId);

  function open(): DraftState {
    const { view, copy, profile } = opened;
    if (!view) return createDraft(profile);
    return openRevision({
      operation: copy ? 'copy' : 'append',
      documentId: view.document.id,
      version: view.revision.version,
      content: view.revision.content as ResumeContent,
      themeOverrides: view.revision.theme_overrides as PartialTheme,
      templateVersion: view.revision.template.version,
      // A copy is for another role, so it starts without the source's job description.
      jdText: copy ? '' : view.document.jd_text
    });
  }

  const initial = open();
  const context = { storage: browserStorage(), userId: opened.memberId };

  // Another tab may have saved the picked draft since, which moves it off what was opened here.
  const builtOnThis = (stored: DraftRecord) =>
    stored.operation === initial.operation &&
    stored.base_version === initial.baseVersion &&
    stored.source_document_id === initial.sourceDocumentId;

  // A new or copied resume whose earlier save was never answered. Saving it again under another
  // request key could create it twice, so that request is resumed instead.
  const unanswered = untrack(() =>
    onCreated && !opened.draftId
      ? resumeUnconfirmed(context, initial.sourceDocumentId, initial.baseVersion)
      : null
  );
  const resumed = untrack(() =>
    opened.draftId ? openDraft(context, opened.draftId, builtOnThis) : (unanswered?.session ?? null)
  );
  const record = resumed?.record;

  let keptJdText = $state<string | null>(
    untrack(() => (record && opened.view ? unprovenJdText(record, opened.view) : null))
  );

  function useKeptJdText() {
    editor.useKeptJdText(keptJdText!);
    keptJdText = null;
  }

  function recovered(): DraftState {
    if (!record) return initial;
    const { content, opened_jd_text: jdText, expected_version } = record;
    const metadata = { ...record.metadata };
    // A draft stored before the opened one was recorded cannot say whether its differing job
    // description is an edit. The newer one stays, and the draft's is offered beside it.
    const saved = initial.saved;
    if (keptJdText !== null) metadata.jdText = saved.metadata.jdText;
    return {
      ...initial,
      // The head's job description may have moved since; the member's edit is measured from this.
      saved: jdText === undefined ? saved : { ...saved, metadata: { ...saved.metadata, jdText } },
      draft: restoreDraft(initial.draft, content, metadata),
      expectedVersion: expected_version
    };
  }

  const session =
    resumed ??
    newDraft(
      context,
      {
        operation: initial.operation,
        document_id: initial.documentId,
        source_document_id: initial.sourceDocumentId,
        base_version: initial.baseVersion,
        expected_version: initial.expectedVersion
      },
      storedDraft(initial)
    );
  session.keptJdText = untrack(() => keptJdText);
  const saveController = new SaveController(session, documentSender(client));

  const initialMessage = untrack(() => {
    if (opened.draftId && !resumed) return draftNotOpenedMessage();
    if (unanswered?.moved) return movedInOtherTabMessage();
    if (record?.pending_request) return unconfirmedSaveMessage(Boolean(onCreated));
    return null;
  });

  let titleInput: HTMLInputElement;

  const exporter = createExportRunner({
    client: () => client,
    keepPage: () => hasUnsavedEdits(),
    gate: () => goto(resolve('/change-password'))
  });

  const editor = createEditorController({
    client,
    session,
    saveController,
    initialDraft: recovered(),
    profile: opened.profile,
    baseRevision: opened.view?.revision,
    initialMessage,
    onSave: untrack(() => onSave),
    onCreated: untrack(() => onCreated),
    onClose: untrack(() => onClose),
    focusTitle: () => void showTab('edit').then(() => titleInput.focus()),
    exporting: () => exporter.running,
    dropExport: () => exporter.cancel(),
    onReload: () => onReload()
  });

  const preview = createPreviewController({
    client,
    build: () => editor.buildPreviewBody(),
    onSourceConflict: (fields, body) => editor.previewConflict(fields, body)
  });
  let comparing = $state(false);
  let pendingTemplateTheme = $state.raw<{ version: number; theme: Theme } | null>(null);
  const previewRequest = $derived(editor.buildPreviewBody());
  $effect(() => {
    const request = previewRequest;
    untrack(() => preview.update(request));
  });
  $effect(() => {
    const open = active && !comparing;
    untrack(() => preview.setActive(open));
  });

  // Narrow screens show the form or the preview; wide ones show both and no tabs.
  const tabNames = [
    ['edit', 'Edit'],
    ['preview', 'Preview']
  ] as const;
  let tab = $state<'edit' | 'preview'>('edit');
  let tabs: HTMLElement;
  let split: HTMLElement;
  let editScroll = 0;

  async function showTab(next: 'edit' | 'preview') {
    if (next === tab) return;
    if (tab === 'edit') editScroll = window.scrollY;
    tab = next;
    await tick();
    if (next === 'edit') window.scrollTo({ top: editScroll, behavior: 'instant' });
    else if (split.getBoundingClientRect().top < tabs.getBoundingClientRect().bottom) {
      split.scrollIntoView({ behavior: 'instant' });
    }
  }

  // Follows the revision the draft is built on, so it is right again after a save.
  const baseThemeDefaults = $derived(
    (editor.base?.template_default_theme as Theme | undefined) ?? BUILTIN_DEFAULT_THEME
  );
  const openedOnLatest = untrack(
    () =>
      !opened.copy &&
      opened.view !== null &&
      opened.view.revision.version === opened.view.document.version
  );
  const savedTemplateVersion = $derived(
    editor.base?.template.version ?? opened.view?.revision.template.version ?? 0
  );
  const selectedTemplateVersion = $derived(
    editor.draft.draft.templateVersion ?? savedTemplateVersion
  );
  const latestTemplateVersion = untrack(() => opened.view?.document.template.latest_version ?? 0);
  const templateUpdate = $derived(
    openedOnLatest && latestTemplateVersion > selectedTemplateVersion
      ? {
          current: selectedTemplateVersion,
          latest: latestTemplateVersion,
          name: opened.view!.document.template.name
        }
      : null
  );
  const appliedTemplateVersion = $derived(
    openedOnLatest &&
      selectedTemplateVersion > savedTemplateVersion &&
      selectedTemplateVersion >= latestTemplateVersion
      ? selectedTemplateVersion
      : null
  );
  const themeDefaults = $derived(
    pendingTemplateTheme && pendingTemplateTheme.version === selectedTemplateVersion
      ? pendingTemplateTheme.theme
      : baseThemeDefaults
  );
  const introduction = $derived(introductionValues(editor.draft, editor.live));
  const changes = $derived(reviewRows(editor.draft, editor.live));
  const flagged = $derived(new Set(editor.conflicts.map((c) => c.key)));
  const titleMessage = $derived(
    editor.showErrors ? titleError(editor.draft.draft.metadata.title) : undefined
  );

  // Edits or an unanswered save that leaving the page would lose. `inMemory` asks only about
  // those that never reached storage.
  export function hasUnsavedEdits(inMemory = false): boolean {
    return (editor.dirty || editor.pending) && (!inMemory || session.unstored);
  }

  // Applies an explicit template opt-in from the comparison (or the detail page) to the draft.
  export function applyTemplateUpdate(version: number, theme: Theme | null = null) {
    editor.change({ type: 'templateVersion', version });
    if (theme && !hasOverrides(editor.draft.draft.themeOverrides)) {
      pendingTemplateTheme = { version, theme };
    }
  }

  export function buildTemplatePreview(
    opts: { templateVersion?: number },
    draftId: string
  ): PreviewResult {
    return editor.buildPreviewBody({ ...opts, draftId });
  }

  function openCompare() {
    preview.setActive(false);
    comparing = true;
  }

  function confirmTemplateUpdate(version: number, theme: Theme) {
    comparing = false;
    applyTemplateUpdate(version, theme);
  }

  onMount(() => {
    const stop = watchSignOut(opened.memberId, () => {
      session.discard();
      onClose(false);
    });
    return () => {
      editor.destroy();
      preview.destroy();
      exporter.cancel();
      stop();
    };
  });

  const take = (units: Unit[]) =>
    editor.applyAll(units.map((unit) => ({ type: 'refresh', ...unit })));

  const dropHighlights = () =>
    editor.applyAll(
      editor.drops.map(({ sectionId, entryId, highlightId }) => ({
        type: 'toggle',
        sectionId,
        entryId,
        highlightId,
        on: false
      }))
    );

  // Offered for as long as the request for a new or copied resume is unanswered, whatever the last
  // reply said.
  const discardUnconfirmed = {
    label: 'Discard',
    run: () => {
      const key = session.record?.pending_request?.body.request_key;
      session.discard();
      if (key) dropRequest(context, key);
      onReload();
    }
  };

  // Set from a press of Download PDF until its export is answered.
  const downloading = $derived(exporter.running);
  // The revision being exported, or whose export failed and can be tried again.
  const exportTarget = $derived(exporter.target);
  const exportError = $derived(exporter.error);

  // Also called by the page, which keeps the editor when the member moves to another revision.
  export function dropExport() {
    exporter.cancel();
  }

  // Saves first if anything is unsaved, then exports the revision that save returned.
  function downloadPdf() {
    if (editor.busy || downloading || editor.unread || editor.held) return;
    void exporter.run((stopped) =>
      savedTarget({
        pending: () => editor.pending,
        dirty: () => editor.dirty,
        stopped,
        save: () => editor.save(),
        current: () => ({
          documentId: editor.draft.documentId!,
          version: editor.draft.baseVersion!
        })
      })
    );
  }

  function retryExport() {
    if (!editor.busy) void exporter.retry();
  }

  const value = (event: Event) =>
    (event.currentTarget as HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement).value;

  const metadata = (key: 'title' | 'company' | 'role' | 'jdText', event: Event) =>
    editor.type(key, { type: 'metadata', changes: { [key]: value(event) } });
</script>

<!-- Inert once left: the next page is loading, and anything typed here would be lost with it. -->
<div
  class={['editor', { 'editor-split': active }]}
  data-testid="resume-editor"
  inert={editor.leftFor !== null}
>
  <div class="tabs" role="group" aria-label="Editor view" bind:this={tabs}>
    {#each tabNames as [name, label] (name)}
      <button
        type="button"
        class="button tab"
        aria-pressed={tab === name}
        onclick={() => void showTab(name)}
      >
        {label}
      </button>
    {/each}
  </div>

  <div class="split" data-tab={tab} bind:this={split}>
    <div class="main">
      <div class="cards">
        {#if templateUpdate && active}
          <section
            class="panel update-banner"
            aria-labelledby="template-update-heading"
            data-testid="template-update-banner"
          >
            <div class="update-banner-text">
              <h2 id="template-update-heading">Update available</h2>
              <p>
                Template {templateUpdate.name} v{templateUpdate.latest} is available. This resume stays
                on v{templateUpdate.current} unless you update it and save.
              </p>
            </div>
            <button
              type="button"
              class="button"
              data-testid="compare-template-update"
              onclick={openCompare}
            >
              Compare Update
            </button>
          </section>
        {:else if active && appliedTemplateVersion !== null}
          <p class="update-selected" role="status" data-testid="template-update-selected">
            Template v{appliedTemplateVersion} will be applied when you save.
          </p>
        {/if}

        <ProfileChangesPanel
          {changes}
          conflicts={editor.conflicts}
          drops={editor.drops}
          onTake={take}
          onDrop={dropHighlights}
        />

        <section class="panel group" aria-labelledby="details-heading">
          <h2 id="details-heading">Details</h2>
          <label class="field">
            <span class="field-label">Title</span>
            <input
              bind:this={titleInput}
              class="input"
              name="title"
              autocomplete="off"
              type="text"
              maxlength="200"
              value={editor.draft.draft.metadata.title}
              aria-invalid={titleMessage !== undefined}
              oninput={(event) => metadata('title', event)}
            />
            {#if titleMessage}<span class="error">{titleMessage}</span>{/if}
          </label>
          <div class="pair">
            <label class="field">
              <span class="field-label">Company</span>
              <input
                class="input"
                name="company"
                autocomplete="off"
                type="text"
                maxlength="200"
                value={editor.draft.draft.metadata.company}
                oninput={(event) => metadata('company', event)}
              />
            </label>
            <label class="field">
              <span class="field-label">Role</span>
              <input
                class="input"
                name="role"
                autocomplete="off"
                type="text"
                maxlength="200"
                value={editor.draft.draft.metadata.role}
                oninput={(event) => metadata('role', event)}
              />
            </label>
          </div>
          <label class="field">
            <span class="field-label">Job description</span>
            <textarea
              class="input"
              name="jd_text"
              autocomplete="off"
              rows="4"
              value={editor.draft.draft.metadata.jdText}
              oninput={(event) => metadata('jdText', event)}></textarea>
          </label>
        </section>

        <section
          class={['panel group', { flagged: flagged.has('introduction') }]}
          aria-labelledby="introduction-heading"
        >
          <h2 id="introduction-heading">Introduction</h2>
          {#if introduction.missingVariant}
            <p><span class="status-badge status-badge--degraded">Removed from profile</span></p>
          {/if}
          <label class="field">
            <span class="field-label">Introduction</span>
            <select
              class="input"
              name="introduction"
              value={editor.draft.draft.summaryVariantId ?? ''}
              onchange={(event) =>
                editor.change({
                  type: 'summaryVariant',
                  id: value(event) === '' ? undefined : value(event)
                })}
            >
              <option value="">None (profile headline only)</option>
              {#each editor.live.basics.summary_variants as variant (variant.id)}
                <option value={variant.id}>{variant.name}</option>
              {/each}
              {#if introduction.missingVariant}
                <option value={editor.draft.draft.summaryVariantId}>
                  Removed from your profile
                </option>
              {/if}
            </select>
          </label>
          {#each ['headline', 'summary'] as const as kind (kind)}
            {const row = $derived(introduction[kind])}
            {const id = $derived(`introduction-${kind}`)}
            <div class="field">
              <div class="field-head">
                <label class="field-label" for={id}>
                  {kind === 'headline' ? 'Headline' : 'Summary'}
                </label>
                {#if row.overridden}
                  <button
                    type="button"
                    class="button button--quiet"
                    aria-label="Reset {kind}"
                    aria-disabled={!row.canReset}
                    onclick={() => {
                      if (!row.canReset) return;
                      editor.resetOverride(kind);
                      document.getElementById(id)?.focus();
                    }}
                  >
                    Reset
                  </button>
                {/if}
              </div>
              <textarea
                {id}
                name={id}
                autocomplete="off"
                class="input"
                rows={kind === 'headline' ? 1 : 4}
                maxlength={kind === 'headline' ? 200 : 10000}
                value={row.value}
                onkeydown={(event) =>
                  kind === 'headline' && event.key === 'Enter' && event.preventDefault()}
                oninput={(event) =>
                  editor.type(id, { type: 'override', kind, value: value(event) })}></textarea>
            </div>
          {/each}
        </section>

        <ThemePanel
          overrides={editor.draft.draft.themeOverrides}
          defaults={themeDefaults}
          {fonts}
          onEdit={editor.change}
          onType={editor.type}
        />

        {#each editor.rows as section (section.id)}
          <SectionEditor {section} {flagged} onEdit={editor.change} onType={editor.type} />
        {/each}
      </div>

      <div class="bar">
        <div class="toolbar">
          <button
            type="button"
            class="button button--quiet"
            aria-disabled={editor.draft.past.length === 0}
            onclick={() => editor.step(undo)}
          >
            Undo
          </button>
          <button
            type="button"
            class="button button--quiet"
            aria-disabled={editor.draft.future.length === 0}
            onclick={() => editor.step(redo)}
          >
            Redo
          </button>
          <span class="spacer"></span>
          <button type="button" class="button" onclick={editor.close}>
            {onCreated ? 'Cancel' : 'Close'}
          </button>
          <button
            type="button"
            class="button button--primary"
            aria-disabled={!editor.canSave || downloading}
            aria-busy={editor.busy}
            onclick={editor.pressSave}
          >
            Save
          </button>
          {#if !onCreated}
            <button
              type="button"
              class="button download"
              aria-disabled={editor.busy || downloading || editor.unread !== null || editor.held}
              aria-busy={downloading}
              onclick={downloadPdf}
            >
              {downloading && exportTarget ? 'Preparing PDF…' : 'Download PDF'}
            </button>
          {/if}
        </div>
        <p class="field-hint" role="status" data-testid="save-status">
          {saveStatusText({
            exportVersion: exportTarget?.version ?? null,
            dropCount: editor.drops.length,
            invalidShown: editor.invalid && editor.showErrors,
            newerEdits: editor.newerEdits,
            status: editor.status,
            dirty: editor.dirty
          })}
        </p>
        {#if editor.message}
          <Notice
            kind={editor.message.kind}
            testId="save-notice"
            title={editor.message.title}
            body={editor.message.body}
            actionLabel={editor.message.action?.label}
            onAction={editor.message.action?.run}
            secondaryLabel={onCreated && editor.pending && !editor.busy
              ? discardUnconfirmed.label
              : undefined}
            onSecondary={discardUnconfirmed.run}
          >
            {#if editor.message.items}
              <ul class="conflicts">
                <!-- Keyed by place: two entries can share a name. -->
                {#each editor.message.items as item, i (i)}<li>{item}</li>{/each}
              </ul>
            {/if}
          </Notice>
        {/if}
        {#if keptJdText !== null}
          <Notice
            kind="warning"
            testId="kept-jd"
            title="Check the job description"
            body="It changed since this draft was stored, so the newer one is shown. The stored draft keeps its own until you save that or discard the draft."
            actionLabel="Use This Job Description"
            onAction={useKeptJdText}
            actionDisabled={editor.busy}
          >
            <p class="kept-jd">{keptJdText || 'The draft has an empty job description.'}</p>
          </Notice>
        {/if}
        {#if exportError}
          <Notice
            kind="error"
            testId="export-notice"
            title="PDF download failed"
            body={exportError}
            actionLabel="Retry Export"
            actionDisabled={editor.busy}
            onAction={retryExport}
          />
        {/if}
        {#if editor.autosaveOff}
          <Notice
            kind="warning"
            testId="autosave-off"
            title="Autosave is off"
            body="Edits and any pending retry last only while this tab stays open. Check saved revisions after reopening."
          />
        {/if}
      </div>
    </div>

    <div class="preview-column">
      <PreviewPane
        pages={preview.pages}
        problem={preview.problem}
        blocked={preview.blocked}
        loading={preview.loading}
        onRetry={preview.retry}
      />
    </div>
  </div>
</div>

{#if editor.latest}
  <StaleSaveCompare
    latest={editor.latest}
    draft={{
      content_schema_version: 1,
      content: draftContent(editor.draft, editor.live),
      template: editor.base?.template ?? editor.latest.revision.template,
      theme: draftTheme(
        editor.draft.draft.themeOverrides,
        editor.draft.saved.themeOverrides,
        themeDefaults,
        editor.base ? editor.base.theme : editor.latest.revision.theme
      )
    }}
    baseVersion={editor.draft.baseVersion!}
    jdEdited={editor.draft.draft.metadata.jdText !== editor.draft.saved.metadata.jdText}
    busy={editor.busy}
    onSaveMine={editor.saveMine}
    onDiscard={editor.discardMine}
    onClose={editor.dismissLatest}
  />
{/if}

{#if comparing && templateUpdate && active}
  <TemplateUpdateDialog
    memberId={opened.memberId}
    currentVersion={templateUpdate.current}
    latestVersion={templateUpdate.latest}
    build={buildTemplatePreview}
    onConfirm={confirmTemplateUpdate}
    onClose={() => (comparing = false)}
  />
{/if}

<style>
  .tabs {
    display: none;
  }

  @media (min-width: 1024px) {
    .split {
      display: grid;
      grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
      gap: var(--space-6);
    }

    .preview-column {
      position: sticky;
      top: calc(var(--topbar-height) + var(--space-4));
      align-self: start;
      max-height: calc(100dvh - var(--topbar-height) - var(--space-8));
      margin-top: var(--space-6);
      overflow-y: auto;
    }
  }

  @media (max-width: 1023.98px) {
    .tabs {
      position: sticky;
      top: var(--topbar-height);
      z-index: 6;
      display: grid;
      grid-template-columns: 1fr 1fr;
      gap: var(--space-2);
      padding-block: var(--space-2);
      background-color: var(--bg-canvas);
    }

    .tab[aria-pressed='true'] {
      border-color: var(--accent);
      background-color: var(--accent-soft);
      font-weight: 600;
    }

    /* The footer stays under whichever of the two is shown. */
    .split {
      display: flex;
      flex-direction: column;
      scroll-margin-top: calc(var(--topbar-height) + 4rem);
    }

    .main {
      display: contents;
    }

    .preview-column {
      order: 1;
      margin-top: var(--space-4);
    }

    .bar {
      order: 2;
    }

    .split[data-tab='edit'] .preview-column,
    .split[data-tab='preview'] .cards {
      display: none;
    }

    .editor :global(:is(input, textarea, select, button, summary)) {
      scroll-margin-top: calc(var(--topbar-height) + 4rem);
    }
  }

  .update-banner {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-3);
    padding: var(--space-3) var(--space-4);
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

  .update-selected {
    margin: var(--space-6) 0 0;
    padding: var(--space-3) var(--space-4);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md);
    background-color: var(--bg-subtle);
    font-size: 0.875rem;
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

  .kept-jd {
    max-height: 8rem;
    overflow-y: auto;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }

  /* Focused controls scroll clear of the sticky footer. */
  .editor :global(:is(input, textarea, select, button, summary)) {
    scroll-margin-bottom: 9rem;
  }

  .bar {
    position: sticky;
    bottom: 0;
    z-index: 5;
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    margin-top: var(--space-4);
    padding-block: var(--space-2) calc(var(--space-2) + env(safe-area-inset-bottom));
    border-top: 1px solid var(--header-border);
    background-color: var(--bg-canvas);
  }

  .toolbar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
  }

  .spacer {
    flex: 1;
  }

  .toolbar [aria-disabled='true'],
  .field-head [aria-disabled='true'] {
    opacity: 0.6;
    cursor: not-allowed;
  }

  /* On a phone the fifth button takes its own row, and the footer is that much taller. */
  @media (max-width: 768px) {
    .download {
      flex: 1 1 100%;
    }

    .editor :global(:is(input, textarea, select, button, summary)) {
      scroll-margin-bottom: 12rem;
    }
  }

  .group {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
  }

  .pair {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(14rem, 1fr));
    gap: var(--space-4);
  }

  .flagged {
    border-color: var(--status-degraded-border);
  }

  /* A long list scrolls inside the sticky footer. */
  .conflicts {
    max-height: 6rem;
    margin: 0;
    padding-left: var(--space-4);
    overflow-y: auto;
  }

  .group h2 {
    font-size: 1.125rem;
  }

  .field-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
  }

  /* 16px text keeps iOS Safari from zooming on focus. */
  .input {
    font-size: 1rem;
  }

  textarea.input {
    field-sizing: content;
    resize: vertical;
  }

  .error {
    color: var(--status-error);
    font-size: 0.8125rem;
  }
</style>
