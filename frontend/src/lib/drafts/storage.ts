// Unsaved editor drafts in localStorage (rest-routes.md 10.7). Plain HTTP has no navigator.locks,
// so a tab only writes keys it owns and checks the sign-out marker on both sides of every write.
import { isMemberConflict, isPasswordChangeGate, type ApiError } from '#lib/api/client.ts';
import type { Draft, Metadata, Operation } from '../editor/draft-state.ts';
import type { SaveBody } from '../editor/request-builder.ts';
import { canonical } from '../history/diff.ts';

export type DraftStorage = Pick<Storage, 'getItem' | 'setItem' | 'removeItem' | 'key' | 'length'>;

// Drafts stored before theme editing hold neither theme key.
export type StoredContent = Omit<Draft, 'metadata' | 'themeOverrides'> &
  Partial<Pick<Draft, 'themeOverrides'>>;

export type PendingRequest = {
  operation: Operation;
  // "" for create, the document the route names otherwise (rest-routes.md 10.2).
  target: string;
  body: SaveBody;
  draft_generation: number;
  // A stale save cannot carry the job description, so the draft must outlive it.
  unsaved_jd_text?: boolean;
};

export type DraftSource = {
  operation: Operation;
  document_id: string | null;
  source_document_id: string | null;
  base_version: number | null;
  expected_version: number | null;
};

// The stored draft over the one just opened. A key it does not hold was never edited, so it keeps
// the opened revision's value: `{}` there would read as the member clearing the theme.
export function restoreDraft(opened: Draft, content: StoredContent, metadata: Metadata): Draft {
  return { ...opened, ...content, metadata };
}

// The original as it was at Open. updated_at moves on every write by its tab, so a save started
// there since shows even after it has settled and left no pending_request.
type RecoveredFrom = Pick<
  DraftRecord,
  'draft_id' | 'writer_tab_id' | 'draft_generation' | 'updated_at'
>;

export type DraftRecord = DraftSource & {
  schema_version: 1;
  draft_id: string;
  user_id: string;
  writer_tab_id: string;
  claimed_at: string;
  signout_epoch: string | null;
  draft_generation: number;
  updated_at: string;
  metadata: Metadata;
  content: StoredContent;
  // The job description an append was opened with, so an edit to it can be told from the head's
  // having moved on.
  opened_jd_text?: string;
  pending_request: PendingRequest | null;
  recovered_from?: RecoveredFrom;
};

export type TabContext = {
  storage: DraftStorage | null;
  userId: string;
  writerTabId?: string;
  page?: PageDrafts;
};

// The sessions this page holds. Storage cannot show a draft it refused, so sign out looks here too.
export type PageDrafts = Set<DraftSession>;
export const pageDrafts: PageDrafts = new Set();

export type SaveOutcome = {
  // null when no response arrived.
  status: number | null;
  error?: ApiError;
  data?: { document: { id: string }; revision: { version: number } };
};

export type DraftChanges = Pick<DraftRecord, 'metadata' | 'content' | 'opened_jd_text'> & {
  expected_version?: number;
};

export type Settlement = 'ignored' | 'retained' | 'saved' | 'rejected';

export function randomId(): string {
  const bytes = crypto.getRandomValues(new Uint8Array(16));
  return Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('');
}

// In memory only: sessionStorage is cloned when a tab is duplicated.
const pageWriterTabId = randomId();

export const draftPrefix = (userId: string) => `chitragupta.draft.${userId}.`;
export const signOutKey = (userId: string) => `chitragupta.signout.${userId}`;

// Reading window.localStorage itself throws when the browser blocks storage.
export function browserStorage(): DraftStorage | null {
  try {
    return window.localStorage;
  } catch (error) {
    ignoreBlocked(error);
    return null;
  }
}

export function ignoreBlocked(error: unknown): void {
  const name = error instanceof DOMException ? error.name : '';
  if (name !== 'QuotaExceededError' && name !== 'SecurityError') throw error;
}

