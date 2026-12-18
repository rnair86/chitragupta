import { redirect } from '@sveltejs/kit';
import {
  MEMBER_CONFLICT_NOTICE,
  createApiClient,
  isMemberConflict,
  isPasswordChangeGate,
  type AdminUser
} from '#lib/api/client.ts';
import type { PageLoad } from './$types';

export interface AdminPageData {
  memberId: string;
  users: AdminUser[];
  error: string | null;
  memberConflict: boolean;
}

export const load: PageLoad = async ({ fetch, parent }): Promise<AdminPageData> => {
  // Layout and page loads run in parallel; wait so a redirected non-admin never fires the request.
  const { user } = await parent();
  if (!user) redirect(302, '/login');
  const memberId = user.id;
  let result: Awaited<ReturnType<typeof fetchUsers>>;
  try {
    result = await fetchUsers(fetch, memberId);
  } catch {
    return {
      memberId,
      users: [],
      error: 'Could not reach the server. Verify the service is running and try again.',
      memberConflict: false
    };
  }
  // redirect() throws, so it must stay outside the try block above.
  if (isPasswordChangeGate(result.response.status, result.error)) {
    redirect(302, '/change-password');
  }
  if (isMemberConflict(result.response.status, result.error)) {
    return { memberId, users: [], error: MEMBER_CONFLICT_NOTICE, memberConflict: true };
  }
  if (!result.response.ok || !result.data) {
    return {
      memberId,
      users: [],
      error: `Could not load users (HTTP ${result.response.status}).`,
      memberConflict: false
    };
  }
  return { memberId, users: result.data.users, error: null, memberConflict: false };
};

function fetchUsers(fetchFn: typeof fetch, memberId: string) {
  return createApiClient(fetchFn, memberId).GET('/api/v1/admin/users');
}
