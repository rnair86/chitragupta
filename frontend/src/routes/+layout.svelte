<script lang="ts">
  import { isRefused } from '#lib/api/refused.svelte.ts';
  import { goto, invalidateAll } from '$app/navigation';
  import { asset, resolve } from '$app/paths';
  import { page } from '$app/state';
  import { tick, type Snippet } from 'svelte';
  import { apiClient, resolvePostAuthPath } from '#lib/api/client.ts';
  import { hasUnsavedDrafts, signOutDrafts } from '#lib/drafts/signout.ts';
  import { browserStorage } from '#lib/drafts/storage.ts';
  import {
    THEME_OPTIONS,
    applyThemePreference,
    readThemePreference,
    writeThemePreference,
    type ThemePreference
  } from '#lib/theme.ts';
  import type { LayoutData } from './+layout.ts';
  import '../app.css';
  import '../lib/ui/notice.css';
  import '../lib/ui/option-card.css';
  import '../lib/history/diff-marks.css';
  import '../lib/profile/confirm-dialog.css';

  let { data, children }: { data: LayoutData; children: Snippet } = $props();
  let theme = $state<ThemePreference>(readThemePreference());
  let signingOut = $state(false);
  let signOutError = $state<string | null>(null);
  let userMenuOpen = $state(false);
  let userMenuEl = $state<HTMLDivElement | null>(null);
  let userMenuTriggerEl = $state<HTMLButtonElement | null>(null);
  let draftDialog = $state<HTMLDialogElement | null>(null);
  let draftCancelEl = $state<HTMLButtonElement | null>(null);
  let themeMenuOpen = $state(false);
  let themeMenuEl = $state<HTMLDivElement | null>(null);
  let themeTriggerEl = $state<HTMLButtonElement | null>(null);
  let themeListEl = $state<HTMLDivElement | null>(null);

  let themeLabel = $derived(THEME_OPTIONS.find((option) => option.value === theme)?.label ?? '');

  $effect(() => {
    applyThemePreference(theme);
  });

  let brandHref = $derived(data.user ? resolve(resolvePostAuthPath(data.user)) : resolve('/login'));

  function toggleUserMenu() {
    userMenuOpen = !userMenuOpen;
    if (userMenuOpen) themeMenuOpen = false;
  }

  function themeItems(): HTMLButtonElement[] {
    return themeListEl
      ? Array.from(themeListEl.querySelectorAll<HTMLButtonElement>('[role="menuitemradio"]'))
      : [];
  }

  // Keyboard opens move focus into the menu (onto the checked item, or the last item for
  // ArrowUp); pointer opens leave focus on the trigger.
  async function openThemeMenu(focus: 'checked' | 'last' | null) {
    userMenuOpen = false;
    themeMenuOpen = true;
    if (!focus) return;
    await tick();
    const items = themeItems();
    const target =
      focus === 'last'
        ? items.at(-1)
        : (items.find((item) => item.getAttribute('aria-checked') === 'true') ?? items[0]);
    target?.focus();
  }

  function closeThemeMenu(restoreFocus: boolean) {
    themeMenuOpen = false;
    if (restoreFocus) themeTriggerEl?.focus();
  }

  function handleThemeTriggerClick(event: MouseEvent) {
    if (themeMenuOpen) {
      closeThemeMenu(false);
      return;
    }
    // detail is 0 when Enter or Space produced the click.
    void openThemeMenu(event.detail === 0 ? 'checked' : null);
  }

  function handleThemeTriggerKeydown(event: KeyboardEvent) {
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault();
      void openThemeMenu(event.key === 'ArrowUp' ? 'last' : 'checked');
    }
  }

  function handleThemeMenuKeydown(event: KeyboardEvent) {
    const items = themeItems();
    const current = items.indexOf(document.activeElement as HTMLButtonElement);
    let next: number;
    switch (event.key) {
      case 'ArrowDown':
        next = (current + 1) % items.length;
        break;
      case 'ArrowUp':
        next = current <= 0 ? items.length - 1 : current - 1;
        break;
      case 'Home':
        next = 0;
        break;
      case 'End':
        next = items.length - 1;
        break;
      case 'Escape':
        event.preventDefault();
        event.stopPropagation();
        closeThemeMenu(true);
        return;
      case 'Tab':
        // Shift+Tab lands on the trigger, which focusout treats as staying inside the menu.
        if (event.shiftKey) {
          event.preventDefault();
          closeThemeMenu(true);
        }
        return;
      default:
        return;
    }
    event.preventDefault();
    items[next]?.focus();
  }

  // Tab moves focus out of the menu; close it without pulling focus back.
  function handleThemeFocusOut(event: FocusEvent) {
    const next = event.relatedTarget;
    if (themeMenuOpen && themeMenuEl && next instanceof Node && !themeMenuEl.contains(next)) {
      themeMenuOpen = false;
    }
  }

  function chooseTheme(next: ThemePreference) {
    theme = next;
    writeThemePreference(next);
    closeThemeMenu(true);
  }

  function handleWindowClick(event: MouseEvent) {
    const target = event.target;
    if (!(target instanceof Node)) return;
    if (userMenuOpen && userMenuEl && !userMenuEl.contains(target)) {
      userMenuOpen = false;
    }
    if (themeMenuOpen && themeMenuEl && !themeMenuEl.contains(target)) {
      themeMenuOpen = false;
    }
  }

  function handleWindowKeydown(event: KeyboardEvent) {
    if (event.key !== 'Escape') return;
    if (userMenuOpen) {
      userMenuOpen = false;
    }
    if (themeMenuOpen) {
      closeThemeMenu(themeMenuEl?.contains(document.activeElement) ?? false);
    }
  }

  // Signing out deletes the member's local drafts, so ask first when there are any.
  function handleSignOut() {
    if (signingOut || !data.user) return;
    if (!hasUnsavedDrafts(browserStorage(), data.user.id)) {
      void signOut();
      return;
    }
    userMenuOpen = false;
    draftDialog?.showModal();
    draftCancelEl?.focus();
  }

  function confirmSignOut() {
    draftDialog?.close();
    void signOut();
  }

  function cancelSignOut() {
    draftDialog?.close();
    userMenuTriggerEl?.focus();
  }

  async function signOut() {
    const userId = data.user?.id;
    if (signingOut || !userId) return;
    signingOut = true;
    signOutError = null;
    try {
      const { response } = await apiClient.POST('/api/v1/auth/logout');
      if (response.status === 204 || response.status === 401) {
        // Only once the session is over: a failed sign out must not cost the member a draft.
        signOutDrafts(browserStorage(), userId);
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

{#snippet themeIcon(pref: ThemePreference)}
  <svg
    width="18"
    height="18"
    viewBox="0 0 24 24"
    fill="none"
    stroke="currentColor"
    stroke-width="2"
    stroke-linecap="round"
    stroke-linejoin="round"
    aria-hidden="true"
  >
    {#if pref === 'light'}
      <circle cx="12" cy="12" r="4" />
      <path
        d="M12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M6.34 17.66l-1.41 1.41M19.07 4.93l-1.41 1.41"
      />
    {:else if pref === 'dark'}
      <path d="M12 3a6 6 0 0 0 9 9 9 9 0 1 1-9-9Z" />
    {:else}
      <rect x="2" y="3" width="20" height="14" rx="2" />
      <path d="M8 21h8M12 17v4" />
    {/if}
  </svg>
{/snippet}

<!-- A refused member's header and page go at once, ahead of the reload. -->
{#if !isRefused()}
  <div class="app-shell">
    <header class="topbar">
      <div class="topbar-inner">
        <a class="brand" href={brandHref}>
          <span class="brand-mark">
            <img
              src={asset('android-chrome-192x192.png')}
              width="28"
              height="28"
              alt=""
              data-testid="brand-logo"
            />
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
            <a
              class="nav-link"
              href={resolve('/documents')}
              aria-current={page.url.pathname.startsWith('/documents') ? 'page' : undefined}
            >
              Documents
            </a>
            <a
              class="nav-link"
              href={resolve('/tokens')}
              aria-current={page.url.pathname === '/tokens' ? 'page' : undefined}
            >
              API Tokens
            </a>
          </nav>
        {/if}

        <div class="topbar-controls">
          <div class="theme-menu" bind:this={themeMenuEl} onfocusout={handleThemeFocusOut}>
            <button
              type="button"
              class="theme-menu-btn"
              data-testid="theme-menu-button"
              data-theme-icon={theme}
              aria-haspopup="menu"
              aria-expanded={themeMenuOpen}
              aria-label="Color theme: {themeLabel}"
              title="Color theme"
              bind:this={themeTriggerEl}
              onclick={handleThemeTriggerClick}
              onkeydown={handleThemeTriggerKeydown}
            >
              {@render themeIcon(theme)}
            </button>

            {#if themeMenuOpen}
              <div
                class="theme-menu-dropdown"
                role="menu"
                tabindex="-1"
                aria-label="Color theme"
                data-testid="theme-menu-dropdown"
                bind:this={themeListEl}
                onkeydown={handleThemeMenuKeydown}
              >
                {#each THEME_OPTIONS as option (option.value)}
                  <button
                    type="button"
                    role="menuitemradio"
                    class="theme-menu-item"
                    tabindex="-1"
                    aria-checked={theme === option.value}
                    onclick={() => chooseTheme(option.value)}
                    onpointermove={(event) => event.currentTarget.focus()}
                  >
                    <span class="theme-menu-item-icon">{@render themeIcon(option.value)}</span>
                    <span class="theme-menu-item-label">{option.label}</span>
                    <svg
                      class="theme-menu-check"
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
                      <path d="M20 6 9 17l-5-5" />
                    </svg>
                  </button>
                {/each}
              </div>
            {/if}
          </div>

          {#if data.user}
            <div class="user-menu" bind:this={userMenuEl}>
              <button
                type="button"
                class="user-menu-btn"
                data-testid="user-menu-button"
                bind:this={userMenuTriggerEl}
                aria-haspopup="menu"
                aria-expanded={userMenuOpen}
                onclick={toggleUserMenu}
              >
                <span class="user-menu-name" data-testid="signed-in-user">
                  {data.user.username}
                </span>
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
      <!-- A different member must never inherit the previous page's state, drafts or one-time secrets. -->
      {#key data.user?.id}
        {@render children()}
      {/key}
    </main>

    <dialog
      class="confirm-dialog profile-confirm"
      bind:this={draftDialog}
      aria-labelledby="signout-drafts-title"
      aria-describedby="signout-drafts-body"
      oncancel={(event) => {
        event.preventDefault();
        cancelSignOut();
      }}
      data-testid="signout-drafts-dialog"
    >
      <h2 id="signout-drafts-title" class="confirm-title">Sign out and delete unsaved drafts?</h2>
      <p id="signout-drafts-body" class="confirm-body">
        You have resume edits that are not saved. They exist only in this browser, and signing out
        deletes them.
      </p>
      <div class="confirm-actions">
        <button type="button" class="button" bind:this={draftCancelEl} onclick={cancelSignOut}>
          Cancel
        </button>
        <button type="button" class="button button--danger-solid" onclick={confirmSignOut}>
          Sign Out and Delete Drafts
        </button>
      </div>
    </dialog>
  </div>
{/if}
