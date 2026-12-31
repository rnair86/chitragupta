import { redirect } from '@sveltejs/kit';
import {
  MEMBER_CONFLICT_NOTICE,
  createApiClient,
  isMemberConflict,
  isPasswordChangeGate,
  type ApiClient,
  type DocumentView,
  type ProfileData
} from '#lib/api/client.ts';
import type { Font } from '#lib/editor/theme.ts';
import type { PageLoad } from './$types';

export interface DocumentPageData {
  memberId: string;
  view: DocumentView | null;
  // Null when it could not be read; the document still shows, without the editor.
  profile: ProfileData | null;
  // Null when it could not be read; the editor then keeps each font it has.
  fonts: Font[] | null;
  notFound: boolean;
  error: string | null;
  memberConflict: boolean;
}

const notFound = { view: null, profile: null, fonts: null, notFound: true, error: null };

export const load: PageLoad = async ({ fetch, parent, params, url }): Promise<DocumentPageData> => {
  const { user } = await parent();
  if (!user) redirect(302, '/login');
  const memberId = user.id;
  const requested = url.searchParams.get('version');
  if (requested !== null && !/^[1-9]\d{0,8}$/.test(requested))
    return { memberId, ...notFound, memberConflict: false };

  const client = createApiClient(fetch, memberId);
  let result: Awaited<ReturnType<typeof fetchDocument>>;
  let profile: Awaited<ReturnType<typeof fetchProfile>>;
  let fonts: Awaited<ReturnType<typeof fetchFonts>>;
  try {
    [result, profile, fonts] = await Promise.all([
      fetchDocument(client, params.id, requested),
      fetchProfile(client),
      fetchFonts(client)
    ]);
  } catch {
    return {
      memberId,
      profile: null,
      fonts: null,
      view: null,
      notFound: false,
      error: 'Could not reach the server. Verify the service is running and try again.',
      memberConflict: false
    };
  }
  const replies = [result, profile ?? result, fonts ?? result];
  if (replies.some((r) => isPasswordChangeGate(r.response.status, r.error))) {
    redirect(302, '/change-password');
  }
  // One refused read discards both, so nothing of another member's reaches the page.
  if (replies.some((r) => isMemberConflict(r.response.status, r.error))) {
    return {
      memberId,
      view: null,
      profile: null,
      fonts: null,
      notFound: false,
      error: MEMBER_CONFLICT_NOTICE,
      memberConflict: true
    };
  }
  if (result.response.status === 404) return { memberId, ...notFound, memberConflict: false };
  if (!result.response.ok || !result.data) {
    return {
      memberId,
      view: null,
      profile: null,
      fonts: null,
      notFound: false,
      error: `Could not load this document (HTTP ${result.response.status}).`,
      memberConflict: false
    };
  }
  return {
    memberId,
    view: result.data,
    profile: profile?.data ?? null,
    fonts: fonts?.data?.fonts ?? null,
    notFound: false,
    error: null,
    memberConflict: false
  };
};

function fetchDocument(client: ApiClient, id: string, version: string | null) {
  return client.GET('/api/v1/documents/{document_id}', {
    params: {
      path: { document_id: id },
      query: version === null ? {} : { version: Number(version) }
    }
  });
}

// An unreachable profile alone must not hide a document that loaded.
function fetchProfile(client: ApiClient) {
  return client.GET('/api/v1/profile').catch(() => null);
}

function fetchFonts(client: ApiClient) {
  return client.GET('/api/v1/fonts').catch(() => null);
}
