import { redirect } from '@sveltejs/kit';
import { createApiClient, isPasswordChangeGate, type ApiToken } from '#lib/api/client.ts';
import type { PageLoad } from './$types';

export interface TokensPageData {
  tokens: ApiToken[];
  profileTokenTTLSeconds: number;
  error: string | null;
}

export const load: PageLoad = async ({ fetch, parent }): Promise<TokensPageData> => {
  await parent();
  let result: Awaited<ReturnType<typeof fetchTokens>>;
  try {
    result = await fetchTokens(fetch);
  } catch {
    return {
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
      tokens: [],
      profileTokenTTLSeconds: 86400,
      error: `Could not load API tokens (HTTP ${result.response.status}).`
    };
  }
  return {
    tokens: result.data.tokens,
    profileTokenTTLSeconds: result.data.profile_token_ttl_seconds,
    error: null
  };
};

function fetchTokens(fetchFn: typeof fetch) {
  return createApiClient(fetchFn).GET('/api/v1/tokens');
}