export function draftKeys(storage: DraftStorage, userId: string): string[] {
  const prefix = draftPrefix(userId);
  const keys: string[] = [];
  for (let i = 0; i < storage.length; i++) {
    const key = storage.key(i);
    if (key?.startsWith(prefix)) keys.push(key);
  }
  return keys;
}

// Stored text is outside input: anything that is not this member's version 1 record is skipped.
function readRecord(storage: DraftStorage, userId: string, draftId: string): DraftRecord | null {
  const raw = storage.getItem(draftPrefix(userId) + draftId);
  if (raw === null) return null;
  try {
    const record = JSON.parse(raw) as DraftRecord | null;
    const valid =
      record?.schema_version === 1 &&
      record.user_id === userId &&
      record.draft_id === draftId &&
      typeof record.metadata?.title === 'string' &&
      typeof record.updated_at === 'string' &&
      Array.isArray(record.content?.sections);
    return valid ? record : null;
  } catch {
    return null;
  }
}

export type RecoveryFilter =
  | { operation: 'append'; documentId: string }
  | { operation: 'copy'; sourceDocumentId?: string }
  | { operation: 'create' };

function matches(record: DraftRecord, filter: RecoveryFilter): boolean {
  if (record.operation !== filter.operation) return false;
  if (filter.operation === 'append') return record.document_id === filter.documentId;
  if (filter.operation === 'copy') {
    return (
      filter.sourceDocumentId === undefined || record.source_document_id === filter.sourceDocumentId
    );
  }
  return true;
}

// The member's drafts for the recovery picker, newest first. Records from before the last sign out
// are deleted on the way.
export function scanDrafts(context: TabContext, filter: RecoveryFilter): DraftRecord[] {
  const { storage, userId } = context;
  if (!storage) return [];
  const found: DraftRecord[] = [];
  try {
    const epoch = storage.getItem(signOutKey(userId));
    for (const key of draftKeys(storage, userId)) {
      const record = readRecord(storage, userId, key.slice(draftPrefix(userId).length));
      if (!record) continue;
      if (record.signout_epoch !== epoch) storage.removeItem(key);
      else if (matches(record, filter)) found.push(record);
    }
  } catch (error) {
    ignoreBlocked(error);
  }
  return found.sort((a, b) => b.updated_at.localeCompare(a.updated_at));
}

// A new or copied resume whose save was never answered, which the editor resumes on its own.
export function unconfirmedDraft(
  context: TabContext,
  sourceDocumentId: string | null,
  baseVersion: number | null
): DraftRecord | undefined {
  const filter: RecoveryFilter = sourceDocumentId
    ? { operation: 'copy', sourceDocumentId }
    : { operation: 'create' };
  return scanDrafts(context, filter).find(
    (record) => record.pending_request && record.base_version === baseVersion
  );
}

type Written = Pick<DraftRecord, 'writer_tab_id' | 'draft_generation' | 'updated_at'>;

const sameWrite = (stored: DraftRecord, seen: Written) =>
  stored.writer_tab_id === seen.writer_tab_id &&
  stored.draft_generation === seen.draft_generation &&
  stored.updated_at === seen.updated_at;

// Forks the unconfirmed draft. `moved` says another tab saved or dropped it first, so sending from
// here could create the resume twice.
export function resumeUnconfirmed(
  context: TabContext,
  sourceDocumentId: string | null,
  baseVersion: number | null
): { session: DraftSession | null; moved: boolean } {
  const found = unconfirmedDraft(context, sourceDocumentId, baseVersion);
  if (!found) return { session: null, moved: false };
  const session = openDraft(
    context,
    found.draft_id,
    (record) =>
      record.pending_request !== null &&
      record.operation === found.operation &&
      record.base_version === baseVersion &&
      record.source_document_id === sourceDocumentId
  );
  return { session, moved: session === null };
}

