<script lang="ts">
  import { onMount, untrack } from 'svelte';
  import {
    MEMBER_CONFLICT_NOTICE,
    createApiClient,
    isMemberConflict,
    type DocumentView,
    type ProfileData
  } from '#lib/api/client.ts';
  import { browserStorage, newDraft } from '../drafts/storage.ts';
  import { watchSignOut } from '../drafts/signout.ts';
  import '../ui/notice.css';
  import Notice from '../ui/Notice.svelte';
  import {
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
  import { documentSender, SaveController, type SaveResult } from './save-controller.ts';
  import SectionEditor from './SectionEditor.svelte';

  let {
    view,
    profile,
    memberId,
    onSave,
    onReload,
    onClose
  }: {
    view: DocumentView;
    profile: ProfileData;
    memberId: string;
    // Called as the member asks to save or to read back; returns what to run once that is done.
    onSave: () => () => void;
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
  const opened = untrack(() => ({ view, memberId, profile }));
  const client = createApiClient(undefined, opened.memberId);

  let draft = $state.raw<DraftState>(
    openRevision({
      operation: 'append',
      documentId: opened.view.document.id,
      version: opened.view.revision.version,
      content: opened.view.revision.content as ResumeContent,
      jdText: opened.view.document.jd_text
    })
  );
  let live = $state.raw(opened.profile);

  function stored(state: DraftState) {
    const { metadata, ...content } = state.draft;
    return { metadata, content };
  }

  const session = untrack(() =>
    newDraft(
      { storage: browserStorage(), userId: opened.memberId },
      {
        operation: 'append',
        document_id: opened.view.document.id,
        source_document_id: null,
        base_version: opened.view.revision.version,
        expected_version: opened.view.revision.version
      },
      stored(draft)
    )
  );
  const controller = new SaveController(session, documentSender(client));

  let busy = $state(false);
  let pending = $state(false);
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
  const titleMessage = $derived(titleError(draft.draft.metadata.title));
  // A stored request is replayed as it is, whatever is on screen now.
  const canSave = $derived(!busy && !unread && (pending || (dirty && !invalid)));

  // Edits or an unanswered save that leaving the page would lose. `inMemory` asks only about
  // those that never reached storage.
  export function hasUnsavedEdits(inMemory = false): boolean {
    if (!dirty && !pending) return false;
    // Once another account is signed in, leaving must take this member's resume off the screen,
    // unless the draft exists nowhere else.
    return session.unstored || (!inMemory && message !== memberMessage);
  }

  onMount(() => {
    const stop = watchSignOut(opened.memberId, () => {
      session.discard();
      onClose(false);
    });
    return () => {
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

  const discardAndReload = {
    label: 'Discard Edits And Reload',
    run: () => {
      session.discard();
      onReload();
    }
  };

  const memberMessage: Message = {
    kind: 'error',
    title: 'Not saved',
    body: MEMBER_CONFLICT_NOTICE,
    action: { label: 'Reload', run: () => window.location.reload() }
  };

  async function reloadProfile(): Promise<'read' | 'member' | 'failed'> {
    try {
      const { data, error, response } = await client.GET('/api/v1/profile');
      if (isMemberConflict(response.status, error)) {
        message = memberMessage;
        return 'member';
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
      if (isMemberConflict(response.status, error)) {
        message = memberMessage;
        return;
      }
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

  async function explain(result: SaveResult, shown: () => void) {
    if (result.kind === 'saved') {
      await readSaved({ ...result, generation: draft.draftGeneration, shown });
    } else if (result.kind === 'missing') {
      message = {
        kind: 'warning',
        title: 'Not saved',
        body: `No longer in your profile: ${result.units
          .map((unit) => describeUnit(unit, null, rows))
          .join(', ')}. Change or uncheck them, then Save.`
      };
    } else if (result.kind === 'retained') {
      if (result.reason === 'member') {
        message = memberMessage;
        return;
      }
      const body = {
        offline: 'Could not reach the server. Save again to send the same changes.',
        server: 'The server could not finish the save. Save again to send the same changes.',
        signed_out: 'Your session has ended. Sign in again in another tab, then Save.',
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
        if (profileRead === 'member') return;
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

  async function save() {
    if (!canSave) return;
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
    await explain(result, shown);
    busy = false;
  }

  const value = (event: Event) =>
    (event.currentTarget as HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement).value;

  const metadata = (key: 'title' | 'company' | 'role' | 'jdText', event: Event) =>
    type(key, { type: 'metadata', changes: { [key]: value(event) } });
</script>

<div class="editor" data-testid="resume-editor">
  <section class="panel group" aria-labelledby="details-heading">
    <h2 id="details-heading">Details</h2>
    <label class="field">
      <span class="field-label">Title</span>
      <input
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
      <button type="button" class="button" onclick={() => onClose(dirty || pending)}>Close</button>
      <button
        type="button"
        class="button button--primary"
        aria-disabled={!canSave}
        aria-busy={busy}
        onclick={save}
      >
        Save
      </button>
    </div>
    <p class="field-hint" role="status" data-testid="save-status">
      {status ||
        (invalid ? 'Fix the marked fields to save.' : dirty ? 'You have unsaved changes.' : '')}
    </p>
    {#if message}
      <Notice
        kind={message.kind}
        testId="save-notice"
        title={message.title}
        body={message.body}
        actionLabel={message.action?.label}
        onAction={message.action?.run}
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
