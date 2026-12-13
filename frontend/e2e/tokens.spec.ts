import { expect, test, type Page } from '@playwright/test';
import { attachBrowserGuards, getBaseURL } from './helpers.ts';

const adminUsername = process.env.ADMIN_USERNAME || 'e2eadmin';
const adminPassword = process.env.ADMIN_PASSWORD || 'e2e-test-password-123';
const uniqueName = (projectName: string) =>
  `t${projectName.slice(0, 3)}${Date.now().toString(36)}${Math.random().toString(36).slice(2, 6)}`;
const expectedErrors = [/status of 401/];

async function signIn(page: Page, baseURL: string, username: string, password: string) {
  await page.goto(`${baseURL}/login`);
  await page.getByLabel('Username').fill(username);
  await page.getByLabel('Password').fill(password);
  await page.getByRole('button', { name: 'Sign In' }).click();
}

async function signOut(page: Page) {
  await page.getByTestId('user-menu-button').click();
  await page.getByRole('menuitem', { name: 'Sign Out' }).click();
}

async function enrollMember(
  page: Page,
  baseURL: string,
  username: string,
  password: string
): Promise<void> {
  await signIn(page, baseURL, adminUsername, adminPassword);
  await expect(page).toHaveURL(`${baseURL}/admin`);
  // Admin navigation never exposes API Tokens, and /tokens redirects back to /admin.
  await expect(page.getByRole('link', { name: 'API Tokens' })).toHaveCount(0);

  await page.getByLabel('Username').fill(username);
  await page.getByRole('button', { name: 'Create User' }).click();
  const field = page.getByLabel('Temporary password');
  await expect(field).toBeVisible();
  const tempPassword = await field.inputValue();

  await signOut(page);
  await expect(page).toHaveURL(`${baseURL}/login`);

  await signIn(page, baseURL, username, tempPassword);
  await expect(page).toHaveURL(`${baseURL}/change-password`);
  await page.getByLabel('Current Password', { exact: true }).fill(tempPassword);
  await page.getByLabel('New Password', { exact: true }).fill(password);
  await page.getByLabel('Confirm New Password').fill(password);
  await page.getByRole('button', { name: 'Change Password' }).click();
  await expect(page).toHaveURL(`${baseURL}/profile`);
}

