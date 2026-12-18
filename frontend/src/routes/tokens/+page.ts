import { redirect } from '@sveltejs/kit';
import { createApiClient, isPasswordChangeGate, type ApiToken } from '#lib/api/client.ts';
import type { PageLoad } from './$types';

export interface TokensPageData {
  memberId: string;
  tokens: ApiToken[];
  profileTokenTTLSeconds: number;
  error: string | null;
}

export const load: PageLoad = async ({ fetch, parent }): Promise<TokensPageData> => {
  const { user } = await parent();
  if (!user) redirect(302, '/login');
  const memberId = user.id;
  let result: Awaited<ReturnType<typeof fetchTokens>>;
  try {
    result = await fetchTokens(fetch, memberId);
  } catch {
    return {
      memberId,
      tokens: [],
      profileTokenTTLSeconds: 86400,
      error: 'Could not reach the server. Verify the service is running and try again.'
    };
  }
  if (isPasswordChangeGate(result.response.status, result.error)) {
    redirect(302, '/change-password');
  }
  if (!result.response.ok || !result.data) {
    return {
      memberId,
      tokens: [],
      profileTokenTTLSeconds: 86400,
      error: `Could not load API tokens (HTTP ${result.response.status}).`
    };
  }
  return {
    memberId,
    tokens: result.data.tokens,
    profileTokenTTLSeconds: result.data.profile_token_ttl_seconds,
    error: null
  };
};

function fetchTokens(fetchFn: typeof fetch, memberId: string) {
  return createApiClient(fetchFn, memberId).GET('/api/v1/tokens');
}
