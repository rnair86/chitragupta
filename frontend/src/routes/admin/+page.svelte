<script lang="ts">
  import { goto, invalidateAll } from '$app/navigation';
  import { resolve } from '$app/paths';
  import {
    MEMBER_CONFLICT_NOTICE,
    createApiClient,
    formatCreateUserError,
    isPasswordChangeGate
  } from '#lib/api/client.ts';
  import type { PageData } from './$types';

  let { data }: { data: PageData } = $props();

  let username = $state('');
  let canEditTemplates = $state(false);
  let creating = $state(false);
  let createError = $state<string | null>(null);
  // Held in page state only; it is never stored, so a reload makes it unrecoverable by design.
  let issued = $state<{ username: string; password: string } | null>(null);
  // A refused read means the account on screen is unconfirmed; never keep its one-time secret visible.
  $effect(() => {
    if (data.memberConflict) issued = null;
  });
  let passwordField = $state<HTMLTextAreaElement | null>(null);

  const dateFormat = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium' });

  function formatDate(value: string): string {
    return dateFormat.format(new Date(value));
  }

  function statusOf(user: { disabled_at: string | null; must_change_password: boolean }): string {
    if (user.disabled_at) return 'Disabled';
    return user.must_change_password ? 'Password change pending' : 'Active';
  }

  async function handleCreate(event: SubmitEvent) {
    event.preventDefault();
    if (creating) return;
    creating = true;
    createError = null;
    issued = null;
    try {
      const {
        data: body,
        error,
        response
      } = await createApiClient(undefined, data.memberId).POST('/api/v1/admin/users', {
        body: { username, can_edit_templates: canEditTemplates }
      });
      if (isPasswordChangeGate(response.status, error)) {
        await goto(resolve('/change-password'));
        return;
      }
      if (!response.ok || !body) {
        createError = formatCreateUserError(response.status, error);
        return;
      }
      if (!data.memberConflict) {
        issued = { username: body.user.username, password: body.temporary_password };
      }
      username = '';
      canEditTemplates = false;
      await invalidateAll();
    } catch {
      createError = 'Could not reach the server. Try again.';
    } finally {
      creating = false;
    }
  }

  // A page restored from the back/forward cache after sign-out must not still show the secret.
  function wipeIssuedPassword() {
    if (passwordField) passwordField.value = '';
    issued = null;
  }

  function selectPassword() {
    passwordField?.focus();
    passwordField?.select();
  }
</script>

<svelte:window onpagehide={wipeIssuedPassword} />

<section class="page-header" aria-labelledby="admin-heading">
  <h1 id="admin-heading">Users</h1>
  <p class="lead">
    Manage household accounts for this Chitragupta instance. New members sign in with a temporary
    password and must change it before using anything else.
  </p>
</section>

<section class="panel" aria-labelledby="create-heading">
  <div class="panel-header">
    <h2 id="create-heading">Create user</h2>
  </div>

  {#if createError}
    <div class="error-box" role="alert" data-testid="create-error">
      <p>{createError}</p>
      {#if createError === MEMBER_CONFLICT_NOTICE}
        <button type="button" class="button" onclick={() => window.location.reload()}>
          Reload
        </button>
      {/if}
    </div>
  {/if}

  <form class="inline-form" onsubmit={handleCreate} novalidate>
    <div class="field">
      <label class="field-label" for="new-username">Username</label>
      <input
        id="new-username"
        name="username"
        type="text"
        class="input"
        autocomplete="off"
        autocapitalize="none"
        spellcheck="false"
        required
        readonly={creating}
        bind:value={username}
      />
    </div>
    <label class="check-row">
      <input type="checkbox" bind:checked={canEditTemplates} disabled={creating} />
      <span>Can edit templates</span>
    </label>
    <button type="submit" class="button button--primary" disabled={creating}>
      {creating ? 'Creating' : 'Create User'}
    </button>
  </form>

  {#if issued && !data.memberConflict}
    <div class="secret-box" role="status" data-testid="temporary-password-box">
      <h3>Temporary password for {issued.username}</h3>
      <p class="lead">
        This is shown once and cannot be retrieved again. Give it to the member now; they must
        change it at first sign-in.
      </p>
      <label class="field-label" for="temporary-password">Temporary password</label>
      <textarea
        id="temporary-password"
        class="secret-field"
        rows="1"
        readonly
        spellcheck="false"
        bind:this={passwordField}
        onfocus={(event) => event.currentTarget.select()}
        value={issued.password}></textarea>
      <div class="secret-actions">
        <button type="button" class="button" onclick={selectPassword}>Select Password</button>
        <button type="button" class="button button--quiet" onclick={() => (issued = null)}>
          Done
        </button>
      </div>
      <p class="help-hint">
        To copy, tap Select Password, then use your device's copy command (Ctrl+C or Cmd+C on a
        keyboard, or Copy from the touch menu).
      </p>
    </div>
  {/if}
</section>

<section class="panel" aria-labelledby="users-heading">
  <div class="panel-header">
    <h2 id="users-heading">Household accounts</h2>
  </div>

  {#if data.error}
    <div class="error-box" role="alert">
      <p>{data.error}</p>
      {#if data.memberConflict}
        <button type="button" class="button" onclick={() => window.location.reload()}>
          Reload
        </button>
      {:else}
        <button type="button" class="button" onclick={() => invalidateAll()}>Try Again</button>
      {/if}
    </div>
  {:else}
    <div class="table-wrap">
      <table class="data-table" data-testid="users-table">
        <thead>
          <tr>
            <th scope="col">Username</th>
            <th scope="col">Role</th>
            <th scope="col">Status</th>
            <th scope="col">Created</th>
          </tr>
        </thead>
        <tbody>
          {#each data.users as user (user.id)}
            <tr data-testid="user-row">
              <th scope="row">{user.username}</th>
              <td>{user.role}</td>
              <td>{statusOf(user)}</td>
              <td>{formatDate(user.created_at)}</td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>

    <ul class="card-list" aria-label="Household accounts">
      {#each data.users as user (user.id)}
        <li class="user-card" data-testid="user-card">
          <strong>{user.username}</strong>
          <dl class="meta-list">
            <dt>Role</dt>
            <dd>{user.role}</dd>
            <dt>Status</dt>
            <dd>{statusOf(user)}</dd>
            <dt>Created</dt>
            <dd>{formatDate(user.created_at)}</dd>
          </dl>
        </li>
      {/each}
    </ul>
  {/if}
</section>
