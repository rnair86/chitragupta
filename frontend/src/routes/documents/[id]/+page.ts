import { redirect } from '@sveltejs/kit';
import {
  MEMBER_CONFLICT_NOTICE,
  createApiClient,
  isMemberConflict,
  isPasswordChangeGate,
  type DocumentView
} from '#lib/api/client.ts';
import type { PageLoad } from './$types';

export interface DocumentPageData {
  memberId: string;
  view: DocumentView | null;
  notFound: boolean;
  error: string | null;
  memberConflict: boolean;
}

const notFound = { view: null, notFound: true, error: null };

export const load: PageLoad = async ({ fetch, parent, params, url }): Promise<DocumentPageData> => {
  const { user } = await parent();
  if (!user) redirect(302, '/login');
  const memberId = user.id;
  const requested = url.searchParams.get('version');
  if (requested !== null && !/^[1-9]\d{0,8}$/.test(requested))
    return { memberId, ...notFound, memberConflict: false };

  let result: Awaited<ReturnType<typeof fetchDocument>>;
  try {
    result = await fetchDocument(fetch, memberId, params.id, requested);
  } catch {
    return {
      memberId,
      view: null,
      notFound: false,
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
      view: null,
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
      notFound: false,
      error: `Could not load this document (HTTP ${result.response.status}).`,
      memberConflict: false
    };
  }
  return { memberId, view: result.data, notFound: false, error: null, memberConflict: false };
};

function fetchDocument(
  fetchFn: typeof fetch,
  memberId: string,
  id: string,
  version: string | null
) {
  return createApiClient(fetchFn, memberId).GET('/api/v1/documents/{document_id}', {
    params: {
      path: { document_id: id },
      query: version === null ? {} : { version: Number(version) }
    }
  });
}
