<script lang="ts">
  import { goto, invalidateAll } from '$app/navigation';
  import { resolve } from '$app/paths';
  import {
    MEMBER_CONFLICT_NOTICE,
    createApiClient,
    formatChangePasswordError
  } from '#lib/api/client.ts';
  import type { LayoutData } from '../+layout.ts';

  let { data }: { data: { user: LayoutData['user'] } } = $props();

  const MIN_LENGTH = 12;

  let currentPassword = $state('');
  let newPassword = $state('');
  let confirmPassword = $state('');
  let errorMessage = $state<string | null>(null);
  let submitting = $state(false);

  let forced = $derived(data.user?.must_change_password === true);

  async function handleSubmit(event: SubmitEvent) {
    event.preventDefault();
    if (submitting) return;
    errorMessage = null;
    if (newPassword.length < MIN_LENGTH) {
      errorMessage = `New password must be at least ${MIN_LENGTH} characters.`;
      return;
    }
    if (newPassword !== confirmPassword) {
      errorMessage = 'New password and confirmation do not match.';
      return;
    }
    submitting = true;
    try {
      const { error, response } = await createApiClient(undefined, data.user?.id).POST(
        '/api/v1/auth/change-password',
        {
          body: { current_password: currentPassword, new_password: newPassword }
        }
      );
      if (!response.ok) {
        errorMessage = formatChangePasswordError(response.status, error);
        return;
      }
      currentPassword = '';
      newPassword = '';
      confirmPassword = '';
      // The server cleared must_change_password; reload the user so the redirect rules see it.
      await invalidateAll();
      await goto(resolve(data.user?.role === 'admin' ? '/admin' : '/'));
    } catch {
      errorMessage = 'Could not reach the server. Try again.';
    } finally {
      submitting = false;
    }
  }
</script>

<section class="auth-wrap" aria-labelledby="change-password-heading">
  <div class="auth-card">
    <div class="auth-header">
      <h1 id="change-password-heading">Change Password</h1>
      {#if forced}
        <p class="lead" data-testid="forced-change-notice">
          Your account uses a temporary password. Choose a new one to continue.
        </p>
      {:else}
        <p class="lead">Choose a new password. Your other sessions will be signed out.</p>
      {/if}
    </div>

    {#if errorMessage}
      <div class="error-box" role="alert" data-testid="change-password-error">
        <p>{errorMessage}</p>
        {#if errorMessage === MEMBER_CONFLICT_NOTICE}
          <button type="button" class="button" onclick={() => window.location.reload()}>
            Reload
          </button>
        {/if}
      </div>
    {/if}

    <form class="auth-form" onsubmit={handleSubmit} novalidate>
      <div class="field">
        <label class="field-label" for="current-password">Current Password</label>
        <input
          id="current-password"
          name="current_password"
          type="password"
          class="input"
          autocomplete="current-password"
          required
          readonly={submitting}
          bind:value={currentPassword}
        />
      </div>

      <div class="field">
        <label class="field-label" for="new-password">New Password</label>
        <input
          id="new-password"
          name="new_password"
          type="password"
          class="input"
          autocomplete="new-password"
          minlength={MIN_LENGTH}
          required
          aria-describedby="new-password-hint"
          readonly={submitting}
          bind:value={newPassword}
        />
        <span class="field-hint" id="new-password-hint">At least {MIN_LENGTH} characters.</span>
      </div>

      <div class="field">
        <label class="field-label" for="confirm-password">Confirm New Password</label>
        <input
          id="confirm-password"
          name="confirm_password"
          type="password"
          class="input"
          autocomplete="new-password"
          required
          readonly={submitting}
          bind:value={confirmPassword}
        />
      </div>

      <button type="submit" class="button button--primary button--full" disabled={submitting}>
        {submitting ? 'Saving' : 'Change Password'}
      </button>
    </form>
  </div>
</section>