// The picker's Discard. False when the draft was written since it was listed, and so was kept.
export function discardDraft(context: TabContext, listed: DraftRecord): boolean {
  const { storage, userId } = context;
  try {
    if (!storage) return true;
    const stored = readRecord(storage, userId, listed.draft_id);
    if (stored && !sameWrite(stored, listed)) return false;
    storage.removeItem(draftPrefix(userId) + listed.draft_id);
  } catch (error) {
    ignoreBlocked(error);
  }
  return true;
}

// Removes the stored copies of one request, which resuming it leaves behind. `keep` spares a copy.
export function dropRequest(
  context: TabContext,
  requestKey: string,
  keep: (record: DraftRecord) => boolean = () => false
): void {
  const { storage, userId } = context;
  if (!storage) return;
  try {
    for (const key of draftKeys(storage, userId)) {
      const record = readRecord(storage, userId, key.slice(draftPrefix(userId).length));
      if (record?.pending_request?.body.request_key === requestKey && !keep(record)) {
        storage.removeItem(key);
      }
    }
  } catch (error) {
    ignoreBlocked(error);
  }
}

// One tab's editing session on one draft. The record in memory is the truth; storage is a copy of
// it that can be refused at any time.
export class DraftSession {
  autosaveUnavailable = false;
  // A job description the editor offered beside the draft. Until a save carries it, the draft this
  // one was recovered from is its only stored copy.
  keptJdText: string | null = null;
  #storage: DraftStorage | null;
  #record: DraftRecord | null;
  #attempt = 0;
  // Set by a clean save: nothing is unsaved until something changes.
  #clean = false;
  #page: PageDrafts;

  constructor(storage: DraftStorage | null, record: DraftRecord, page: PageDrafts = pageDrafts) {
    this.#storage = storage;
    this.#record = record;
    this.#page = page;
    page.add(this);
  }

  // Unsaved work that may exist in memory alone.
  get unstored(): boolean {
    return this.#record !== null && !this.#clean && this.autosaveUnavailable;
  }

  // The editor calls this when it closes: the stored draft stays, the in-memory one is gone.
  release(): void {
    this.#page.delete(this);
  }

  // Null once the draft was discarded, by the member or by a sign out.
  get record(): DraftRecord | null {
    return this.#record;
  }

