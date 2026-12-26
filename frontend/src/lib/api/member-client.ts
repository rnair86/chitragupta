import { createApiClient, isAccountRefused } from './client.ts';
import { leaveRefused } from './refused.svelte.ts';

// For screens that must empty as soon as the member is refused. It acts before the caller sees the
// reply, so a refusal counts even when the component that asked is gone. Screens that show a notice
// on a member 409 use createApiClient.
export function createMemberClient(memberId: string, customFetch?: typeof fetch) {
  const client = createApiClient(customFetch, memberId);
  client.use({
    async onResponse({ response }) {
      // Only a 409 needs its body, and the caller still has to read it.
      const body =
        response.status === 409
          ? await response
              .clone()
              .json()
              .catch(() => undefined)
          : undefined;
      if (isAccountRefused(response.status, body)) leaveRefused();
    }
  });
  return client;
}
