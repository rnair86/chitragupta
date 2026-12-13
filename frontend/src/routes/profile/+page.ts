import { redirect } from '@sveltejs/kit';
import { createApiClient, isPasswordChangeGate, type ProfileData } from '#lib/api/client.ts';
import type { PageLoad } from './$types';

export interface ProfilePageData {
  profile: ProfileData | null;
  error: string | null;
}

export const load: PageLoad = async ({ fetch, parent }): Promise<ProfilePageData> => {
  // Layout and page loads run in parallel; wait so a redirected admin never fires the request.
  await parent();
  let result: Awaited<ReturnType<typeof fetchProfile>>;
  try {
    result = await fetchProfile(fetch);
  } catch {
    return {
      profile: null,
      error: 'Could not reach the server. Verify the service is running and try again.'
    };
  }
  // redirect() throws, so it must stay outside the try block above.
  if (isPasswordChangeGate(result.response.status, result.error)) {
    redirect(302, '/change-password');
  }
  if (!result.response.ok || !result.data) {
    return {
      profile: null,
      error: `Could not load your profile (HTTP ${result.response.status}).`
    };
  }
  return { profile: result.data, error: null };
};

function fetchProfile(fetchFn: typeof fetch) {
  return createApiClient(fetchFn).GET('/api/v1/profile');
}
