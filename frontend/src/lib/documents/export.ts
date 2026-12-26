import {
  MEMBER_CONFLICT_NOTICE,
  isMemberConflict,
  type ApiClient,
  type ApiError
} from '#lib/api/client.ts';
import { refusal } from '#lib/history/refusal.ts';

const categoryMessages: Record<string, string> = {
  timeout: 'The PDF took too long to build. Try again in a moment.',
  memory_limit:
    'This resume is too large to build as a PDF. Save a shorter revision and try again.',
  output_too_large:
    'The finished PDF is larger than the size limit. Save a shorter revision and try again.',
  template_error:
    'The resume template could not build this revision. Try a different saved revision.',
  missing_binary: 'The PDF builder is not available on this server. Ask your administrator.'
};

function retryText(seconds: number | undefined): string {
  if (typeof seconds !== 'number' || seconds <= 0) return 'Try again shortly.';
  return `Try again in ${seconds} ${seconds === 1 ? 'second' : 'seconds'}.`;
}

/** Plain-language message for a failed export request. Never echoes server text for 5xx. */
export function formatExportError(status: number, error: ApiError | undefined): string {
  if (isMemberConflict(status, error)) return MEMBER_CONFLICT_NOTICE;
  const detail = error?.details?.[0];
  switch (status) {
    case 401:
      return 'Your session has ended. Sign in again to download.';
    case 403:
      return 'This request was blocked. Reload the page and try again, or sign in again.';
    case 404:
      return 'This revision no longer exists. Reload the page.';
    case 429:
      return `Too many downloads. ${retryText(detail?.retry_after_s)}`;
    case 503:
      return `The PDF builder is busy. ${retryText(detail?.retry_after_s)}`;
    case 500:
      if (error?.code === 'render_failed') {
        return (
          (detail?.category && categoryMessages[detail.category]) ||
          'The PDF could not be built for this revision. Try a different saved revision.'
        );
      }
      return 'Something went wrong on the server. Try again.';
    default:
      return 'Could not prepare the PDF. Try again.';
  }
}

// One saved revision. Never "latest", which an agent may move on at any time.
export type ExportTarget = { documentId: string; version: number };

export type ExportResult =
  | { kind: 'ready'; url: string }
  // The account or session was refused; the page must be removed.
  | { kind: 'refused' }
  | { kind: 'gate' }
  | { kind: 'failed'; message: string };

// `client` must be bound to the member the page was loaded for.
export async function requestExport(
  target: ExportTarget,
  client: ApiClient
): Promise<ExportResult> {
  try {
    const { data, error, response } = await client.POST('/api/v1/documents/{document_id}/export', {
      params: { path: { document_id: target.documentId } },
      body: { version: target.version }
    });
    const refused = refusal(response.status, error);
    if (refused) return { kind: refused === 'gate' ? 'gate' : 'refused' };
    if (!response.ok || !data) {
      return { kind: 'failed', message: formatExportError(response.status, error) };
    }
    return { kind: 'ready', url: data.download_url };
  } catch {
    return {
      kind: 'failed',
      message: 'Could not reach the server. Verify the service is running and try again.'
    };
  }
}

// The revision to export from an editor: saves first while it holds anything unsaved. Null means a
// save was not confirmed, so nothing may be exported.
export async function savedTarget(editor: {
  pending: () => boolean;
  dirty: () => boolean;
  // The member has since left this export, so nothing more may be saved for it.
  stopped: () => boolean;
  save: () => Promise<ExportTarget | null>;
  current: () => ExportTarget;
}): Promise<ExportTarget | null> {
  const replay = editor.pending();
  if (!replay && !editor.dirty()) return editor.current();
  const saved = await editor.save();
  // A replayed request is an older save, so what was typed after it still has to be saved.
  if (!saved || !replay || !editor.dirty()) return saved;
  return editor.stopped() ? null : editor.save();
}

export function openDownload(url: string, keepPage: boolean): void {
  if (!keepPage) return window.location.assign(url);
  // Opening the PDF here would leave the page, so it is saved as a file instead.
  const file = document.createElement('a');
  file.href = url;
  file.download = '';
  file.click();
}
