<script lang="ts">
  import { goto, invalidateAll } from '$app/navigation';
  import { resolve } from '$app/paths';
  import {
    createApiClient,
    formatCreateTokenError,
    MEMBER_CONFLICT_NOTICE,
    isMemberConflict,
    isPasswordChangeGate,
    type ApiToken
  } from '#lib/api/client.ts';
  import {
    ALL_SCOPES,
    TOKEN_PRESETS,
    buildMcpConfigSnippet,
    formatTTLDuration,
    hasProfileWriteScope,
    normalizeSelectedScopes,
    scopesForPreset,
    type TokenPreset,
    type TokenScope
  } from '#lib/tokens/token-form.ts';
  import CopyField from '#lib/ui/CopyField.svelte';
  import type { PageData } from './$types';

  let { data }: { data: PageData } = $props();

  let tokenName = $state('');
  let nameInputEl = $state<HTMLInputElement | null>(null);
  let preset = $state<TokenPreset>('tailoring');
  let useAdvanced = $state(false);
  let advancedScopes = $state<TokenScope[]>(['read', 'documents:write']);
  let expiryChoice = $state<string>('default');

  let creating = $state(false);
  let createError = $state<string | null>(null);
  let nameError = $state<string | null>(null);

  // Held strictly in transient page state so reload or navigation discards the credential.
  let issued = $state<{ token: ApiToken; plaintext: string; mcpConfig: string } | null>(null);
  // A refused read means the account on screen is unconfirmed; never keep its one-time secret visible.
  $effect(() => {
    if (data.memberConflict) issued = null;
  });
  let rawCopyField = $state<CopyField | null>(null);
  let configCopyField = $state<CopyField | null>(null);

  let pendingRevoke = $state<ApiToken | null>(null);
  let revoking = $state(false);
  let revokeError = $state<string | null>(null);
  let statusMessage = $state<string | null>(null);
  let revokeDialogEl = $state<HTMLDialogElement | null>(null);

  const dateFormat = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium' });
  const dateTimeFormat = new Intl.DateTimeFormat(undefined, {
    dateStyle: 'medium',
    timeStyle: 'short'
  });

  const effectiveScopes = $derived<TokenScope[]>(
    useAdvanced ? normalizeSelectedScopes(advancedScopes) : scopesForPreset(preset)
  );
  const includesProfileWrite = $derived(hasProfileWriteScope(effectiveScopes));
  const profilePolicyLabel = $derived(formatTTLDuration(data.profileTokenTTLSeconds));

  const expiryOptions = $derived.by(() => {
    const cap = data.profileTokenTTLSeconds;
    if (includesProfileWrite) {
      const opts: { value: string; label: string }[] = [
        { value: 'default', label: `Automatic (${profilePolicyLabel} policy limit)` }
      ];
      for (const [seconds, label] of [
        [3600, '1 hour'],
        [6 * 3600, '6 hours'],
        [12 * 3600, '12 hours']
      ] as const) {
        if (seconds < cap) {
          opts.push({ value: String(seconds), label });
        }
      }
      return opts;
    }
    return [
      { value: 'default', label: 'Never expires' },
      { value: String(7 * 86400), label: '7 days' },
      { value: String(30 * 86400), label: '30 days' },
      { value: String(90 * 86400), label: '90 days' },
      { value: String(365 * 86400), label: '365 days' }
    ];
  });

  $effect(() => {
    const validValues = new Set(expiryOptions.map((o) => o.value));
    if (!validValues.has(expiryChoice)) {
      expiryChoice = 'default';
    }
  });

  function selectPreset(next: TokenPreset) {
    preset = next;
    advancedScopes = scopesForPreset(next);
  }

  function toggleAdvancedMode(checked: boolean) {
    useAdvanced = checked;
    if (checked) {
      advancedScopes = scopesForPreset(preset);
    }
  }

  function toggleScope(scope: TokenScope, checked: boolean) {
    const next = checked
      ? [...advancedScopes, scope, ...(scope !== 'read' ? (['read'] as const) : [])]
      : advancedScopes.filter((item) => item !== scope);
    advancedScopes = normalizeSelectedScopes(next);
  }

  function isReadImplied(): boolean {
    return advancedScopes.includes('documents:write') || advancedScopes.includes('profile:write');
  }

  function formatDate(value: string): string {
    return dateFormat.format(new Date(value));
  }

  function formatExpiry(value: string | null): string {
    if (!value) return 'Never';
    return dateTimeFormat.format(new Date(value));
  }

  function isExpired(value: string | null): boolean {
    if (!value) return false;
    return new Date(value).getTime() <= Date.now();
  }

  function formatLastUsed(value: string | null): string {
    if (!value) return 'Never';
    return dateTimeFormat.format(new Date(value));
  }

  async function handleCreate(event: SubmitEvent) {
    event.preventDefault();
    if (creating) return;

    createError = null;
    nameError = null;
    statusMessage = null;

    const trimmedName = tokenName.trim();
    if (!trimmedName) {
      nameError = 'Enter a token name so you can recognize it later.';
      nameInputEl?.focus();
      return;
    }
    if (effectiveScopes.length === 0) {
      createError = 'Choose at least one scope.';
      return;
    }

    creating = true;
    issued = null;
    try {
      const expiresInSeconds =
        expiryChoice === 'default' ? undefined : Number.parseInt(expiryChoice, 10);
      const {
        data: body,
        error,
        response
      } = await createApiClient(undefined, data.memberId).POST('/api/v1/tokens', {
        body: {
          name: trimmedName,
          scopes: effectiveScopes,
          ...(expiresInSeconds !== undefined ? { expires_in_seconds: expiresInSeconds } : {})
        }
      });
      if (isPasswordChangeGate(response.status, error)) {
        await goto(resolve('/change-password'));
        return;
      }
      if (!response.ok || !body) {
        if (response.status === 400 && error?.details?.[0]?.field === 'name') {
          nameError = formatCreateTokenError(response.status, error);
          nameInputEl?.focus();
        } else {
          createError = formatCreateTokenError(response.status, error);
        }
        return;
      }

      const origin = typeof window !== 'undefined' ? window.location.origin : '';
      // The read is refused, so the account is unconfirmed; never surface the one-time secret.
      if (!data.memberConflict) {
        issued = {
          token: body.token,
          plaintext: body.plaintext,
          mcpConfig: buildMcpConfigSnippet(origin, body.plaintext)
        };
      }
      tokenName = '';
      preset = 'tailoring';
      useAdvanced = false;
      advancedScopes = scopesForPreset('tailoring');
      expiryChoice = 'default';
      await invalidateAll();
    } catch {
      createError = 'Could not reach the server. Try again.';
    } finally {
      creating = false;
    }
  }

  function wipeIssued() {
    rawCopyField?.clear();
    configCopyField?.clear();
    issued = null;
  }

  function openRevokeDialog(token: ApiToken) {
    if (revoking) return;
    revokeError = null;
    statusMessage = null;
    pendingRevoke = token;
    revokeDialogEl?.showModal();
  }

  async function handleDialogClose() {
    if (!revokeDialogEl) return;
    const action = revokeDialogEl.returnValue;
    revokeDialogEl.returnValue = '';
    const target = pendingRevoke;
    if (action !== 'revoke' || !target || revoking) {
      pendingRevoke = null;
      return;
    }
    revoking = true;
    revokeError = null;
    try {
      const { error, response } = await createApiClient(undefined, data.memberId).DELETE(
        '/api/v1/tokens/{token_id}',
        {
          params: { path: { token_id: target.id } }
        }
      );
      if (isPasswordChangeGate(response.status, error)) {
        await goto(resolve('/change-password'));
        return;
      }
      if (response.status === 204 || response.status === 404) {
        if (issued?.token.id === target.id) {
          wipeIssued();
        }
        statusMessage = `Revoked "${target.name}".`;
        await invalidateAll();
        return;
      }
      revokeError = isMemberConflict(response.status, error)
        ? MEMBER_CONFLICT_NOTICE
        : error?.message || 'Could not revoke that token. Try again.';
    } catch {
      revokeError = 'Could not reach the server to revoke the token. Try again.';
    } finally {
      revoking = false;
      if (pendingRevoke?.id === target.id) {
        pendingRevoke = null;
      }
    }
  }