test('member creates a Tailoring token over plain HTTP, selects it without clipboard API, sees policy for profile:write, and revokes it', async ({
  page,
  request
}, testInfo) => {
  const baseURL = getBaseURL();
  const origin = new URL(baseURL).origin;
  const guards = await attachBrowserGuards(page, origin, {
    allowedConsoleErrors: expectedErrors
  });
  const member = uniqueName(testInfo.project.name);
  const password = 'token-member-password-9';

  await enrollMember(page, baseURL, member, password);

  // Navigate to API Tokens via member nav.
  await page.getByRole('link', { name: 'API Tokens' }).click();
  await expect(page).toHaveURL(`${baseURL}/tokens`);
  await expect(page.getByRole('heading', { name: 'API Tokens' })).toBeVisible();
  await expect(page.getByTestId('tokens-empty')).toBeVisible();

  // Tailoring preset is default.
  await expect(page.getByRole('radio', { name: /Tailoring/i })).toBeChecked();

  // Plain HTTP non-localhost has no secure context; confirm selection works even without clipboard API.
  const hasClipboard = await page.evaluate(() => Boolean(navigator.clipboard?.writeText));
  expect(hasClipboard).toBe(false);

  await page.getByLabel('Token Name').fill('Claude Code - Workstation');
  await page.getByRole('button', { name: 'Create Token' }).click();

  const callout = page.getByTestId('created-token-box');
  await expect(callout).toBeVisible();
  const rawTokenArea = page.getByLabel('API Token', { exact: true });
  await expect(rawTokenArea).toBeVisible();
  await expect(rawTokenArea).toHaveJSProperty('readOnly', true);

  const plaintext = await rawTokenArea.inputValue();
  expect(plaintext).toMatch(/^cgt_[A-Za-z0-9_-]{43}$/);

  // Clicking Select Token selects the entire plaintext value without navigator.clipboard.
  await page.getByRole('button', { name: 'Select Token' }).click();
  const rawSelection = await rawTokenArea.evaluate((el: HTMLTextAreaElement) => ({
    start: el.selectionStart,
    end: el.selectionEnd,
    length: el.value.length
  }));
  expect(rawSelection).toEqual({
    start: 0,
    end: plaintext.length,
    length: plaintext.length
  });

  // Expand Minimal MCP Client Config and verify it carries the instance /mcp URL and full Bearer token.
  await page.getByTestId('mcp-config-details').locator('summary').click();
  const configArea = page.getByLabel('Minimal MCP Client Config', { exact: true });
  await expect(configArea).toBeVisible();
  await expect(configArea).toHaveJSProperty('readOnly', true);
  const configText = await configArea.inputValue();
  expect(configText).toContain(`${origin}/mcp`);
  expect(configText).toContain(`Bearer ${plaintext}`);

  await page.getByRole('button', { name: 'Select Config' }).click();
  const configSelection = await configArea.evaluate((el: HTMLTextAreaElement) => ({
    start: el.selectionStart,
    end: el.selectionEnd,
    length: el.value.length
  }));
  expect(configSelection).toEqual({
    start: 0,
    end: configText.length,
    length: configText.length
  });

  // Newly created Tailoring token can initialize MCP and call get_profile over plain HTTP (no Origin).
  const mcpHeaders = {
    'Content-Type': 'application/json',
    Accept: 'application/json, text/event-stream',
    Authorization: `Bearer ${plaintext}`
  };
  const mcpInit = await request.post(`${baseURL}/mcp`, {
    headers: mcpHeaders,
    data: {
      jsonrpc: '2.0',
      id: 1,
      method: 'initialize',
      params: {
        protocolVersion: '2025-06-18',
        capabilities: {},
        clientInfo: { name: 'playwright-e2e', version: '1.0.0' }
      }
    }
  });
  expect(mcpInit.status()).toBe(200);
  const mcpProfile = await request.post(`${baseURL}/mcp`, {
    headers: mcpHeaders,
    data: {
      jsonrpc: '2.0',
      id: 2,
      method: 'tools/call',
      params: { name: 'get_profile', arguments: { view: 'summary' } }
    }
  });
  expect(mcpProfile.status()).toBe(200);
  const mcpProfileText = await mcpProfile.text();
  expect(mcpProfileText).toContain('"view":"summary"');

  // Active Tokens table shows read and documents:write, never plaintext.
  const row = page.getByTestId('tokens-table').getByRole('row', {
    name: /Claude Code - Workstation/
  });
  await expect(row).toContainText('read');
  await expect(row).toContainText('documents:write');
  await expect(row).toContainText('Never');
  await expect(page.getByTestId('tokens-table')).not.toContainText(plaintext);

  // Reloading clears transient one-time secret state while keeping metadata.
  await page.reload();
  await expect(page.getByTestId('created-token-box')).toHaveCount(0);
  await expect(
    page.getByTestId('tokens-table').getByRole('row', { name: /Claude Code - Workstation/ })
  ).toBeVisible();

  // Selecting Profile import communicates the PROFILE_TOKEN_TTL policy and Phase 9 note.
  await page.getByRole('radio', { name: /Profile import/i }).check();
  await expect(page.getByTestId('profile-ttl-policy')).toContainText('24 hours');
  await expect(page.getByTestId('profile-ttl-policy')).toContainText('Phase 9');

  await page.getByLabel('Token Name').fill('One-off Importer');
  await page.getByRole('button', { name: 'Create Token' }).click();
  await expect(page.getByTestId('created-token-box')).toContainText('profile:write');
  await expect(page.getByTestId('created-token-box')).toContainText('Expires');

  // Revoke confirmation displays token name, cancels cleanly, and revokes on confirm.
  const tailoringRow = page
    .getByTestId('tokens-table')
    .getByRole('row', { name: /Claude Code - Workstation/ });
  await tailoringRow.getByRole('button', { name: 'Revoke' }).click();
  const dialog = page.locator('dialog[open]');
  await expect(dialog).toBeVisible();
  await expect(dialog).toContainText('Claude Code - Workstation');
  await dialog.getByRole('button', { name: 'Cancel' }).click();
  await expect(dialog).toHaveCount(0);
  await expect(tailoringRow).toBeVisible();

  // Hold the DELETE request momentarily to verify all Revoke buttons lock while revoking.
  let releaseDelete!: () => void;
  const deleteHeld = new Promise<void>((resolve) => {
    releaseDelete = resolve;
  });
  let deleteIntercepted!: () => void;
  const deleteStarted = new Promise<void>((resolve) => {
    deleteIntercepted = resolve;
  });
  await page.route(
    '**/api/v1/tokens/*',
    async (route) => {
      if (route.request().method() === 'DELETE') {
        deleteIntercepted();
        await deleteHeld;
      }
      await route.continue();
    },
    { times: 1 }
  );

  await tailoringRow.getByRole('button', { name: 'Revoke' }).click();
  await page.locator('dialog[open]').getByRole('button', { name: 'Revoke Token' }).click();
  await deleteStarted;
  await expect(
    page
      .getByTestId('tokens-table')
      .getByRole('row', { name: /One-off Importer/ })
      .getByRole('button', { name: 'Revoke' })
  ).toBeDisabled();
  releaseDelete();

  await expect(page.getByTestId('tokens-status')).toContainText('Claude Code - Workstation');
  await expect(
    page.getByTestId('tokens-table').getByRole('row', { name: /Claude Code - Workstation/ })
  ).toHaveCount(0);

  // Revoked token is immediately rejected by /mcp with 401 unauthorized.
  const revokedMCP = await request.post(`${baseURL}/mcp`, {
    headers: mcpHeaders,
    data: {
      jsonrpc: '2.0',
      id: 3,
      method: 'tools/list',
      params: {}
    }
  });
  expect(revokedMCP.status()).toBe(401);

  // Admin navigating directly to /tokens is redirected to /admin.
  await signOut(page);
  await expect(page).toHaveURL(`${baseURL}/login`);
  await signIn(page, baseURL, adminUsername, adminPassword);
  await expect(page).toHaveURL(`${baseURL}/admin`);
  await page.goto(`${baseURL}/tokens`);
  await expect(page).toHaveURL(`${baseURL}/admin`);

  guards.assertClean();
});

