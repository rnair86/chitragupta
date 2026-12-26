<script lang="ts">
  import { onMount, untrack } from 'svelte';
  import { goto } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { createApiClient, type DocumentView, type ProfileData } from '#lib/api/client.ts';
  import {
    browserStorage,
    dropRequest,
    newDraft,
    openDraft,
    scanDrafts
  } from '../drafts/storage.ts';
  import { watchSignOut } from '../drafts/signout.ts';
  import '../ui/notice.css';
  import Notice from '../ui/Notice.svelte';
  import {
    createDraft,
    isDirty,
    openRevision,
    redo,
    undo,
    type DraftState,
    type Edit,
    type ResumeContent
  } from './draft-state.ts';
  import {
    afterSave,
    describeUnit,
    editDraft,
    editorRows,
    hasErrors,
    introductionValues,
    isSourceConflict,
    isStaleVersion,
    titleError
  } from './editor-view.ts';
  import { isRefused, leaveRefused } from '../api/refused.svelte.ts';
  import {
    openDownload,
    requestExport,
    savedTarget,
    type ExportTarget
  } from '../documents/export.ts';
  import { isAccountRefused } from '../history/refusal.ts';
  import { documentSender, SaveController, type SaveResult } from './save-controller.ts';
  import SectionEditor from './SectionEditor.svelte';

  let {
    view = null,
    copy = false,
    profile,
    memberId,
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
    memberId: string;
    // Called as the member asks to save or to read back; returns what to run once that is done.
    onSave?: () => () => void;
    // Given for a new or copied resume: leaves for the saved document once nothing is unsaved.
    onCreated?: (documentId: string) => void;
    // Drops this editor and reads the document again.
    onReload: () => void;
    onClose: (keep: boolean) => void;
  } = $props();

  type Message = {
    kind: 'warning' | 'error';
    title: string;
    body: string;
    action?: { label: string; run: () => void };
  };

  // The editor keeps the revision it was opened on; later page data does not replace it.
  const opened = untrack(() => ({ view, copy, memberId, profile }));
  const client = createApiClient(undefined, opened.memberId);

  function open(): DraftState {
    const { view, copy, profile } = opened;
    if (!view) return createDraft(profile);
    return openRevision({
      operation: copy ? 'copy' : 'append',
      documentId: view.document.id,
      version: view.revision.version,
      content: view.revision.content as ResumeContent,
      // A copy is for another role, so it starts without the source's job description.
      jdText: copy ? '' : view.document.jd_text
    });
  }

  const initial = open();
  const context = { storage: browserStorage(), userId: opened.memberId };

  // A new or copied resume whose earlier save was never answered. Saving it again under another
  // request key could create it twice, so that request is resumed instead.
  function unconfirmed() {
    if (!onCreated) return null;
    const source = initial.sourceDocumentId;
    const filter = source
      ? ({ operation: 'copy', sourceDocumentId: source } as const)
      : ({ operation: 'create' } as const);
    const found = scanDrafts(context, filter).find(
      (record) => record.pending_request && record.base_version === initial.baseVersion
    );
    return found ? openDraft(context, found.draft_id) : null;
  }

  const resumed = untrack(unconfirmed);
  const record = resumed?.record;
  let draft = $state.raw<DraftState>(
    record ? { ...initial, draft: { ...record.content, metadata: record.metadata } } : initial
  );
  let live = $state.raw(opened.profile);

  function stored(state: DraftState) {
    const { metadata, ...content } = state.draft;
    return { metadata, content };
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
      stored(initial)
    );
  const controller = new SaveController(session, documentSender(client));

  let busy = $state(false);
  let pending = $state(controller.pending);
  let autosaveOff = $state(false);
  let status = $state('');
  let message = $state.raw<Message | null>(null);
  // A save that succeeded. `generation` is the draft's when the reply arrived, so anything typed
  // while reading the revision back, or before trying again, counts as newer.
  type Saved = {
    documentId: string;
    version: number;
    unchanged: boolean;
    generation: number;
    shown: () => void;
  };
  // Set when that revision could not be read back.
  let unread = $state.raw<Saved | null>(null);
  let typingKey: string | undefined;

  const rows = $derived(editorRows(draft, live));
  const introduction = $derived(introductionValues(draft, live));
  const dirty = $derived(isDirty(draft));
  const invalid = $derived(hasErrors(draft, rows));
  // A new or copied resume can be saved as it stands.
  const unsaved = $derived(dirty || draft.operation !== 'append');
  // A new form is not marked as wrong before the member has touched it or pressed Save.
  let attempted = $state(false);
  const showErrors = $derived(draft.operation === 'append' || dirty || attempted);
  const titleMessage = $derived(showErrors ? titleError(draft.draft.metadata.title) : undefined);
  // Set on leaving for the saved document. The new page is still loading, and the draft here
  // would create a second resume if it were sent again.
  let leftFor = $state<string | null>(null);
  // A stored request is replayed as it is, whatever is on screen now.
  const canSave = $derived(!busy && !unread && !leftFor && (pending || (unsaved && !invalid)));
  let titleInput: HTMLInputElement;
  // Set once the member has left, so a late reply cannot move them.
  let left = false;

  // Edits or an unanswered save that leaving the page would lose. `inMemory` asks only about
  // those that never reached storage.
  export function hasUnsavedEdits(inMemory = false): boolean {
    return (dirty || pending) && (!inMemory || session.unstored);
  }

  onMount(() => {
    const stop = watchSignOut(opened.memberId, () => {
      session.discard();
      onClose(false);
    });
    return () => {
      left = true;
      exportAttempt += 1;
      stop();
      controller.close();
    };
  });

  function commit(next: DraftState) {
    if (next === draft) return false;
    draft = next;
    session.edit(stored(next));
    autosaveOff = session.autosaveUnavailable;
    status = '';
    return true;
  }

  function change(edit: Edit, key?: string) {
    const merge = key !== undefined && key === typingKey;
    if (commit(editDraft(draft, edit, live, merge))) typingKey = key;
  }

  const type = (key: string, edit: Edit) => change(edit, key);

  function step(move: typeof undo) {
    typingKey = undefined;
    commit(move(draft));
  }

  // The document this new or copied resume was saved as, if it was.
  const createdId = () =>
    onCreated
      ? (leftFor ?? unread?.documentId ?? (draft.operation === 'append' ? draft.documentId : null))
      : null;

  function leaveFor(documentId: string) {
    leftFor = documentId;
    onCreated?.(documentId);
  }

  function close() {
    const id = createdId();
    if (id) return leaveFor(id);
    left = true;
    dropExport();
    onClose(dirty || pending);
  }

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

  const discardAndReload = {
    label: 'Discard Edits And Reload',
    run: () => {
      const id = createdId();
      session.discard();
      if (id) leaveFor(id);
      else onReload();
    }
  };

  async function reloadProfile(): Promise<'read' | 'refused' | 'failed'> {
    try {
      const { data, error, response } = await client.GET('/api/v1/profile');
      if (isRefused()) return 'refused';
      if (isAccountRefused(response.status, error)) {
        leaveRefused();
        return 'refused';
      }
      if (data) live = data;
      return data ? 'read' : 'failed';
    } catch {
      return 'failed';
    }
  }

  // Moves the editor onto the saved revision, which only the server has the content of.
  async function readSaved(saved: Saved) {
    unread = saved;
    const failed: Message = {
      kind: 'warning',
      title: `Saved as revision ${saved.version}`,
      body: 'The saved revision could not be read back. Try again before saving more.',
      action: { label: 'Try Again', run: () => void retryRead() }
    };
    try {
      const { data, error, response } = await client.GET('/api/v1/documents/{document_id}', {
        params: { path: { document_id: saved.documentId }, query: { version: saved.version } }
      });
      if (isRefused()) return;
      if (isAccountRefused(response.status, error)) return leaveRefused();
      if (!data) {
        message = failed;
        return;
      }
      draft = afterSave(
        draft,
        {
          documentId: saved.documentId,
          version: saved.version,
          content: data.revision.content as ResumeContent,
          jdText: data.document.jd_text
        },
        saved.unchanged && draft.draftGeneration === saved.generation
      );
      unread = null;
      message = null;
      status = isDirty(draft)
        ? `Saved as revision ${saved.version}. Your newer edits are not saved yet.`
        : `Saved as revision ${saved.version}.`;
      saved.shown();
      if (onCreated && !left && !isDirty(draft)) leaveFor(saved.documentId);
    } catch {
      message = failed;
    }
  }

  async function retryRead() {
    if (busy || !unread) return;
    busy = true;
    await readSaved({ ...unread, shown: onSave() });
    busy = false;
  }

  // Until the saved revision is read back, the draft still looks unsaved unless typed in since.
  const newerEdits = $derived(unread ? draft.draftGeneration !== unread.generation : dirty);
  // Set from a press of Download PDF until its export is answered.
  let downloading = $state(false);
  // The revision being exported, or whose export failed and can be tried again.
  let exportTarget = $state.raw<ExportTarget | null>(null);
  let exportError = $state<string | null>(null);
  // Bumped when the member leaves the export, so a late reply downloads nothing.
  let exportAttempt = 0;

  // Also called by the page, which keeps the editor when the member moves to another revision.
  export function dropExport() {
    exportAttempt += 1;
    downloading = false;
    exportTarget = null;
    exportError = null;
  }

  async function runExport(target: ExportTarget) {
    const mine = exportAttempt;
    downloading = true;
    exportTarget = target;
    exportError = null;
    const result = await requestExport(target, client);
    // A refusal counts even for an export the member has since left.
    if (result.kind === 'refused') return leaveRefused();
    // A link answered after a refusal is never redeemed.
    if (mine !== exportAttempt || isRefused()) return;
    downloading = false;
    if (result.kind === 'gate') await goto(resolve('/change-password'));
    else if (result.kind === 'failed') exportError = result.message;
    else {
      exportTarget = null;
      openDownload(result.url, hasUnsavedEdits());
    }
  }

  // Saves first if anything is unsaved, then exports the revision that save returned.
  async function downloadPdf() {
    if (busy || downloading || unread) return;
    dropExport();
    const mine = exportAttempt;
    downloading = true;
    const target = await savedTarget({
      pending: () => pending,
      dirty: () => dirty,
      stopped: () => mine !== exportAttempt || isRefused(),
      save,
      current: () => ({ documentId: draft.documentId!, version: draft.baseVersion! })
    });
    if (mine !== exportAttempt || isRefused()) return;
    if (target) await runExport(target);
    else downloading = false;
  }

  function retryExport() {
    if (!busy && !downloading && exportTarget) void runExport(exportTarget);
  }

  async function explain(
    result: SaveResult,
    shown: () => void
  ): Promise<ExportTarget | null | void> {
    if (result.kind === 'saved') {
      // A save answered after Cancel is settled, and leaves the member where they chose to go.
      if (onCreated && left) return;
      // Nothing was typed since, so the new document's own page can show what was saved.
      if (onCreated && result.unchanged) return leaveFor(result.documentId);
      await readSaved({ ...result, generation: draft.draftGeneration, shown });
      return { documentId: result.documentId, version: result.version };
    } else if (result.kind === 'missing') {
      message = {
        kind: 'warning',
        title: 'Not saved',
        body: `No longer in your profile: ${result.units
          .map((unit) => describeUnit(unit, null, rows))
          .join(', ')}. Change or uncheck them, then Save.`
      };
    } else if (result.kind === 'retained') {
      if (result.reason === 'member' || result.reason === 'signed_out') return leaveRefused();
      const body = {
        offline: 'Could not reach the server. Save again to send the same changes.',
        server: 'The server could not finish the save. Save again to send the same changes.',
        password: 'Change your password in another tab, then Save.'
      }[result.reason];
      message = { kind: 'warning', title: 'Save not confirmed', body };
    } else if (result.kind === 'rejected') {
      const { status: code, error, body } = result;
      if (isStaleVersion(code, error)) {
        message = {
          kind: 'warning',
          title: 'This resume changed elsewhere',
          body: 'A newer revision exists, so nothing was saved. Reloading drops the edits shown here.',
          action: discardAndReload
        };
      } else if (isSourceConflict(code, error)) {
        const units = (error?.details ?? [])
          .map((d) => describeUnit(d.field ?? '', body, rows))
          .join(', ');
        const profileRead = await reloadProfile();
        if (profileRead === 'refused') return;
        message = {
          kind: 'warning',
          title: 'Your profile changed',
          body:
            profileRead === 'read'
              ? `Nothing was saved. Review ${units}, then Save again.`
              : 'Nothing was saved, and your profile could not be reread. Save again to retry.'
        };
      } else {
        const details = (error?.details ?? [])
          .map((d) => `${describeUnit(d.field ?? '', body, rows)}: ${d.message}`)
          .join('. ');
        message = {
          kind: 'error',
          title: 'Not saved',
          body: details || error?.message || `The server refused the save (HTTP ${code}).`
        };
      }
    }
  }

  // Returns the revision the server confirmed, if it did.
  async function save(): Promise<ExportTarget | null> {
    attempted = true;
    if (!canSave) {
      if (titleError(draft.draft.metadata.title)) titleInput.focus();
      return null;
    }
    busy = true;
    typingKey = undefined;
    message = null;
    status = 'Saving…';
    const shown = onSave();
    const request = controller.save(draft, live);
    pending = controller.pending;
    const result = await request;
    status = '';
    autosaveOff = session.autosaveUnavailable;
    pending = controller.pending;
    const saved = await explain(result, shown);
    busy = false;
    return saved ?? null;
  }

  function pressSave() {
    if (downloading) return;
    // A press that saves nothing keeps the offer to retry the export.
    if (canSave) dropExport();
    void save();
  }

  if (resumed) {
    message = {
      kind: 'warning',
      title: 'An earlier save was not confirmed',
      body: 'It may already be in Documents. Save to send the same changes again, or discard them.'
    };
  }

  const value = (event: Event) =>
    (event.currentTarget as HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement).value;

  const metadata = (key: 'title' | 'company' | 'role' | 'jdText', event: Event) =>
    type(key, { type: 'metadata', changes: { [key]: value(event) } });
