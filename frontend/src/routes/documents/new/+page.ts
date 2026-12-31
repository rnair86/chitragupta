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

export interface NewDocumentPageData {
  memberId: string;
  // The document named by `copyFrom`, null when starting from the profile.
  copyFrom: string | null;
  source: DocumentView | null;
  profile: ProfileData | null;
  // Null when it could not be read; the editor then keeps each font it has.
  fonts: Font[] | null;
  notFound: boolean;
  error: string | null;
  memberConflict: boolean;
  // The server refused the member's account or session.
  refused: boolean;
}

const UNREACHABLE = 'Could not reach the server. Verify the service is running and try again.';

export const load: PageLoad = async ({ fetch, parent, url }): Promise<NewDocumentPageData> => {
  const { user } = await parent();
  if (!user) redirect(302, '/login');
  const memberId = user.id;
  const copyFrom = url.searchParams.get('copyFrom');
  const version = url.searchParams.get('version');
  const empty = {
    memberId,
    copyFrom,
    source: null,
    profile: null,
    fonts: null,
    notFound: false,
    error: null,
    memberConflict: false,
    refused: false
  };
  if (copyFrom === '' || (version !== null && !/^[1-9]\d{0,8}$/.test(version)))
    return { ...empty, notFound: true };

  const client = createApiClient(fetch, memberId);
  let source: Awaited<ReturnType<typeof fetchSource>> | null;
  let profile: Awaited<ReturnType<typeof fetchProfile>>;
  let fonts: Awaited<ReturnType<typeof fetchFonts>>;
  try {
    [profile, source, fonts] = await Promise.all([
      fetchProfile(client),
      copyFrom === null ? null : fetchSource(client, copyFrom, version),
      fetchFonts(client)
    ]);
  } catch {
    return { ...empty, error: UNREACHABLE };
  }
  const replies = source ? [profile, source] : [profile];
  // A failed font list alone leaves the editor usable, but its refusals count like any other.
  const guarded = fonts ? [...replies, fonts] : replies;
  if (guarded.some((r) => isPasswordChangeGate(r.response.status, r.error))) {
    redirect(302, '/change-password');
  }
  // One refused read discards both, so nothing of another member's reaches the page.
  if (guarded.some((r) => isMemberConflict(r.response.status, r.error))) {
    return { ...empty, error: MEMBER_CONFLICT_NOTICE, memberConflict: true, refused: true };
  }
  // An ended session outranks any other failure, whichever read reports it.
  const ended = replies.find((r) => r.response.status === 401);
  if (!ended && source?.response.status === 404) return { ...empty, notFound: true };
  const failed = ended ?? replies.find((r) => !r.response.ok || !r.data);
  if (failed) {
    const what = failed === profile ? 'your profile' : 'the resume to copy';
    const { status } = failed.response;
    return {
      ...empty,
      error: `Could not load ${what} (HTTP ${status}).`,
      refused: ended !== undefined
    };
  }
  return {
    ...empty,
    profile: profile.data!,
    fonts: fonts?.data?.fonts ?? null,
    source: source?.data ?? null
  };
};

function fetchProfile(client: ApiClient) {
  return client.GET('/api/v1/profile');
}

function fetchSource(client: ApiClient, id: string, version: string | null) {
  return client.GET('/api/v1/documents/{document_id}', {
    params: {
      path: { document_id: id },
      query: version === null ? {} : { version: Number(version) }
    }
  });
}

function fetchFonts(client: ApiClient) {
  return client.GET('/api/v1/fonts').catch(() => null);
}
