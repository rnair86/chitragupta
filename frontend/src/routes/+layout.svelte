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
  let signOutError = $state<string | null>(null);
  let userMenuOpen = $state(false);
  let userMenuEl = $state<HTMLDivElement | null>(null);

  $effect(() => {
    applyThemePreference(theme);
  });

  function selectTheme(next: ThemePreference) {
    theme = next;
    writeThemePreference(next);
  }

  let brandHref = $derived(data.user ? resolve(resolvePostAuthPath(data.user)) : resolve('/login'));

  function handleWindowClick(event: MouseEvent) {
    if (!userMenuOpen || !userMenuEl) return;
    const target = event.target;
    if (target instanceof Node && !userMenuEl.contains(target)) {
      userMenuOpen = false;
    }
  }

  function handleWindowKeydown(event: KeyboardEvent) {
    if (event.key === 'Escape' && userMenuOpen) {
      userMenuOpen = false;
    }
  }

  async function handleSignOut() {
    if (signingOut) return;
    signingOut = true;
    signOutError = null;
    try {
      const { response } = await apiClient.POST('/api/v1/auth/logout');
      if (response.status === 204 || response.status === 401) {
        userMenuOpen = false;
        await invalidateAll();
        await goto(resolve('/login'));
        return;
      }
      signOutError = 'Could not sign out. Try again.';
    } catch {
      signOutError = 'Could not reach the server to sign out. Try again.';
    } finally {
      signingOut = false;
    }
  }
</script>

<svelte:window onclick={handleWindowClick} onkeydown={handleWindowKeydown} />

<div class="app-shell">
  <header class="topbar">
    <div class="topbar-inner">
      <div class="topbar-left">
        <a class="brand" href={brandHref}>
          <span class="brand-mark" aria-hidden="true">
            <svg
              width="16"
              height="16"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="2"
              stroke-linecap="round"
              stroke-linejoin="round"
            >
              <path d="M2 3h6a4 4 0 0 1 4 4v14a3 3 0 0 0-3-3H2z" />
              <path d="M22 3h-6a4 4 0 0 0-4 4v14a3 3 0 0 1 3-3h7z" />
            </svg>
          </span>
          <span>Chitragupta</span>
        </a>
        {#if data.user?.role === 'admin' && !data.user.must_change_password}
          <nav class="nav-links" aria-label="Primary">
            <a
              class="nav-link"
              href={resolve('/admin')}
              aria-current={page.url.pathname === '/admin' ? 'page' : undefined}
            >
              Users
            </a>
          </nav>
        {:else if data.user?.role === 'user' && !data.user.must_change_password}
          <nav class="nav-links" aria-label="Primary">
            <a
              class="nav-link"
              href={resolve('/profile')}
              aria-current={page.url.pathname === '/profile' ? 'page' : undefined}
            >
              Profile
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
          <div class="user-menu" bind:this={userMenuEl}>
            <button
              type="button"
              class="user-menu-btn"
              data-testid="user-menu-button"
              aria-haspopup="menu"
              aria-expanded={userMenuOpen}
              onclick={() => (userMenuOpen = !userMenuOpen)}
            >
              <span class="user-menu-name" data-testid="signed-in-user">{data.user.username}</span>
              <svg
                class="user-menu-chevron"
                class:user-menu-chevron--open={userMenuOpen}
                width="16"
                height="16"
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                stroke-width="2"
                stroke-linecap="round"
                stroke-linejoin="round"
                aria-hidden="true"
              >
                <path d="m6 9 6 6 6-6" />
              </svg>
            </button>

            {#if userMenuOpen}
              <div class="user-menu-dropdown" role="menu" data-testid="user-menu-dropdown">
                {#if !data.user.must_change_password}
                  <a
                    class="user-menu-item"
                    role="menuitem"
                    href={resolve('/change-password')}
                    aria-current={page.url.pathname === '/change-password' ? 'page' : undefined}
                    onclick={() => (userMenuOpen = false)}
                  >
                    Change Password
                  </a>
                {/if}
                <button
                  type="button"
                  role="menuitem"
                  class="user-menu-item user-menu-item--danger"
                  onclick={handleSignOut}
                  disabled={signingOut}
                >
                  {signingOut ? 'Signing Out' : 'Sign Out'}
                </button>
              </div>
            {/if}
          </div>
        {/if}
      </div>
    </div>
  </header>

  <main class="content">
    {#if signOutError}
      <div class="error-box signout-error" role="alert">
        <p>{signOutError}</p>
        <button type="button" class="button" onclick={handleSignOut} disabled={signingOut}>
          Try Again
        </button>
      </div>
    {/if}
    {@render children()}
  </main>
</div>
