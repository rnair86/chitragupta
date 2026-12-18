import { redirect } from '@sveltejs/kit';
import {
  MEMBER_CONFLICT_NOTICE,
  createApiClient,
  isMemberConflict,
  isPasswordChangeGate,
  type DocumentHead
} from '#lib/api/client.ts';
import type { PageLoad } from './$types';

export interface DocumentsPageData {
  memberId: string;
  documents: DocumentHead[];
  error: string | null;
  memberConflict: boolean;
}

export const load: PageLoad = async ({ fetch, parent }): Promise<DocumentsPageData> => {
  const { user } = await parent();
  if (!user) redirect(302, '/login');
  const memberId = user.id;
  let result: Awaited<ReturnType<typeof fetchDocuments>>;
  try {
    result = await fetchDocuments(fetch, memberId);
  } catch {
    return {
      memberId,
      documents: [],
      error: 'Could not reach the server. Verify the service is running and try again.',
      memberConflict: false
    };
  }
  if (isPasswordChangeGate(result.response.status, result.error)) {
    redirect(302, '/change-password');
  }
  if (isMemberConflict(result.response.status, result.error)) {
    return { memberId, documents: [], error: MEMBER_CONFLICT_NOTICE, memberConflict: true };
  }
  if (!result.response.ok || !result.data) {
    return {
      memberId,
      documents: [],
      error: `Could not load your documents (HTTP ${result.response.status}).`,
      memberConflict: false
    };
  }
  return { memberId, documents: result.data.documents, error: null, memberConflict: false };
};

function fetchDocuments(fetchFn: typeof fetch, memberId: string) {
  return createApiClient(fetchFn, memberId).GET('/api/v1/documents');
}