</script>

<!-- Inert once left: the next page is loading, and anything typed here would be lost with it. -->
<div class="editor" data-testid="resume-editor" inert={leftFor !== null}>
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
        value={draft.draft.metadata.title}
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
          value={draft.draft.metadata.company}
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
          value={draft.draft.metadata.role}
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
        value={draft.draft.metadata.jdText}
        oninput={(event) => metadata('jdText', event)}></textarea>
    </label>
  </section>

  <section class="panel group" aria-labelledby="introduction-heading">
    <h2 id="introduction-heading">Introduction</h2>
    <label class="field">
      <span class="field-label">Introduction</span>
      <select
        class="input"
        name="introduction"
        value={draft.draft.summaryVariantId ?? ''}
        onchange={(event) =>
          change({ type: 'summaryVariant', id: value(event) === '' ? undefined : value(event) })}
      >
        <option value="">None (profile headline only)</option>
        {#each live.basics.summary_variants as variant (variant.id)}
          <option value={variant.id}>{variant.name}</option>
        {/each}
        {#if introduction.missingVariant}
          <option value={draft.draft.summaryVariantId}>Removed from your profile</option>
        {/if}
      </select>
    </label>
    {#each ['headline', 'summary'] as const as kind (kind)}
      {const row = $derived(introduction[kind])}
      {const id = $derived(`introduction-${kind}`)}
      <div class="field">
        <div class="field-head">
          <label class="field-label" for={id}>{kind === 'headline' ? 'Headline' : 'Summary'}</label>
          {#if row.overridden}
            <button
              type="button"
              class="button button--quiet"
              aria-label="Reset {kind}"
              aria-disabled={!row.canReset}
              onclick={() => {
                if (!row.canReset) return;
                typingKey = undefined;
                change({ type: 'override', kind, value: undefined });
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
          oninput={(event) => type(id, { type: 'override', kind, value: value(event) })}></textarea>
      </div>
    {/each}
  </section>

  {#each rows as section (section.id)}
    <SectionEditor {section} onEdit={change} onType={type} />
  {/each}

  <div class="bar">
    <div class="toolbar">
      <button
        type="button"
        class="button button--quiet"
        aria-disabled={draft.past.length === 0}
        onclick={() => step(undo)}
      >
        Undo
      </button>
      <button
        type="button"
        class="button button--quiet"
        aria-disabled={draft.future.length === 0}
        onclick={() => step(redo)}
      >
        Redo
      </button>
      <span class="spacer"></span>
      <button type="button" class="button" onclick={close}>
        {onCreated ? 'Cancel' : 'Close'}
      </button>
      <button
        type="button"
        class="button button--primary"
        aria-disabled={!canSave || downloading}
        aria-busy={busy}
        onclick={pressSave}
      >
        Save
      </button>
      {#if !onCreated}
        <button
          type="button"
          class="button download"
          aria-disabled={busy || downloading || unread !== null}
          aria-busy={downloading}
          onclick={downloadPdf}
        >
          {downloading && exportTarget ? 'Preparing PDF…' : 'Download PDF'}
        </button>
      {/if}
    </div>
    <p class="field-hint" role="status" data-testid="save-status">
      {(exportTarget &&
        !(invalid && showErrors) &&
        `Saved as revision ${exportTarget.version}.${newerEdits ? ' Your newer edits are not saved yet.' : ''}`) ||
        status ||
        (invalid && showErrors
          ? 'Fix the marked fields to save.'
          : dirty
            ? 'You have unsaved changes.'
            : '')}
    </p>
    {#if message}
      <Notice
        kind={message.kind}
        testId="save-notice"
        title={message.title}
        body={message.body}
        actionLabel={message.action?.label}
        onAction={message.action?.run}
        secondaryLabel={onCreated && pending && !busy ? discardUnconfirmed.label : undefined}
        onSecondary={discardUnconfirmed.run}
      />
    {/if}
    {#if exportError}
      <Notice
        kind="error"
        testId="export-notice"
        title="PDF download failed"
        body={exportError}
        actionLabel="Retry Export"
        actionDisabled={busy}
        onAction={retryExport}
      />
    {/if}
    {#if autosaveOff}
      <Notice
        kind="warning"
        testId="autosave-off"
        title="Autosave is off"
        body="Edits and any pending retry last only while this tab stays open. Check saved revisions after reopening."
      />
    {/if}
  </div>
</div>

<style>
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
