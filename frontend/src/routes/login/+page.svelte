<script lang="ts">
  import { goto, invalidateAll } from '$app/navigation';
  import { resolve } from '$app/paths';
  import { apiClient, formatLoginError, resolvePostAuthPath } from '#lib/api/client.ts';

  let username = $state('');
  let password = $state('');
  let errorMessage = $state<string | null>(null);
  let submitting = $state(false);

  async function handleSubmit(event: SubmitEvent) {
    event.preventDefault();
    if (submitting) return;
    errorMessage = null;
    submitting = true;

    try {
      const { data, error, response } = await apiClient.POST('/api/v1/auth/login', {
        body: { username, password }
      });

      if (!response.ok || !data) {
        errorMessage = formatLoginError(response.status, error);
        return;
      }

      await invalidateAll();
      await goto(resolve(resolvePostAuthPath(data)));
    } catch {
      errorMessage = 'Could not reach the server. Verify the service is running and try again.';
    } finally {
      submitting = false;
    }
  }
</script>

<section class="auth-wrap" aria-labelledby="sign-in-heading">
  <div class="auth-card">
    <div class="auth-header">
      <h1 id="sign-in-heading">Sign In</h1>
      <p class="lead">Sign in to manage your career profile and tailored documents.</p>
    </div>

    {#if errorMessage}
      <div class="error-box" role="alert" data-testid="login-error">
        <p>{errorMessage}</p>
      </div>
    {/if}

    <form class="auth-form" onsubmit={handleSubmit} novalidate>
      <div class="field">
        <label class="field-label" for="username">Username</label>
        <input
          id="username"
          name="username"
          type="text"
          class="input"
          autocomplete="username"
          autocapitalize="none"
          spellcheck="false"
          required
          disabled={submitting}
          bind:value={username}
        />
      </div>

      <div class="field">
        <label class="field-label" for="password">Password</label>
        <input
          id="password"
          name="password"
          type="password"
          class="input"
          autocomplete="current-password"
          required
          disabled={submitting}
          bind:value={password}
        />
      </div>

      <button type="submit" class="button button--primary button--full" disabled={submitting}>
        {submitting ? 'Signing In' : 'Sign In'}
      </button>
    </form>

    <p class="help-hint">Need an account or password reset? Ask your household admin.</p>
  </div>
</section>