  // Every local edit, including undo and redo.
  edit(changes: DraftChanges): void {
    if (!this.#record) return;
    if (this.#clean && sameAsSaved(this.#record, changes)) return;
    this.#clean = false;
    this.#record = {
      ...this.#record,
      ...changes,
      draft_generation: this.#record.draft_generation + 1
    };
    this.write();
  }

  // Stores the request before it is sent. While one is pending it is returned unchanged, so it is
  // replayed exactly before any newer save.
  beginSave(
    request: Omit<PendingRequest, 'draft_generation'>
  ): { attemptId: number; request: PendingRequest } | null {
    if (!this.#record) return null;
    const pending = this.#record.pending_request ?? {
      ...request,
      draft_generation: this.#record.draft_generation
    };
    this.#record = { ...this.#record, pending_request: pending };
    this.#clean = false;
    this.write();
    return this.#record ? { attemptId: ++this.#attempt, request: pending } : null;
  }

  settle(attemptId: number, outcome: SaveOutcome): Settlement {
    const pending = this.#record?.pending_request;
    if (!this.#record || !pending || attemptId !== this.#attempt || this.#signedOut()) {
      return 'ignored';
    }
    const { status, error, data } = outcome;
    if ((status === 200 || status === 201) && data) {
      this.#dropCopies(pending);
      this.#saved(pending, data);
      return 'saved';
    }
    const rejected =
      status !== null &&
      status >= 400 &&
      status < 500 &&
      status !== 401 &&
      !isPasswordChangeGate(status, error) &&
      !isMemberConflict(status, error);
    if (!rejected) return 'retained';
    this.#dropCopies(pending);
    this.#record = { ...this.#record, pending_request: null };
    this.write();
    return 'rejected';
  }

  // An answered create or copy needs no other copy asking to send it again. A copy edited since the
  // request was built holds work of its own, and this session's record is handled by its caller.
  #dropCopies(pending: PendingRequest): void {
    const record = this.#record!;
    if (pending.operation === 'append') return;
    dropRequest(
      { storage: this.#storage, userId: record.user_id },
      pending.body.request_key,
      (other) =>
        other.draft_id === record.draft_id || other.draft_generation !== pending.draft_generation
    );
  }

  #saved(pending: PendingRequest, data: NonNullable<SaveOutcome['data']>): void {
    const record = this.#record!;
    const { version } = data.revision;
    this.#record = {
      ...record,
      operation: 'append',
      document_id: pending.operation === 'append' ? record.document_id : data.document.id,
      source_document_id: null,
      base_version: version,
      expected_version: version,
      pending_request: null
    };
    const unchanged = record.draft_generation === pending.draft_generation;
    if (unchanged && !pending.unsaved_jd_text) {
      this.#remove();
      if (this.keptJdText === null || pending.body.jd_text === this.keptJdText) {
        this.#removeOriginal();
      }
      // That draft is finished. A later edit starts another, tied to no earlier one.
      const { draft_id, claimed_at } = fresh();
      this.#record = { ...this.#record, draft_id, claimed_at };
      delete this.#record.recovered_from;
      this.#clean = true;
      return;
    }
    // Only the job description is left over, so nothing else may ask to be refreshed again.
    if (unchanged) this.#record.content = withoutRefresh(this.#record.content);
    this.write();
  }

  write(): void {
    if (!this.#record) return;
    const storage = this.#storage;
    if (!storage) {
      this.autosaveUnavailable = true;
      return;
    }
    const userId = this.#record.user_id;
    const marker = signOutKey(userId);
    try {
      if (this.#signedOut()) return;
      let record = this.#record;
      const stored = readRecord(storage, userId, record.draft_id);
      // Strictly later than the last write, even within one millisecond or after a clock step.
      const later = Math.max(Date.now(), Date.parse(record.updated_at) + 1);
      const now = new Date(later).toISOString();
      if (stored && stored.writer_tab_id !== record.writer_tab_id) {
        record = { ...record, draft_id: randomId(), claimed_at: now };
      }
      record = { ...record, updated_at: now };
      this.#record = record;
      const key = draftPrefix(userId) + record.draft_id;
      storage.setItem(key, JSON.stringify(record));
      // A sign out that ran between the check and the write must not leave this key behind.
      if (storage.getItem(marker) !== record.signout_epoch) {
        storage.removeItem(key);
        this.#drop();
        return;
      }
      this.autosaveUnavailable = false;
    } catch (error) {
      ignoreBlocked(error);
      this.autosaveUnavailable = true;
    }
  }

  // Drops the draft and this tab's key, on Discard and on sign out. Deleting the key here too
  // covers a sweep that ran before the write reached its tab. A request still in flight is ignored
  // when it returns.
  discard(): void {
    this.#remove();
    this.#drop();
  }

  // "Discard my draft" after a stale save: also drops the draft this one was recovered from,
  // unless its tab has written it since.
  discardWithOriginal(): void {
    this.#removeOriginal();
    this.discard();
  }

  #drop(): void {
    this.#record = null;
    this.#page.delete(this);
  }

  // Drops the draft if a sign out happened since this session began.
  #signedOut(): boolean {
    if (!this.#record || !this.#storage) return false;
    try {
      const epoch = this.#storage.getItem(signOutKey(this.#record.user_id));
      if (epoch === this.#record.signout_epoch) return false;
    } catch (error) {
      ignoreBlocked(error);
      this.autosaveUnavailable = true;
      return false;
    }
    this.discard();
    return true;
  }

  #remove(): void {
    const record = this.#record;
    if (!record) return;
    this.#removeIf(record.draft_id, (stored) => stored.writer_tab_id === record.writer_tab_id);
  }

  // The draft this one was recovered from, unless its tab has written it since.
  #removeOriginal(): void {
    const from = this.#record?.recovered_from;
    if (!from) return;
    this.#removeIf(from.draft_id, (stored) => sameWrite(stored, from));
  }

  #removeIf(draftId: string, unchanged: (stored: DraftRecord) => boolean): void {
    const storage = this.#storage;
    const userId = this.#record?.user_id;
    if (!storage || !userId) return;
    try {
      const stored = readRecord(storage, userId, draftId);
      if (stored && unchanged(stored)) storage.removeItem(draftPrefix(userId) + draftId);
    } catch (error) {
      ignoreBlocked(error);
    }
  }
}

