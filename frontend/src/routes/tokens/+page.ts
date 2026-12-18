import { redirect } from '@sveltejs/kit';
import {
  MEMBER_CONFLICT_NOTICE,
  createApiClient,
  isMemberConflict,
  isPasswordChangeGate,
  type ApiToken
} from '#lib/api/client.ts';
import type { PageLoad } from './$types';

export interface TokensPageData {
  memberId: string;
  tokens: ApiToken[];
  profileTokenTTLSeconds: number;
  error: string | null;
  memberConflict: boolean;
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
      error: 'Could not reach the server. Verify the service is running and try again.',
      memberConflict: false
    };
  }
  if (isPasswordChangeGate(result.response.status, result.error)) {
    redirect(302, '/change-password');
  }
  if (isMemberConflict(result.response.status, result.error)) {
    return {
      memberId,
      tokens: [],
      profileTokenTTLSeconds: 86400,
      error: MEMBER_CONFLICT_NOTICE,
      memberConflict: true
    };
  }
  if (!result.response.ok || !result.data) {
    return {
      memberId,
      tokens: [],
      profileTokenTTLSeconds: 86400,
      error: `Could not load API tokens (HTTP ${result.response.status}).`,
      memberConflict: false
    };
  }
  return {
    memberId,
    tokens: result.data.tokens,
    profileTokenTTLSeconds: result.data.profile_token_ttl_seconds,
    error: null,
    memberConflict: false
  };
};

function fetchTokens(fetchFn: typeof fetch, memberId: string) {
  return createApiClient(fetchFn, memberId).GET('/api/v1/tokens');
}
