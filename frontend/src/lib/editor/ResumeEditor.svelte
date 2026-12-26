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
    resumeUnconfirmed,
    type DraftRecord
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
    withExpectedVersion,
    type DraftState,
    type Edit,
    type ResumeContent,
    type Unit
  } from './draft-state.ts';
  import {
    afterSave,
    describeUnit,
    draftContent,
    editAll,
    editDraft,
    editorRows,
    unprovenJdText,
    hasErrors,
    introductionValues,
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
  import {
    conflictRows,
    droppedUnderSave,
    reviewRows,
    unresolvedDrops,
    type Drop,
    type ReviewRow
  } from './profile-changes.ts';
  import ProfileChangesPanel from './ProfileChangesPanel.svelte';
  import SectionEditor from './SectionEditor.svelte';
  import StaleSaveCompare from './StaleSaveCompare.svelte';

  let {
    view = null,
    copy = false,
    profile,
    memberId,
    draftId,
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
    // A stored draft picked for recovery. `view` must then be the revision it was built on.
    draftId?: string;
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
    items?: string[];
  };

  // The editor keeps the revision it was opened on; later page data does not replace it.
  const opened = untrack(() => ({ view, copy, memberId, profile, draftId }));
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
    commit(editDraft(draft, { type: 'metadata', changes: { jdText: keptJdText! } }, live));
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
      draft: { ...content, metadata },
      expectedVersion: expected_version
    };
  }

  let draft = $state.raw<DraftState>(recovered());
  let live = $state.raw(opened.profile);

  function stored(state: DraftState) {
    const { metadata, ...content } = state.draft;
    return {
      metadata,
      content,
      opened_jd_text: state.saved.metadata.jdText,
      ...(state.expectedVersion !== null && { expected_version: state.expectedVersion })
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
      stored(initial)
    );
  session.keptJdText = untrack(() => keptJdText);
  const controller = new SaveController(session, documentSender(client));

  let busy = $state(false);
  let pending = $state(controller.pending);
  let autosaveOff = $state(session.autosaveUnavailable);
  let status = $state('');
  let message = $state.raw<Message | null>(null);
  // A save that succeeded. `generation` is the draft's when the reply arrived, so anything typed
  // while reading the revision back, or before trying again, counts as newer.
  type Saved = {
    documentId: string;
    version: number;
    unchanged: boolean;
    generation: number;
    // Only the job description is still unsaved.
    jdTextLeft?: true;
    jdSent?: true;
    shown: () => void;
  };
  // Set when that revision could not be read back.
  let unread = $state.raw<Saved | null>(null);
  let typingKey: string | undefined;

  const rows = $derived(editorRows(draft, live));
  const introduction = $derived(introductionValues(draft, live));
  const changes = $derived(reviewRows(draft, live));
  // What the last save was refused for.
  let conflicts = $state.raw<ReviewRow[]>([]);
  // Highlights lost from the profile while a save was out. Saving waits for an answer on them.
  let lost = $state.raw<Drop[]>([]);
  const drops = $derived(unresolvedDrops(draft, live, lost));
  const flagged = $derived(new Set(conflicts.map((c) => c.key)));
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
  // Save waits for an answer on deleted highlights, and so does Download PDF.
  const held = $derived(drops.length > 0 && !pending);
  // A stored request is replayed as it is, whatever is on screen now.
  const canSave = $derived(
    !busy && !unread && !leftFor && (pending || (unsaved && !invalid && drops.length === 0))
  );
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

  function applyAll(edits: Edit[]) {
    typingKey = undefined;
    commit(editAll(draft, edits, live));
  }

  const take = (units: Unit[]) => applyAll(units.map((unit) => ({ type: 'refresh', ...unit })));

  const dropHighlights = () =>
    applyAll(
      drops.map(({ sectionId, entryId, highlightId }) => ({
        type: 'toggle',
        sectionId,
        entryId,
        highlightId,
        on: false
      }))
    );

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

  // A compare that is read after the member closed the editor must not open over the page.
  let closes = 0;

  function close() {
    closes += 1;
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

  // The revision the draft is built on, which a stale save keeps the template and theme of.
  let base = $state.raw(opened.view?.revision);
  // The newer head a save was refused for, while its comparison is open.
  let latest = $state.raw<DocumentView | null>(null);

  // Only the newest read may open the comparison, and a save retires any still out.
  let reads = 0;

  async function compareLatest() {
    const read = ++reads;
    const asked = closes;
    const failed: Message = {
      kind: 'warning',
      title: 'This resume changed elsewhere',
      body: 'Nothing was saved, and the newer revision could not be read.',
      action: { label: 'Try Again', run: () => void compareLatest() }
    };
    try {
      const { data, error, response } = await client.GET('/api/v1/documents/{document_id}', {
        params: { path: { document_id: draft.documentId! } }
      });
      if (isRefused()) return;
      if (isAccountRefused(response.status, error)) return leaveRefused();
      if (read !== reads) return;
      if (!data) {
        message = failed;
        return;
      }
      message = {
        kind: 'warning',
        title: 'This resume changed elsewhere',
        body: `Revision ${data.document.version} is newer than your draft, so nothing was saved.`,
        action: { label: 'Compare', run: () => void compareLatest() }
      };
      if (closes === asked) latest = data;
    } catch {
      if (read === reads) message = failed;
    }
  }

  function saveMine() {
    const head = latest!.document.version;
    latest = null;
    draft = withExpectedVersion(draft, head);
    session.edit(stored(draft));
    pressSave();
  }

  function discardMine() {
    const id = createdId();
    latest = null;
    session.discardWithOriginal();
    if (id) leaveFor(id);
    else onReload();
  }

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
      const untyped = draft.draftGeneration === saved.generation;
      const jdTextLeft = untyped && saved.jdTextLeft;
      const { jdText } = draft.draft.metadata;
      draft = afterSave(
        draft,
        {
          documentId: saved.documentId,
          version: saved.version,
          content: data.revision.content as ResumeContent,
          jdText: data.document.jd_text,
          jdSent: saved.jdSent
        },
        Boolean(untyped && (saved.unchanged || jdTextLeft))
      );
      base = data.revision;
      if (jdTextLeft) {
        draft = editDraft(draft, { type: 'metadata', changes: { jdText } }, live);
      }
      // Stored again against the revision just read, so a reload recovers only what is unsaved.
      if (isDirty(draft)) session.edit(stored(draft));
      unread = null;
      message = null;
      const leftOver = jdTextLeft ? 'job description change is' : 'newer edits are';
      status = isDirty(draft)
        ? `Saved as revision ${saved.version}. Your ${leftOver} not saved yet.`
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
    if (busy || downloading || unread || held) return;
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
    } else if (result.kind === 'conflict') {
      const { fields, body } = result;
      // Named before the reread, while the rows still show what was sent.
      const names = new Map(fields.map((f) => [f, describeUnit(f, body, rows)]));
      const profileRead = await reloadProfile();
      if (profileRead === 'refused') return;
      const read = profileRead === 'read';
      if (read) {
        conflicts = conflictRows(body, live, fields, (f) => names.get(f)!);
        const found = droppedUnderSave(body, live, (f) => describeUnit(f, body, rows));
        const again = new Set(found.map((d) => d.highlightId));
        lost = [...lost.filter((d) => !again.has(d.highlightId)), ...found];
      }
      message = {
        kind: 'warning',
        title: 'Your profile changed',
        body: read
          ? 'Nothing was saved. Review these items, then Save again, or uncheck them.'
          : 'Nothing was saved, and your profile could not be reread. Save again to retry.',
        items: [...names.values()]
      };
    } else if (result.kind === 'rejected') {
      const { status: code, error, body } = result;
      if (isStaleVersion(code, error)) await compareLatest();
      else {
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
    reads += 1;
    typingKey = undefined;
    message = null;
    conflicts = [];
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

  if (untrack(() => opened.draftId) && !resumed) {
    message = {
      kind: 'warning',
      title: 'Draft not opened',
      body: 'It changed or was removed in another tab. Reload to see the current drafts.'
    };
  } else if (unanswered?.moved) {
    message = {
      kind: 'warning',
      title: 'An earlier save changed in another tab',
      body: 'Check Documents before saving this one, so it is not created twice.'
    };
  } else if (record?.pending_request) {
    message = {
      kind: 'warning',
      title: 'An earlier save was not confirmed',
      body: untrack(() => onCreated)
        ? 'It may already be in Documents. Save to send the same changes again, or discard them.'
        : 'It may already be saved. Save to send the same changes again.'
    };
  }

  const value = (event: Event) =>
    (event.currentTarget as HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement).value;

  const metadata = (key: 'title' | 'company' | 'role' | 'jdText', event: Event) =>
    type(key, { type: 'metadata', changes: { [key]: value(event) } });
</script>

<!-- Inert once left: the next page is loading, and anything typed here would be lost with it. -->
<div class="editor" data-testid="resume-editor" inert={leftFor !== null}>
  <ProfileChangesPanel {changes} {conflicts} {drops} onTake={take} onDrop={dropHighlights} />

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
    <SectionEditor {section} {flagged} onEdit={change} onType={type} />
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
          aria-disabled={busy || downloading || unread !== null || held}
          aria-busy={downloading}
          onclick={downloadPdf}
        >
          {downloading && exportTarget ? 'Preparing PDF…' : 'Download PDF'}
        </button>
      {/if}
    </div>
    <p class="field-hint" role="status" data-testid="save-status">
      {(exportTarget &&
        drops.length === 0 &&
        !(invalid && showErrors) &&
        `Saved as revision ${exportTarget.version}.${newerEdits ? ' Your newer edits are not saved yet.' : ''}`) ||
        status ||
        (drops.length > 0
          ? 'Resolve the deleted highlights to save.'
          : invalid && showErrors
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
      >
        {#if message.items}
          <ul class="conflicts">
            <!-- Keyed by place: two entries can share a name. -->
            {#each message.items as item, i (i)}<li>{item}</li>{/each}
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
        actionDisabled={busy}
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

{#if latest}
  <StaleSaveCompare
    {latest}
    draft={{
      content_schema_version: 1,
      content: draftContent(draft, live),
      template: base?.template ?? latest.revision.template,
      theme: base ? base.theme : latest.revision.theme
    }}
    baseVersion={draft.baseVersion!}
    jdEdited={draft.draft.metadata.jdText !== draft.saved.metadata.jdText}
    {busy}
    onSaveMine={saveMine}
    onDiscard={discardMine}
    onClose={() => (latest = null)}
  />
{/if}

<style>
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
