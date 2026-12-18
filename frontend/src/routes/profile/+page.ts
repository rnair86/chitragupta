import { redirect } from '@sveltejs/kit';
import {
  MEMBER_CONFLICT_NOTICE,
  createApiClient,
  isMemberConflict,
  isPasswordChangeGate,
  type ProfileData
} from '#lib/api/client.ts';
import type { PageLoad } from './$types';

export interface ProfilePageData {
  memberId: string;
  profile: ProfileData | null;
  error: string | null;
  memberConflict: boolean;
}

export const load: PageLoad = async ({ fetch, parent }): Promise<ProfilePageData> => {
  // Layout and page loads run in parallel; wait so a redirected admin never fires the request.
  const { user } = await parent();
  if (!user) redirect(302, '/login');
  const memberId = user.id;
  let result: Awaited<ReturnType<typeof fetchProfile>>;
  try {
    result = await fetchProfile(fetch, memberId);
  } catch {
    return {
      memberId,
      profile: null,
      error: 'Could not reach the server. Verify the service is running and try again.',
      memberConflict: false
    };
  }
  // redirect() throws, so it must stay outside the try block above.
  if (isPasswordChangeGate(result.response.status, result.error)) {
    redirect(302, '/change-password');
  }
  if (isMemberConflict(result.response.status, result.error)) {
    return { memberId, profile: null, error: MEMBER_CONFLICT_NOTICE, memberConflict: true };
  }
  if (!result.response.ok || !result.data) {
    return {
      memberId,
      profile: null,
      error: `Could not load your profile (HTTP ${result.response.status}).`,
      memberConflict: false
    };
  }
  return { memberId, profile: result.data, error: null, memberConflict: false };
};

function fetchProfile(fetchFn: typeof fetch, memberId: string) {
  return createApiClient(fetchFn, memberId).GET('/api/v1/profile');
}
