<script lang="ts">
  import { resolve } from '$app/paths';
  import type { Snippet } from 'svelte';
  import {
    THEME_OPTIONS,
    applyThemePreference,
    readThemePreference,
    writeThemePreference,
    type ThemePreference
  } from '#lib/theme.ts';
  import '../app.css';

  let { children }: { children: Snippet } = $props();
  let theme = $state<ThemePreference>(readThemePreference());

  $effect(() => {
    applyThemePreference(theme);
  });

  function selectTheme(next: ThemePreference) {
    theme = next;
    writeThemePreference(next);
  }
</script>

<div class="app-shell">
  <header class="topbar">
    <div class="topbar-inner">
      <a class="brand" href={resolve('/')}>Chitragupta</a>
      <div class="theme-switcher" role="group" aria-label="Theme">
        {#each THEME_OPTIONS as option (option.value)}
          <button
            type="button"
            class="theme-option"
            aria-pressed={theme === option.value}
            onclick={() => selectTheme(option.value)}
          >
            {option.label}
          </button>
        {/each}
      </div>
    </div>
  </header>

  <main class="content">
    {@render children()}
  </main>
</div>
