import { MEMBER_CONFLICT_NOTICE, isMemberConflict, type ApiError } from '#lib/api/client.ts';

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
