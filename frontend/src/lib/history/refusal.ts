import { type ApiError, isMemberConflict, isPasswordChangeGate } from '#lib/api/client.ts';

export type Refusal = 'gate' | 'member' | 'session' | null;

// One reading of the refusals every history request treats alike: the password gate, a refused
// account check (409 member) and an ended session. Check it before any other status.
export function refusal(status: number, error: ApiError | undefined): Refusal {
  if (isPasswordChangeGate(status, error)) return 'gate';
  if (isMemberConflict(status, error)) return 'member';
  return status === 401 ? 'session' : null;
}