</script>

<svelte:window onpagehide={wipeIssued} />

<section class="page-header" aria-labelledby="tokens-heading">
  <h1 id="tokens-heading">API Tokens</h1>
  <p class="lead">
    Create scoped Bearer tokens so local AI agents can connect to this instance over MCP. Tokens are
    shown once at creation and can be revoked at any time.
  </p>
</section>

{#if issued && !data.memberConflict}
  <section
    class="token-callout"
    aria-labelledby="created-token-heading"
    data-testid="created-token-box"
  >
    <div class="token-callout-header">
      <div class="token-callout-title" role="status">
        <svg
          width="20"
          height="20"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="1.75"
          stroke-linecap="round"
          stroke-linejoin="round"
          aria-hidden="true"
        >
          <circle cx="12" cy="12" r="10" />
          <path d="m9 12 2 2 4-4" />
        </svg>
        <h2 id="created-token-heading">Token created. Copy it now; it will not be shown again.</h2>
      </div>
      <button type="button" class="button button--quiet" onclick={wipeIssued}>Done</button>
    </div>

    <div class="token-callout-meta">
      <span class="token-callout-name">{issued.token.name}</span>
      <span class="scope-list">
        {#each issued.token.scopes as scope (scope)}
          <span class="scope-pill">{scope}</span>
        {/each}
      </span>
      <span class="token-callout-expiry">
        {issued.token.expires_at
          ? `Expires ${formatExpiry(issued.token.expires_at)}`
          : 'Does not expire'}
      </span>
    </div>

    <CopyField
      bind:this={rawCopyField}
      id="new-api-token"
      label="API Token"
      value={issued.plaintext}
      rows={1}
      buttonLabel="Select Token"
      primaryAction={true}
      testId="raw-token-copy"
      hint="Tap Select Token, then copy with Ctrl+C, Cmd+C, or Copy from your touch menu."
    />

    <details class="mcp-details" data-testid="mcp-config-details">
      <summary class="mcp-summary">
        <svg
          class="mcp-chevron"
          width="18"
          height="18"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="1.75"
          stroke-linecap="round"
          stroke-linejoin="round"
          aria-hidden="true"
        >
          <path d="m6 9 6 6 6-6" />
        </svg>
        <span>Minimal MCP Client Config</span>
      </summary>
      <div class="mcp-details-body">
        <CopyField
          bind:this={configCopyField}
          id="mcp-client-config"
          label="Minimal MCP Client Config"
          value={issued.mcpConfig}
          rows={10}
          buttonLabel="Select Config"
          testId="mcp-config-copy"
          hint="Paste into your local MCP client configuration. Includes your full Bearer token and this instance's /mcp URL."
        />
      </div>
    </details>
  </section>
{/if}

<section class="panel" aria-labelledby="create-token-heading">
  <div class="panel-header">
    <h2 id="create-token-heading">Create New Token</h2>
  </div>

  {#if createError}
    <div class="error-box form-error" role="alert" data-testid="create-token-error">
      <p>{createError}</p>
      {#if createError === MEMBER_CONFLICT_NOTICE}
        <button type="button" class="button" onclick={() => window.location.reload()}>
          Reload
        </button>
      {/if}
    </div>
  {/if}

  <form
    class="token-form"
    onsubmit={handleCreate}
    novalidate
    aria-labelledby="create-token-heading"
  >
    <div class="field token-name-field">
      <label class="field-label" for="token-name">Token Name</label>
      <input
        id="token-name"
        name="name"
        type="text"
        class="input"
        placeholder="Claude Code - Workstation"
        maxlength="100"
        autocomplete="off"
        required
        readonly={creating}
        aria-invalid={nameError ? 'true' : undefined}
        aria-describedby={nameError ? 'token-name-error' : 'token-name-hint'}
        bind:this={nameInputEl}
        bind:value={tokenName}
        oninput={() => {
          if (nameError) nameError = null;
        }}
      />
      <p id="token-name-hint" class="field-hint">
        Name the device or agent so you can identify and revoke it later.
      </p>
      {#if nameError}
        <p id="token-name-error" class="inline-error" role="alert">{nameError}</p>
      {/if}
    </div>

    <fieldset class="preset-fieldset" disabled={useAdvanced || creating}>
      <legend class="field-label">Scope Preset</legend>
      <div class="preset-grid">
        {#each TOKEN_PRESETS as option (option.id)}
          <label class="preset-card" class:preset-card--muted={useAdvanced}>
            <input
              type="radio"
              name="preset"
              value={option.id}
              checked={preset === option.id}
              onchange={() => selectPreset(option.id)}
            />
            <span class="preset-content">
              <span class="preset-title">{option.label}</span>
              <span class="preset-desc">{option.description}</span>
              <span class="scope-list">
                {#each option.scopes as scope (scope)}
                  <span class="scope-pill">{scope}</span>
                {/each}
              </span>
            </span>
          </label>
        {/each}
      </div>
    </fieldset>

    <div class="advanced-toggle">
      <label class="check-row">
        <input
          type="checkbox"
          checked={useAdvanced}
          disabled={creating}
          onchange={(event) => toggleAdvancedMode(event.currentTarget.checked)}
        />
        <span>Advanced scopes</span>
      </label>
    </div>

    {#if useAdvanced}
      <fieldset class="advanced-fieldset" disabled={creating} data-testid="advanced-scopes-group">
        <legend class="field-label">Custom Scopes</legend>
        <div class="advanced-list">
          {#each ALL_SCOPES as scopeOption (scopeOption.value)}
            {@const checked = effectiveScopes.includes(scopeOption.value)}
            {@const lockedRead = scopeOption.value === 'read' && isReadImplied()}
            <label class="scope-check-row">
              <input
                type="checkbox"
                name="scopes"
                value={scopeOption.value}
                {checked}
                disabled={creating || lockedRead}
                onchange={(event) => toggleScope(scopeOption.value, event.currentTarget.checked)}
              />
              <span class="scope-check-text">
                <span class="code-value">{scopeOption.label}</span>
                <span class="field-hint">
                  {lockedRead ? 'Implied by selected write scope.' : scopeOption.hint}
                </span>
              </span>
            </label>
          {/each}
        </div>
      </fieldset>
    {/if}

    {#if includesProfileWrite}
      <div class="policy-note" role="note" data-testid="profile-ttl-policy">
        <p>
          Tokens with <span class="code-value">profile:write</span> expire automatically within
          <strong>{profilePolicyLabel}</strong> (configured
          <span class="code-value">PROFILE_TOKEN_TTL</span>
          policy, 24 hours by default). Agent profile editing becomes available in Phase 9.
        </p>
      </div>
    {/if}

    <div class="form-footer-row">
      <div class="field expiry-field">
        <label class="field-label" for="token-expiry">Expiration</label>
        <select
          id="token-expiry"
          name="expires_in_seconds"
          class="input"
          disabled={creating}
          bind:value={expiryChoice}
        >
          {#each expiryOptions as opt (opt.value)}
            <option value={opt.value}>{opt.label}</option>
          {/each}
        </select>
      </div>

      <button type="submit" class="button button--primary create-btn" disabled={creating}>
        {creating ? 'Creating' : 'Create Token'}
      </button>
    </div>
  </form>
</section>

<section class="panel" aria-labelledby="active-tokens-heading">
  <div class="panel-header">
    <h2 id="active-tokens-heading">Active Tokens</h2>
  </div>

  {#if statusMessage}
    <p class="status-note" role="status" data-testid="tokens-status">{statusMessage}</p>
  {/if}

  {#if revokeError}
    <div class="error-box form-error" role="alert" data-testid="revoke-error">
      <p>{revokeError}</p>
      {#if revokeError === MEMBER_CONFLICT_NOTICE}
        <button type="button" class="button" onclick={() => window.location.reload()}>
          Reload
        </button>
      {/if}
    </div>
  {/if}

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
  {:else if data.tokens.length === 0}
    <p class="lead empty-state" data-testid="tokens-empty">
      No active API tokens yet. Create a token above to connect a local AI agent over MCP.
    </p>
  {:else}
    <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
    <div class="table-wrap" tabindex="0" role="region" aria-labelledby="active-tokens-heading">
      <table class="data-table tokens-table" data-testid="tokens-table">
        <thead>
          <tr>
            <th scope="col">Name</th>
            <th scope="col">Scopes</th>
            <th scope="col">Created</th>
            <th scope="col">Expires</th>
            <th scope="col">Last Used</th>
            <th scope="col" class="action-col">Action</th>
          </tr>
        </thead>
        <tbody>
          {#each data.tokens as token (token.id)}
            <tr data-testid="token-row">
              <th scope="row">{token.name}</th>
              <td>
                <div class="scope-list">
                  {#each token.scopes as scope (scope)}
                    <span class="scope-pill">{scope}</span>
                  {/each}
                </div>
              </td>
              <td class="mono-cell">{formatDate(token.created_at)}</td>
              <td class="mono-cell">
                <span>{formatExpiry(token.expires_at)}</span>
                {#if isExpired(token.expires_at)}
                  <span class="status-badge status-badge--error">Expired</span>
                {/if}
              </td>
              <td class="mono-cell">{formatLastUsed(token.last_used_at)}</td>
              <td class="action-col">
                <button
                  type="button"
                  class="button button--ghost-danger"
                  disabled={revoking}
                  onclick={() => openRevokeDialog(token)}
                >
                  Revoke
                </button>
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>

    <ul class="card-list" aria-label="Active API tokens">
      {#each data.tokens as token (token.id)}
        <li class="user-card token-card" data-testid="token-card">
          <div class="token-card-header">
            <strong>{token.name}</strong>
            <button
              type="button"
              class="button button--ghost-danger"
              disabled={revoking}
              onclick={() => openRevokeDialog(token)}
            >
              Revoke
            </button>
          </div>
          <div class="scope-list">
            {#each token.scopes as scope (scope)}
              <span class="scope-pill">{scope}</span>
            {/each}
          </div>
          <dl class="meta-list token-card-meta">
            <dt>Created</dt>
            <dd>{formatDate(token.created_at)}</dd>
            <dt>Expires</dt>
            <dd>
              {formatExpiry(token.expires_at)}
              {#if isExpired(token.expires_at)}
                <span class="status-badge status-badge--error">Expired</span>
              {/if}
            </dd>
            <dt>Last Used</dt>
            <dd>{formatLastUsed(token.last_used_at)}</dd>
          </dl>
        </li>
      {/each}
    </ul>
  {/if}
</section>

<dialog
  class="confirm-dialog"
  aria-labelledby="revoke-dialog-title"
  bind:this={revokeDialogEl}
  onclose={handleDialogClose}
>
  <h2 id="revoke-dialog-title">Revoke API token</h2>
  <p class="dialog-body">
    Revoke <strong>{pendingRevoke?.name ?? ''}</strong>? Any local agent using this token will lose
    access immediately.
  </p>
  <form method="dialog" class="dialog-actions">
    <!-- svelte-ignore a11y_autofocus -->
    <button type="submit" value="cancel" class="button button--quiet" autofocus>Cancel</button>
    <button type="submit" value="revoke" class="button button--danger-solid" disabled={revoking}>
      Revoke Token
    </button>
  </form>
</dialog>

<style>
  .token-callout {
    margin-top: var(--space-6);
    padding: var(--space-6);
    border: 1px solid var(--status-ok-border);
    border-radius: var(--radius-lg);
    background-color: var(--status-ok-bg);
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
  }

  .token-callout-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-4);
    flex-wrap: wrap;
  }

  .token-callout-title {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    color: var(--status-ok);
  }

  .token-callout-title h2 {
    font-size: 1rem;
    font-weight: 600;
    color: var(--status-ok);
  }

  .token-callout-meta {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-3);
    font-size: 0.875rem;
    color: var(--ink-primary);
  }

  .token-callout-name {
    font-weight: 600;
  }

  .token-callout-expiry {
    color: var(--ink-secondary);
    font-variant-numeric: tabular-nums;
  }

  .mcp-details {
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md);
    background-color: var(--bg-surface);
    overflow: hidden;
  }

  .mcp-summary {
    list-style: none;
    display: flex;
    align-items: center;
    gap: var(--space-2);
    min-height: 44px;
    padding: var(--space-2) var(--space-4);
    font-size: 0.875rem;
    font-weight: 600;
    color: var(--ink-primary);
    cursor: pointer;
    user-select: none;
  }

  .mcp-summary::-webkit-details-marker {
    display: none;
  }

  .mcp-chevron {
    color: var(--ink-secondary);
    flex-shrink: 0;
    rotate: -90deg;
  }

  .mcp-details[open] > .mcp-summary .mcp-chevron {
    rotate: 0deg;
  }

  .mcp-details-body {
    padding: var(--space-4);
    border-top: 1px solid var(--header-border);
  }

  @media (prefers-reduced-motion: no-preference) {
    .mcp-chevron {
      transition: rotate 150ms ease-out;
    }

    .mcp-details::details-content {
      interpolate-size: allow-keywords;
      overflow: clip;
      contain: layout;
      transition:
        block-size 200ms cubic-bezier(0.2, 0, 0, 1),
        content-visibility 200ms allow-discrete;
    }

    .mcp-details:not([open])::details-content {
      block-size: 0;
    }
  }

  .token-form {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
  }

  .token-name-field {
    max-width: 28rem;
  }

  .form-error {
    margin-bottom: var(--space-4);
  }

  .inline-error {
    font-size: 0.8125rem;
    color: var(--status-error);
  }

  .preset-fieldset,
  .advanced-fieldset {
    border: none;
    padding: 0;
    margin: 0;
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }

  .preset-fieldset legend,
  .advanced-fieldset legend {
    margin-bottom: var(--space-2);
  }

  .preset-grid {
    display: grid;
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: var(--space-4);
  }

  .preset-card {
    display: flex;
    align-items: flex-start;
    gap: var(--space-3);
    padding: var(--space-4);
    min-height: 44px;
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md);
    background-color: var(--bg-surface);
    cursor: pointer;
    transition:
      border-color 120ms ease-out,
      background-color 120ms ease-out;
  }

  .preset-card:hover {
    border-color: var(--accent);
  }

  .preset-card:has(input:checked) {
    border-color: var(--accent);
    background-color: var(--accent-soft);
  }

  .preset-card--muted {
    opacity: 0.6;
    cursor: not-allowed;
  }

  .preset-card input {
    margin-top: 0.2rem;
    width: 1.125rem;
    height: 1.125rem;
    flex-shrink: 0;
    accent-color: var(--accent);
  }

  .preset-content {
    display: flex;
    flex-direction: column;
    gap: var(--space-1);
    min-width: 0;
  }

  .preset-title {
    font-size: 0.875rem;
    font-weight: 600;
    color: var(--ink-primary);
  }

  .preset-desc {
    font-size: 0.8125rem;
    color: var(--ink-secondary);
  }

  .advanced-toggle {
    display: flex;
    align-items: center;
  }

  .advanced-list {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    padding: var(--space-4);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-md);
    background-color: var(--bg-subtle);
  }

  .scope-check-row {
    display: flex;
    align-items: flex-start;
    gap: var(--space-3);
    min-height: 44px;
    padding: var(--space-1) 0;
    cursor: pointer;
  }

  .scope-check-row input {
    margin-top: 0.2rem;
    width: 1.25rem;
    height: 1.25rem;
    flex-shrink: 0;
    accent-color: var(--accent);
  }

  .scope-check-text {
    display: flex;
    flex-direction: column;
    gap: 2px;
  }

  .policy-note {
    padding: var(--space-3) var(--space-4);
    border: 1px solid var(--status-degraded-border);
    border-radius: var(--radius-md);
    background-color: var(--status-degraded-bg);
    color: var(--ink-primary);
    font-size: 0.875rem;
  }

  .form-footer-row {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-end;
    justify-content: space-between;
    gap: var(--space-4);
    padding-top: var(--space-4);
    border-top: 1px solid var(--header-border);
  }

  .expiry-field {
    min-width: 15rem;
    max-width: 22rem;
    flex: 1 1 15rem;
  }

  .scope-list {
    display: inline-flex;
    flex-wrap: wrap;
    gap: var(--space-1);
  }

  .scope-pill {
    display: inline-flex;
    align-items: center;
    padding: 0.125rem 0.5rem;
    border-radius: var(--radius-sm);
    background-color: var(--bg-subtle);
    border: 1px solid var(--header-border);
    font-family: var(--font-mono);
    font-size: 0.75rem;
    color: var(--ink-secondary);
  }

  .mono-cell {
    font-family: var(--font-mono);
    font-size: 0.8125rem;
    font-variant-numeric: tabular-nums;
    color: var(--ink-secondary);
    white-space: nowrap;
  }

  .action-col {
    text-align: right;
  }

  .button--ghost-danger {
    border-color: transparent;
    background-color: transparent;
    color: var(--status-error);
  }

  .button--ghost-danger:hover:not(:disabled) {
    background-color: var(--status-error-bg);
    border-color: var(--status-error);
  }

  .button--danger-solid {
    background-color: var(--status-error);
    border-color: var(--status-error);
    color: var(--bg-surface);
  }

  .button--danger-solid:hover:not(:disabled) {
    opacity: 0.9;
  }

  .status-note {
    margin-bottom: var(--space-4);
    font-size: 0.875rem;
    color: var(--status-ok);
  }

  .empty-state {
    padding: var(--space-2) 0;
  }

  .token-card {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
  }

  .token-card-header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2);
  }

  .token-card-meta {
    margin-top: var(--space-1);
  }

  .confirm-dialog {
    width: min(28rem, calc(100% - 2rem));
    padding: var(--space-6);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-lg);
    background-color: var(--bg-surface);
    color: var(--ink-primary);
    box-shadow: var(--shadow-menu);
  }

  .confirm-dialog[open] {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
  }

  .confirm-dialog:modal {
    overscroll-behavior: contain;
  }

  .confirm-dialog::backdrop {
    background-color: rgb(0 0 0 / 0.4);
    overflow: hidden;
    overscroll-behavior: contain;
  }

  .confirm-dialog h2 {
    font-size: 1.125rem;
    font-weight: 600;
  }

  .dialog-body {
    font-size: 0.9375rem;
    color: var(--ink-secondary);
  }

  .dialog-actions {
    display: flex;
    justify-content: flex-end;
    gap: var(--space-3);
    padding-top: var(--space-2);
  }

  @media (max-width: 768px) {
    .preset-grid {
      grid-template-columns: 1fr;
    }
  }

  @media (max-width: 600px) {
    .create-btn {
      width: 100%;
    }

    .dialog-actions {
      flex-direction: column-reverse;
    }

    .dialog-actions .button {
      width: 100%;
    }
  }
</style>
