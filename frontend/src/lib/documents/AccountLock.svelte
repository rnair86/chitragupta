<script lang="ts">
  import { MEMBER_CONFLICT_NOTICE, createApiClient } from '#lib/api/client.ts';
  import Notice from '#lib/ui/Notice.svelte';

  // Stands in for everything of a member whose account or session the server refused.
  let {
    kind,
    memberId,
    holding,
    onconfirmed,
    ondiscard
  }: {
    kind: 'member' | 'session';
    memberId: string;
    // An editor is kept hidden behind this, for the same member to come back to.
    holding: boolean;
    onconfirmed: () => void;
    // Given while a new or copied resume has a save with no answer.
    ondiscard?: () => void;
  } = $props();

  let checking = $state(false);
  let away = $state(false);

  const body = $derived(
    [
      kind === 'member' ? MEMBER_CONFLICT_NOTICE : 'Your session has ended.',
      holding
        ? 'Your edits are kept in this tab and hidden. Sign in as the same member in another tab, then check the account.'
        : 'Reload to sign in again.',
      away ? 'That member is not signed in here yet.' : ''
    ].join(' ')
  );

  // Only a fresh answer from the server brings the hidden content back.
  async function check() {
    checking = true;
    away = false;
    const me = await createApiClient()
      .GET('/api/v1/auth/me')
      .catch(() => null);
    checking = false;
    if (me?.data?.id === memberId) onconfirmed();
    else away = true;
  }
</script>

<div class="lock">
  <Notice
    kind="warning"
    testId="document-refused"
    title={kind === 'member' ? 'Account not confirmed' : 'Signed out'}
    {body}
    actionLabel="Reload"
    onAction={() => window.location.reload()}
    secondaryLabel={ondiscard ? 'Discard' : undefined}
    onSecondary={ondiscard}
  />
  {#if holding}
    <button type="button" class="button" disabled={checking} onclick={check}>Check Account</button>
  {/if}
</div>

<style>
  .lock {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: var(--space-3);
  }

  .lock > :global(:first-child) {
    align-self: stretch;
  }
</style>
