// Owns the resume editor's draft state, edits, saves and saved-revision read-back.
// No DOM access here; the component supplies callbacks for focus and exports.
import { SvelteMap, SvelteSet } from 'svelte/reactivity';
import type { ApiClient, DocumentView, ProfileData } from '#lib/api/client.ts';
import { isRefused } from '#lib/api/refused.svelte.ts';
import type { ExportTarget } from '../documents/export.ts';
import { randomId, type DraftSession } from '../drafts/storage.ts';
import {
  isDirty,
  withExpectedVersion,
  type DraftState,
  type Edit,
  type PartialTheme,
  type ResumeContent,
  type undo
} from './draft-state.ts';
import {
  afterSave,
  describeUnit,
  editAll,
  editDraft,
  editorRows,
  hasErrors,
  isStaleVersion,
  titleError
} from './editor-view.ts';
import {
  conflictRows,
  droppedUnderSave,
  unresolvedDrops,
  type Drop,
  type ReviewRow
} from './profile-changes.ts';
import {
  buildPreviewRequest,
  type PreviewBody,
  type PreviewResult,
  type SaveBody
} from './request-builder.ts';
import type { SaveController, SaveResult } from './save-controller.ts';
import {
  compareReadyMessage,
  compareUnreadMessage,
  profileConflictMessage,
  missingUnitsMessage,
  readSavedFailedMessage,
  rejectedSaveMessage,
  retainedSaveMessage,
  savedStatus,
  type Message
} from './save-messages.ts';

// A save that succeeded. `generation` is the draft's when the reply arrived, so anything typed
// while reading the revision back, or before trying again, counts as newer.
export type Saved = {
  documentId: string;
  version: number;
  unchanged: boolean;
  generation: number;
  // Only the job description is still unsaved.
  jdTextLeft?: true;
  jdSent?: true;
  shown: () => void;
};

export type EditorControllerDeps = {
  // Must come from createMemberClient for the draft's owner; it acts on a refusal.
  client: ApiClient;
  session: DraftSession;
  saveController: SaveController;
  initialDraft: DraftState;
  profile: ProfileData;
  baseRevision: DocumentView['revision'] | undefined;
  initialMessage: Message | null;
  onSave: () => () => void;
  onCreated?: (documentId: string) => void;
  onClose: (keep: boolean) => void;
  focusTitle: () => void;
  exporting: () => boolean;
  dropExport: () => void;
  onReload: () => void;
};

export function storedDraft(state: DraftState) {
  const { metadata, ...content } = state.draft;
  return {
    metadata,
    content,
    opened_jd_text: state.saved.metadata.jdText,
    ...(state.expectedVersion !== null && { expected_version: state.expectedVersion })
  };
}

