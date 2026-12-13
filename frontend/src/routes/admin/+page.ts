import { redirect } from '@sveltejs/kit';
import { createApiClient, isPasswordChangeGate, type AdminUser } from '#lib/api/client.ts';
import type { PageLoad } from './$types';

export interface AdminPageData {
  users: AdminUser[];
  error: string | null;
}

export const load: PageLoad = async ({ fetch, parent }): Promise<AdminPageData> => {
  // Layout and page loads run in parallel; wait so a redirected non-admin never fires the request.
  await parent();
  let result: Awaited<ReturnType<typeof fetchUsers>>;
  try {
    result = await fetchUsers(fetch);
  } catch {
    return {
      users: [],
      error: 'Could not reach the server. Verify the service is running and try again.'
    };
  }
  // redirect() throws, so it must stay outside the try block above.
  if (isPasswordChangeGate(result.response.status, result.error)) {
    redirect(302, '/change-password');
  }
  if (!result.response.ok || !result.data) {
    return { users: [], error: `Could not load users (HTTP ${result.response.status}).` };
  }
  return { users: result.data.users, error: null };
};

function fetchUsers(fetchFn: typeof fetch) {
  return createApiClient(fetchFn).GET('/api/v1/admin/users');
}
