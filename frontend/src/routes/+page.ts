import { parseReadyStatus, type ReadyStatus } from '#lib/ready.ts';
import type { PageLoad } from './$types';

export interface ReadyPageData {
  ready: ReadyStatus | null;
  error: string | null;
}

export const load: PageLoad = async ({ fetch, parent }): Promise<ReadyPageData> => {
  await parent();
  try {
    const res = await fetch('/ready');
    if (!res.ok) {
      return {
        ready: null,
        error: `Readiness check failed with HTTP ${res.status}.`
      };
    }
    const body: unknown = await res.json();
    return {
      ready: parseReadyStatus(body),
      error: null
    };
  } catch (err) {
    return {
      ready: null,
      error:
        err instanceof Error
          ? err.message
          : 'Could not reach the server. Verify the service is running and try again.'
    };
  }
};
