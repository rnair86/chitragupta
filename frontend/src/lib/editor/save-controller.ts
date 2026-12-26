// Sends the editor's saves (rest-routes.md 10.7). The draft session stores each request before it
// is sent and returns a pending one unchanged, so a lost reply is replayed before anything newer.
import {
  isMemberConflict,
  isPasswordChangeGate,
  type ApiClient,
  type ApiError,
  type ProfileData
} from '#lib/api/client.ts';
import type { paths } from '#lib/api/schema.d.ts';
import {
  randomId,
  type DraftSession,
  type PendingRequest,
  type SaveOutcome
} from '../drafts/storage.ts';
import type { DraftState } from './draft-state.ts';
import { isSourceConflict } from './editor-view.ts';
import { buildSaveRequest, type SaveBody } from './request-builder.ts';

type AppendBody =
  paths['/api/v1/documents/{document_id}/revisions']['post']['requestBody']['content']['application/json'];

export type Send = (request: PendingRequest) => Promise<SaveOutcome>;

export type RetainedReason = 'offline' | 'server' | 'signed_out' | 'password' | 'member';

export type SaveResult =
  // unchanged: nothing was edited since the stored request was built.
  // jdTextLeft: the same, but a stale save left out an edited job description.
  | {
      kind: 'saved';
      version: number;
      documentId: string;
      unchanged: boolean;
      jdTextLeft?: true;
      jdSent?: true;
    }
  | { kind: 'rejected'; status: number; error: ApiError | undefined; body: SaveBody }
  | { kind: 'retained'; reason: RetainedReason }
  // The profile no longer matches what the request expected. Nothing was written.
  | { kind: 'conflict'; fields: string[]; body: SaveBody }
  // Units that need live text whose profile source is gone. Nothing was sent.
  | { kind: 'missing'; units: string[] }
  // A save is already running, or the reply no longer belongs to this editor.
  | { kind: 'ignored' };

function retainedReason({ status, error }: SaveOutcome): RetainedReason {
  if (status === null) return 'offline';
  if (status === 401) return 'signed_out';
  if (isPasswordChangeGate(status, error)) return 'password';
  if (isMemberConflict(status, error)) return 'member';
  return 'server';
}

export class SaveController {
  #session: DraftSession;
  #send: Send;
  #running = false;
  #closed = false;

  constructor(session: DraftSession, send: Send) {
    this.#session = session;
    this.#send = send;
  }

  get pending(): boolean {
    return Boolean(this.#session.record?.pending_request);
  }

  // The editor went away or the member changed: a reply still in flight is dropped, and the stored
  // request stays for a later replay.
  close(): void {
    this.#closed = true;
    this.#session.release();
  }

  async save(state: DraftState, profile: ProfileData): Promise<SaveResult> {
    const record = this.#session.record;
    if (this.#closed || this.#running || !record) return { kind: 'ignored' };

    let request: Omit<PendingRequest, 'draft_generation'> | null = record.pending_request;
    if (!request) {
      const built = buildSaveRequest(state, profile, randomId());
      if (!built.ok) return { kind: 'missing', units: built.missing };
      request = {
        operation: built.operation,
        target: built.documentId ?? '',
        body: built.body,
        ...(built.unsavedJdText && { unsaved_jd_text: true })
      };
    }
    const begun = this.#session.beginSave(request);
    if (!begun) return { kind: 'ignored' };

    this.#running = true;
    let outcome: SaveOutcome;
    try {
      outcome = await this.#send(begun.request);
    } catch {
      outcome = { status: null };
    } finally {
      this.#running = false;
    }
    if (this.#closed) {
      // A refusal concerns the whole session, so it counts even after the editor is gone.
      const reason = retainedReason(outcome);
      return reason === 'member' || reason === 'signed_out'
        ? { kind: 'retained', reason }
        : { kind: 'ignored' };
    }

    const untouched = this.#session.record?.draft_generation === begun.request.draft_generation;
    const unchanged = untouched && !begun.request.unsaved_jd_text;
    switch (this.#session.settle(begun.attemptId, outcome)) {
      case 'saved':
        return {
          kind: 'saved',
          version: outcome.data!.revision.version,
          documentId: outcome.data!.document.id,
          unchanged,
          ...(untouched && begun.request.unsaved_jd_text && { jdTextLeft: true as const }),
          ...('jd_text' in begun.request.body && { jdSent: true as const })
        };
      case 'rejected':
        if (isSourceConflict(outcome.status!, outcome.error)) {
          const fields = outcome.error!.details!.flatMap((d) => d.field ?? []);
          return { kind: 'conflict', fields, body: begun.request.body };
        }
        return {
          kind: 'rejected',
          status: outcome.status!,
          error: outcome.error,
          body: begun.request.body
        };
      case 'retained':
        return { kind: 'retained', reason: retainedReason(outcome) };
      case 'ignored':
        return { kind: 'ignored' };
    }
  }
}

// `client` must come from createMemberClient for the draft's owner; it acts on a refusal.
export function documentSender(client: ApiClient): Send {
  return async ({ operation, target, body }) => {
    // The builder sets the fields each route requires; the spec types content as a free object.
    const json = body as unknown as AppendBody;
    const params = { path: { document_id: target } };
    const { data, error, response } =
      operation === 'create'
        ? await client.POST('/api/v1/documents', { body: json })
        : operation === 'copy'
          ? await client.POST('/api/v1/documents/{document_id}/copy', { params, body: json })
          : await client.POST('/api/v1/documents/{document_id}/revisions', { params, body: json });
    return { status: response.status, error, data };
  };
}