export function createEditorController(deps: EditorControllerDeps) {
  // One per open editor, so a newer preview cancels only this tab's older one (rest-routes.md 11.1).
  const previewId = randomId();
  let latest = $state.raw<DocumentView | null>(null);
  let reads = 0;
  let closes = 0;
  let draft = $state.raw<DraftState>(deps.initialDraft);
  let live = $state.raw<ProfileData>(deps.profile);
  // The revision the draft is built on, which a stale save keeps the template and theme of.
  let base = $state.raw<DocumentView['revision'] | undefined>(deps.baseRevision);
  let message = $state.raw<Message | null>(deps.initialMessage);
  let status = $state('');
  let busy = $state(false);
  let pending = $state(deps.saveController.pending);
  let autosaveOff = $state(deps.session.autosaveUnavailable);
  // Set when a saved revision could not be read back.
  let unread = $state.raw<Saved | null>(null);
  // Set on leaving for the saved document. The new page is still loading, and the draft here
  // would create a second resume if it were sent again.
  let leftFor = $state<string | null>(null);
  // Set once the member has left, so a late reply cannot move them.
  let left = false;
  // A new form is not marked as wrong before the member has touched it or pressed Save.
  let attempted = $state(false);
  let typingKey: string | undefined;
  // What the last save was refused for.
  let conflicts = $state.raw<ReviewRow[]>([]);
  // Highlights lost from the profile while a save was out. Saving waits for an answer on them.
  let lost = $state.raw<Drop[]>([]);

  const rows = $derived(editorRows(draft, live));
  const drops = $derived(unresolvedDrops(draft, live, lost));
  const dirty = $derived(isDirty(draft));
  const invalid = $derived(hasErrors(draft, rows));
  // A new or copied resume can be saved as it stands.
  const unsaved = $derived(dirty || draft.operation !== 'append');
  // Save waits for an answer on deleted highlights, and so does Download PDF.
  const held = $derived(drops.length > 0 && !pending);
  const showErrors = $derived(draft.operation === 'append' || dirty || attempted);
  // A stored request is replayed as it is, whatever is on screen now.
  const canSave = $derived(
    !busy && !unread && !leftFor && (pending || (unsaved && !invalid && drops.length === 0))
  );
  // Until the saved revision is read back, the draft still looks unsaved unless typed in since.
  const newerEdits = $derived(unread ? draft.draftGeneration !== unread.generation : dirty);

  function commit(next: DraftState): boolean {
    if (next === draft) return false;
    draft = next;
    deps.session.edit(storedDraft(next));
    autosaveOff = deps.session.autosaveUnavailable;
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

  function resetOverride(kind: 'headline' | 'summary') {
    typingKey = undefined;
    change({ type: 'override', kind, value: undefined });
  }

  function useKeptJdText(jdText: string) {
    commit(editDraft(draft, { type: 'metadata', changes: { jdText } }, live));
  }

  function step(move: typeof undo) {
    typingKey = undefined;
    commit(move(draft));
  }

  // The document this new or copied resume was saved as, if it was.
  const createdId = () =>
    deps.onCreated
      ? (leftFor ?? unread?.documentId ?? (draft.operation === 'append' ? draft.documentId : null))
      : null;

  function leaveFor(documentId: string) {
    leftFor = documentId;
    deps.onCreated?.(documentId);
  }

  function close() {
    closes += 1;
    const id = createdId();
    if (id) return leaveFor(id);
    left = true;
    deps.dropExport();
    deps.onClose(dirty || pending);
  }

  function destroy() {
    left = true;
    deps.saveController.close();
  }

  // Moves the editor onto the saved revision, which only the server has the content of.
  async function readSaved(saved: Saved) {
    unread = saved;
    const failed = readSavedFailedMessage(saved.version, () => void retryRead());
    try {
      const { data } = await deps.client.GET('/api/v1/documents/{document_id}', {
        params: { path: { document_id: saved.documentId }, query: { version: saved.version } }
      });
      if (isRefused()) return;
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
          themeOverrides: data.revision.theme_overrides as PartialTheme,
          templateVersion: data.revision.template.version,
          jdSent: saved.jdSent
        },
        Boolean(untyped && (saved.unchanged || jdTextLeft))
      );
      base = data.revision;
      if (jdTextLeft) {
        draft = editDraft(draft, { type: 'metadata', changes: { jdText } }, live);
      }
      // Stored again against the revision just read, so a reload recovers only what is unsaved.
      if (isDirty(draft)) deps.session.edit(storedDraft(draft));
      unread = null;
      message = null;
      status = savedStatus(
        saved.version,
        isDirty(draft) ? (jdTextLeft ? 'jdText' : 'edits') : null
      );
      saved.shown();
      if (deps.onCreated && !left && !isDirty(draft)) leaveFor(saved.documentId);
    } catch {
      message = failed;
    }
  }

  async function retryRead() {
    if (busy || !unread) return;
    busy = true;
    await readSaved({ ...unread, shown: deps.onSave() });
    busy = false;
  }

  async function explain(
    result: SaveResult,
    shown: () => void
  ): Promise<ExportTarget | null | void> {
    if (result.kind === 'saved') {
      // A save answered after Cancel is settled, and leaves the member where they chose to go.
      if (deps.onCreated && left) return;
      // Nothing was typed since, so the new document's own page can show what was saved.
      if (deps.onCreated && result.unchanged) return leaveFor(result.documentId);
      await readSaved({ ...result, generation: draft.draftGeneration, shown });
      return { documentId: result.documentId, version: result.version };
    } else if (result.kind === 'missing') {
      message = missingUnitsMessage(result.units.map((unit) => describeUnit(unit, null, rows)));
    } else if (result.kind === 'retained') {
      if (result.reason === 'member' || result.reason === 'signed_out') return;
      message = retainedSaveMessage(result.reason);
    } else if (result.kind === 'conflict') {
      await handleConflict(result);
    } else if (result.kind === 'rejected') {
      const { status: code, error, body } = result;
      if (isStaleVersion(code, error)) await compareLatest();
      else {
        const details = (error?.details ?? []).map((d) => ({
          name: describeUnit(d.field ?? '', body, rows),
          message: d.message
        }));
        message = rejectedSaveMessage(details, error?.message, code);
      }
    }
  }

  // Returns the revision the server confirmed, if it did.
  async function save(): Promise<ExportTarget | null> {
    attempted = true;
    if (!canSave) {
      if (titleError(draft.draft.metadata.title)) deps.focusTitle();
      return null;
    }
    busy = true;
    reads += 1;
    typingKey = undefined;
    message = null;
    conflicts = [];
    status = 'Saving…';
    const shown = deps.onSave();
    const request = deps.saveController.save(draft, live);
    pending = deps.saveController.pending;
    const result = await request;
    status = '';
    autosaveOff = deps.session.autosaveUnavailable;
    pending = deps.saveController.pending;
    const saved = await explain(result, shown);
    busy = false;
    return saved ?? null;
  }

  function pressSave() {
    if (deps.exporting()) return;
    // A press that saves nothing keeps the offer to retry the export.
    if (canSave) deps.dropExport();
    void save();
  }

  async function compareLatest() {
    const read = ++reads;
    const asked = closes;
    const failed = compareUnreadMessage(() => void compareLatest());
    try {
      const { data } = await deps.client.GET('/api/v1/documents/{document_id}', {
        params: { path: { document_id: draft.documentId! } }
      });
      if (isRefused()) return;
      if (read !== reads) return;
      if (!data) {
        message = failed;
        return;
      }
      message = compareReadyMessage(data.document.version, () => void compareLatest());
      if (closes === asked) latest = data;
    } catch {
      if (!isRefused() && read === reads) message = failed;
    }
  }

  function saveMine() {
    const head = latest!.document.version;
    latest = null;
    draft = withExpectedVersion(draft, head);
    deps.session.edit(storedDraft(draft));
    pressSave();
  }

  function discardMine() {
    const id = createdId();
    latest = null;
    deps.session.discardWithOriginal();
    if (id) leaveFor(id);
    else deps.onReload();
  }

  async function reloadProfile(): Promise<'read' | 'refused' | 'failed'> {
    try {
      const { data } = await deps.client.GET('/api/v1/profile');
      if (isRefused()) return 'refused';
      if (data) live = data;
      return data ? 'read' : 'failed';
    } catch {
      return isRefused() ? 'refused' : 'failed';
    }
  }

  // Rereads the profile and lists what changed under a request that was refused for it. Returns
  // the changed units by name, or null if the member was refused.
  async function absorbConflict(fields: string[], body: Pick<SaveBody, 'content'>) {
    // Named before the reread, while the rows still show what was sent.
    const names = new SvelteMap(fields.map((f) => [f, describeUnit(f, body, rows)]));
    const profileRead = await reloadProfile();
    if (profileRead === 'refused') return null;
    const read = profileRead === 'read';
    if (read) {
      const nextConflicts = conflictRows(body, live, fields, (f) => names.get(f)!);
      const found = droppedUnderSave(body, live, (f) => describeUnit(f, body, rows));
      const again = new SvelteSet(found.map((d) => d.highlightId));
      const nextLost = [...lost.filter((d) => !again.has(d.highlightId)), ...found];
      conflicts = nextConflicts;
      lost = nextLost;
    }
    return { read, names: [...names.values()] };
  }

  async function handleConflict({ fields, body }: Extract<SaveResult, { kind: 'conflict' }>) {
    const found = await absorbConflict(fields, body);
    if (found) message = profileConflictMessage(found.read, found.names);
  }

  // The same for a refused preview, which saved nothing and so leaves the save notice alone.
  async function previewConflict(fields: string[], body: PreviewBody): Promise<string[] | null> {
    const found = await absorbConflict(fields, body);
    return found?.read ? found.names : null;
  }

  function buildPreviewBody(opts?: { templateVersion?: number; draftId?: string }): PreviewResult {
    return buildPreviewRequest(draft, live, opts?.draftId ?? previewId, opts);
  }

  function dismissLatest() {
    latest = null;
  }

  return {
    get latest() {
      return latest;
    },
    get draft() {
      return draft;
    },
    get live() {
      return live;
    },
    get base() {
      return base;
    },
    get message() {
      return message;
    },
    get status() {
      return status;
    },
    get busy() {
      return busy;
    },
    get pending() {
      return pending;
    },
    get autosaveOff() {
      return autosaveOff;
    },
    get unread() {
      return unread;
    },
    get leftFor() {
      return leftFor;
    },
    get left() {
      return left;
    },
    get attempted() {
      return attempted;
    },
    get typingKey() {
      return typingKey;
    },
    get conflicts() {
      return conflicts;
    },
    get lost() {
      return lost;
    },
    get rows() {
      return rows;
    },
    get drops() {
      return drops;
    },
    get dirty() {
      return dirty;
    },
    get invalid() {
      return invalid;
    },
    get unsaved() {
      return unsaved;
    },
    get held() {
      return held;
    },
    get showErrors() {
      return showErrors;
    },
    get canSave() {
      return canSave;
    },
    get newerEdits() {
      return newerEdits;
    },
    commit,
    change,
    type,
    applyAll,
    resetOverride,
    useKeptJdText,
    step,
    save,
    pressSave,
    explain,
    readSaved,
    buildPreviewBody,
    previewConflict,
    retryRead,
    createdId,
    leaveFor,
    close,
    destroy,
    compareLatest,
    saveMine,
    discardMine,
    reloadProfile,
    dismissLatest
  };
}