test('meets 44x44 CSS px touch targets and stacked card layout on mobile /tokens', async ({
  page
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: expectedErrors
  });
  await page.setViewportSize({ width: 390, height: 844 });
  const member = uniqueName(testInfo.project.name);

  await enrollMember(page, baseURL, member, 'mobile-token-pass-9');
  await page.getByRole('link', { name: 'API Tokens' }).click();
  await expect(page).toHaveURL(`${baseURL}/tokens`);

  await page.getByLabel('Token Name').fill('Mobile Agent');
  await page.getByRole('button', { name: 'Create Token' }).click();
  await expect(page.getByTestId('created-token-box')).toBeVisible();

  await expect(page.getByTestId('tokens-table')).toBeHidden();
  await expect(page.getByTestId('token-card').first()).toBeVisible();

  for (const locator of [
    page.getByLabel('Token Name'),
    page.getByLabel('Expiration'),
    page.getByRole('button', { name: 'Create Token' }),
    page.getByRole('button', { name: 'Select Token' }),
    page.getByLabel('API Token', { exact: true }),
    page.getByRole('button', { name: 'Done' }),
    page.getByTestId('token-card').first().getByRole('button', { name: 'Revoke' })
  ]) {
    const box = await locator.boundingBox();
    expect(box).not.toBeNull();
    expect(box!.width).toBeGreaterThanOrEqual(44);
    expect(box!.height).toBeGreaterThanOrEqual(44);
  }

  guards.assertClean();
});
