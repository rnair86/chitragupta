import { tick } from 'svelte';

// Set when the server refuses the member's account or session. The root layout then renders
// nothing, and the reload drops what is left in memory. Only the reload clears it. Whatever is
// stored in the browser stays under the member who wrote it.
let refused = $state(false);

export const isRefused = () => refused;

export function leaveRefused(): void {
  if (refused) return;
  // Set before the reload, which can ask the page's leave guard as it is called.
  refused = true;
  // The title outlives the page that set it.
  void tick().then(() => {
    document.title = 'Chitragupta';
    // SvelteKit's route announcer sits outside the app and repeats the title of the page.
    document.getElementById('svelte-announcer')?.replaceChildren();
  });
  window.location.reload();
}
