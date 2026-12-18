import { redirect } from '@sveltejs/kit';
import { createApiClient, isPasswordChangeGate, type AdminUser } from '#lib/api/client.ts';
import type { PageLoad } from './$types';

export interface AdminPageData {
  memberId: string;
  users: AdminUser[];
  error: string | null;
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
      error: 'Could not reach the server. Verify the service is running and try again.'
    };
  }
  // redirect() throws, so it must stay outside the try block above.
  if (isPasswordChangeGate(result.response.status, result.error)) {
    redirect(302, '/change-password');
  }
  if (!result.response.ok || !result.data) {
    return { memberId, users: [], error: `Could not load users (HTTP ${result.response.status}).` };
  }
  return { memberId, users: result.data.users, error: null };
};

function fetchUsers(fetchFn: typeof fetch, memberId: string) {
  return createApiClient(fetchFn, memberId).GET('/api/v1/admin/users');
}
