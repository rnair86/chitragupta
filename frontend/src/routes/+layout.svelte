<script lang="ts">
  import { goto, invalidateAll } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { page } from '$app/state';
  import type { Snippet } from 'svelte';
  import { apiClient, resolvePostAuthPath } from '#lib/api/client.ts';
  import {
    THEME_OPTIONS,
    applyThemePreference,
    readThemePreference,
    writeThemePreference,
    type ThemePreference
  } from '#lib/theme.ts';
  import type { LayoutData } from './+layout.ts';
  import '../app.css';

  let { data, children }: { data: LayoutData; children: Snippet } = $props();
  let theme = $state<ThemePreference>(readThemePreference());
  let signingOut = $state(false);

  $effect(() => {
    applyThemePreference(theme);
  });

  function selectTheme(next: ThemePreference) {
    theme = next;
    writeThemePreference(next);
  }

  let brandHref = $derived(data.user ? resolve(resolvePostAuthPath(data.user)) : resolve('/login'));

  async function handleSignOut() {
    if (signingOut) return;
    signingOut = true;
    try {
      await apiClient.POST('/api/v1/auth/logout');
    } catch {
      // Treat network/401 logout responses as signed out locally.
    } finally {
      await invalidateAll();
      signingOut = false;
      await goto(resolve('/login'));
    }
  }
</script>

<div class="app-shell">
  <header class="topbar">
    <div class="topbar-inner">
      <div class="topbar-left">
        <a class="brand" href={brandHref}>Chitragupta</a>
        {#if data.user?.role === 'admin'}
          <nav class="nav-links" aria-label="Primary">
            <a
              class="nav-link"
              href={resolve('/admin')}
              aria-current={page.url.pathname === '/admin' ? 'page' : undefined}
            >
              Users
            </a>
          </nav>
        {/if}
      </div>

      <div class="topbar-controls">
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

        {#if data.user}
          <div class="user-controls">
            <span class="user-label" data-testid="signed-in-user">{data.user.username}</span>
            <button
              type="button"
              class="button button--quiet"
              onclick={handleSignOut}
              disabled={signingOut}
            >
              {signingOut ? 'Signing Out' : 'Sign Out'}
            </button>
          </div>
        {/if}
      </div>
    </div>
  </header>

  <main class="content">
    {@render children()}
  </main>
</div>
