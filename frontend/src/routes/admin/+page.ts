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
  try {
    const { data, error, response } = await createApiClient(fetch).GET('/api/v1/admin/users');
    if (isPasswordChangeGate(response.status, error)) {
      redirect(302, '/change-password');
    }
    if (!response.ok || !data) {
      return { users: [], error: `Could not load users (HTTP ${response.status}).` };
    }
    return { users: data.users, error: null };
  } catch {
    return {
      users: [],
      error: 'Could not reach the server. Verify the service is running and try again.'
    };
  }
};