function sameAsSaved(record: DraftRecord, changes: DraftChanges): boolean {
  const { metadata, content, expected_version } = record;
  // Which job description the editor opened on is not an edit.
  const edited = { ...changes };
  delete edited.opened_jd_text;
  return (
    canonical({ expected_version, ...edited }) ===
    canonical({ expected_version, metadata, content })
  );
}

function withoutRefresh(content: StoredContent): StoredContent {
  return {
    ...content,
    refreshContact: false,
    refreshIntroduction: false,
    sections: content.sections.map((section) => ({
      ...section,
      refreshTitle: false,
      entries: section.entries.map((entry) => ({ ...entry, refresh: false }))
    }))
  };
}

function currentEpoch(context: TabContext): string | null {
  try {
    return context.storage?.getItem(signOutKey(context.userId)) ?? null;
  } catch (error) {
    ignoreBlocked(error);
    return null;
  }
}

function fresh() {
  return { draft_id: randomId(), claimed_at: new Date().toISOString() };
}

function claim(context: TabContext) {
  return {
    ...fresh(),
    writer_tab_id: context.writerTabId ?? pageWriterTabId,
    signout_epoch: currentEpoch(context)
  };
}

export function hasUnstoredDraft(userId: string, page: PageDrafts = pageDrafts): boolean {
  return [...page].some((session) => session.unstored && session.record?.user_id === userId);
}

export function discardPageDrafts(userId: string, page: PageDrafts = pageDrafts): void {
  for (const session of [...page]) {
    if (session.record?.user_id === userId) session.discard();
  }
}

// A new editing session. Nothing is stored until the first edit or save.
export function newDraft(
  context: TabContext,
  source: DraftSource,
  draft: Pick<DraftRecord, 'metadata' | 'content' | 'opened_jd_text'>
): DraftSession {
  const record: DraftRecord = {
    ...source,
    ...draft,
    ...claim(context),
    schema_version: 1,
    user_id: context.userId,
    draft_generation: 0,
    updated_at: new Date().toISOString(),
    pending_request: null
  };
  return new DraftSession(context.storage, record, context.page);
}

// Open in the recovery picker: fork at once, so two tabs never share a key.
export function openDraft(
  context: TabContext,
  draftId: string,
  // Read from the same record that is forked, so another tab cannot change it in between.
  accepts: (record: DraftRecord) => boolean = () => true
): DraftSession | null {
  const { storage, userId } = context;
  if (!storage) return null;
  let source: DraftRecord | null;
  try {
    source = readRecord(storage, userId, draftId);
  } catch (error) {
    ignoreBlocked(error);
    return null;
  }
  if (!source || source.signout_epoch !== currentEpoch(context) || !accepts(source)) return null;
  const record: DraftRecord = {
    ...source,
    ...claim(context),
    // The epoch just checked: reading it again could adopt a sign out that landed in between.
    signout_epoch: source.signout_epoch,
    recovered_from: {
      draft_id: source.draft_id,
      writer_tab_id: source.writer_tab_id,
      draft_generation: source.draft_generation,
      updated_at: source.updated_at
    }
  };
  const session = new DraftSession(storage, record, context.page);
  session.write();
  return session;
}
