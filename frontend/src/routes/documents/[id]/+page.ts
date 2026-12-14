import { redirect } from '@sveltejs/kit';
import { createApiClient, isPasswordChangeGate, type DocumentView } from '#lib/api/client.ts';
import type { PageLoad } from './$types';

export interface DocumentPageData {
  view: DocumentView | null;
  notFound: boolean;
  error: string | null;
}

const notFound: DocumentPageData = { view: null, notFound: true, error: null };

export const load: PageLoad = async ({ fetch, parent, params, url }): Promise<DocumentPageData> => {
  await parent();
  const requested = url.searchParams.get('version');
  if (requested !== null && !/^[1-9]\d{0,8}$/.test(requested)) return notFound;

  let result: Awaited<ReturnType<typeof fetchDocument>>;
  try {
    result = await fetchDocument(fetch, params.id, requested);
  } catch {
    return {
      view: null,
      notFound: false,
      error: 'Could not reach the server. Verify the service is running and try again.'
    };
  }
  if (isPasswordChangeGate(result.response.status, result.error)) {
    redirect(302, '/change-password');
  }
  if (result.response.status === 404) return notFound;
  if (!result.response.ok || !result.data) {
    return {
      view: null,
      notFound: false,
      error: `Could not load this document (HTTP ${result.response.status}).`
    };
  }
  return { view: result.data, notFound: false, error: null };
};

function fetchDocument(fetchFn: typeof fetch, id: string, version: string | null) {
  return createApiClient(fetchFn).GET('/api/v1/documents/{document_id}', {
    params: {
      path: { document_id: id },
      query: version === null ? {} : { version: Number(version) }
    }
  });
}
