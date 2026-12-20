<script lang="ts">
  import { tick } from 'svelte';
  import type { RevisionSummary } from '#lib/api/client.ts';
  import RestoreDialog from './RestoreDialog.svelte';

  let {
    memberId,
    revision,
    onrestored,
    onrefresh,
    ongate
  }: {
    memberId: string;
    revision: RevisionSummary;
    // The server appended the restore revision; the caller refreshes the page and the list.
    onrestored: (version: number) => void | Promise<void>;
    // The dialog closed after an answer was lost, so the restore may have applied. `base` is the
    // revision the preview was built from.
    onrefresh: (base: string) => void | Promise<void>;
    ongate: () => void;
  } = $props();

  // The dialog belongs to the revision chosen when it opened, not to whatever is selected later.
  let target = $state<RevisionSummary | null>(null);
  let button = $state<HTMLButtonElement | null>(null);

  async function closed(uncertainBase: string | null) {
    target = null;
    if (uncertainBase) await onrefresh(uncertainBase);
    await tick();
    button?.focus();
  }

  async function restored() {
    const version = target?.version;
    target = null;
    if (version !== undefined) await onrestored(version);
    await tick();
    button?.focus();
  }
</script>

<button
  type="button"
  class="button"
  bind:this={button}
  onclick={() => (target = revision)}
  data-testid="history-restore"
>
  Restore this version
</button>

{#if target}
  <RestoreDialog
    {memberId}
    {target}
    onrestored={restored}
    onclose={closed}
    ongate={() => {
      target = null;
      ongate();
    }}
  />
{/if}
