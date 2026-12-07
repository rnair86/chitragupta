<script lang="ts">
  import { resolve } from '$app/paths';
  import type { Snippet } from 'svelte';
  import '../app.css';

  let { children }: { children: Snippet } = $props();
</script>

<div class="app-shell">
  <header class="topbar">
    <div class="topbar-inner">
      <a class="brand" href={resolve('/')}>Chitragupta</a>
    </div>
  </header>

  <main class="content">
    {@render children()}
  </main>
</div>
