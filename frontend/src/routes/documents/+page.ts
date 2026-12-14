import { redirect } from '@sveltejs/kit';
import { createApiClient, isPasswordChangeGate, type DocumentHead } from '#lib/api/client.ts';
import type { PageLoad } from './$types';

export interface DocumentsPageData {
  documents: DocumentHead[];
  error: string | null;
}

export const load: PageLoad = async ({ fetch, parent }): Promise<DocumentsPageData> => {
  await parent();
  let result: Awaited<ReturnType<typeof fetchDocuments>>;
  try {
    result = await fetchDocuments(fetch);
  } catch {
    return {
      documents: [],
      error: 'Could not reach the server. Verify the service is running and try again.'
    };
  }
  if (isPasswordChangeGate(result.response.status, result.error)) {
    redirect(302, '/change-password');
  }
  if (!result.response.ok || !result.data) {
    return {
      documents: [],
      error: `Could not load your documents (HTTP ${result.response.status}).`
    };
  }
  return { documents: result.data.documents, error: null };
};

function fetchDocuments(fetchFn: typeof fetch) {
  return createApiClient(fetchFn).GET('/api/v1/documents');
}
