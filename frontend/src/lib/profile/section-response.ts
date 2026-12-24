import {
  MEMBER_CONFLICT_NOTICE,
  isMemberConflict,
  isPasswordChangeGate,
  type ApiError
} from '#lib/api/client.ts';

export type SectionProblem = {
  kind: 'gate' | 'member' | 'stale' | 'entries' | 'missing' | 'invalid' | 'failed';
  message: string;
};

export const SECTION_STALE_NOTICE = 'This section changed elsewhere. Reload to continue.';
export const SECTION_HAS_ENTRIES_NOTICE =
  'This section still has entries. Remove them first, then delete the section.';
export const SECTION_UNREACHABLE_NOTICE = 'Could not reach the server. Try again.';

function sentence(message: string): string {
  const text = message.charAt(0).toUpperCase() + message.slice(1);
  return /[.!?]$/.test(text) ? text : `${text}.`;
}

// Null means the write was accepted. A 409 is three different refusals, told apart by its field.
export function sectionProblem(status: number, error: ApiError | undefined): SectionProblem | null {
  if (status === 200 || status === 201 || status === 204) return null;
  if (isPasswordChangeGate(status, error)) return { kind: 'gate', message: '' };
  if (isMemberConflict(status, error)) return { kind: 'member', message: MEMBER_CONFLICT_NOTICE };
  if (status === 409) {
    return error?.details?.[0]?.field === 'section_id'
      ? { kind: 'entries', message: SECTION_HAS_ENTRIES_NOTICE }
      : { kind: 'stale', message: SECTION_STALE_NOTICE };
  }
  if (status === 404) return { kind: 'missing', message: 'This section was deleted elsewhere.' };
  if (status === 400) {
    const message = error?.details?.[0]?.message || error?.message || 'Check the section title';
    return { kind: 'invalid', message: sentence(message) };
  }
  return {
    kind: 'failed',
    message:
      status === 401
        ? 'Your session ended. Sign in again in another tab, then try again.'
        : `Could not save this section (HTTP ${status}). Try again.`
  };
}
