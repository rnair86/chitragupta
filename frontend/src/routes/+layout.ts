import { redirect } from '@sveltejs/kit';
import { computeRouteRedirect, createApiClient, type AuthUser } from '#lib/api/client.ts';
import type { LayoutLoad } from './$types';

export const ssr = false;
export const prerender = false;

export interface LayoutData {
  user: AuthUser | null;
}

export const load: LayoutLoad = async ({ fetch, url }): Promise<LayoutData> => {
  const client = createApiClient(fetch);
  let user: AuthUser | null = null;

  try {
    const { data, response } = await client.GET('/api/v1/auth/me');
    if (response.ok && data) {
      user = data;
    }
  } catch {
    user = null;
  }

  const target = computeRouteRedirect(user, url.pathname);
  if (target && target !== url.pathname) {
    redirect(302, target);
  }

  return { user };
};
