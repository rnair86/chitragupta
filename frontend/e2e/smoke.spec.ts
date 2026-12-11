import http from 'node:http';
import { expect, test } from '@playwright/test';
import { assertCSPHeader, attachBrowserGuards, getBaseURL, waitForTransitions } from './helpers.ts';

function centerY(box: { y: number; height: number }): number {
  return box.y + box.height / 2;
}

test('loads SPA shell over plain HTTP on a non-localhost host without CSP, cross-origin, or runtime errors', async ({
  page
}) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: [/status of 401/]
  });

  const response = await page.goto(`${baseURL}/`);
  expect(response?.status()).toBe(200);
  assertCSPHeader(response?.headers()['content-security-policy']);

  const isSecureContext = await page.evaluate(() => window.isSecureContext);
  expect(isSecureContext).toBe(false);

  await expect(page).toHaveURL(`${baseURL}/login`);
  await expect(page.getByRole('heading', { name: 'Sign In' })).toBeVisible();

  guards.assertClean();
});

test('switches Light / Dark / System from the compact theme menu and persists the choice', async ({
  page
}) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: [/status of 401/]
  });
  await page.setViewportSize({ width: 1280, height: 860 });
  await page.goto(`${baseURL}/login`);

  const html = page.locator('html');
  const trigger = page.getByRole('button', { name: /^Color theme/ });
  const menu = page.getByRole('menu', { name: 'Color theme' });
  const item = (name: string) => menu.getByRole('menuitemradio', { name });

  // One icon button on the right of row 1, in line with the brand; no segmented group.
  await expect(page.getByRole('group', { name: 'Theme' })).toHaveCount(0);
  await expect(trigger).toHaveCount(1);
  await expect(trigger).toHaveAttribute('aria-label', 'Color theme: System');
  await expect(trigger).toHaveAttribute('data-theme-icon', 'system');
  await expect(trigger).toHaveAttribute('aria-haspopup', 'menu');
  await expect(trigger).toHaveAttribute('aria-expanded', 'false');
  const brandBox = await page.getByRole('link', { name: 'Chitragupta' }).boundingBox();
  const triggerBox = await trigger.boundingBox();
  expect(brandBox).not.toBeNull();
  expect(triggerBox).not.toBeNull();
  expect(triggerBox!.x).toBeGreaterThan(brandBox!.x + brandBox!.width);
  expect(Math.abs(centerY(triggerBox!) - centerY(brandBox!))).toBeLessThanOrEqual(4);

  // Pointer: open, see three radio items with System checked, choose Dark.
  await trigger.click();
  await expect(menu).toBeVisible();
  await expect(trigger).toHaveAttribute('aria-expanded', 'true');
  await expect(menu.getByRole('menuitemradio')).toHaveText(['Light', 'Dark', 'System']);
  await expect(item('System')).toHaveAttribute('aria-checked', 'true');
  await item('Dark').click();
  await expect(menu).toBeHidden();
  await expect(trigger).toBeFocused();
  await expect(html).toHaveAttribute('data-theme', 'dark');
  await expect(trigger).toHaveAttribute('data-theme-icon', 'dark');

  await page.reload();
  await expect(html).toHaveAttribute('data-theme', 'dark');
  await expect(trigger).toHaveAttribute('aria-label', 'Color theme: Dark');
  await expect(trigger).toHaveAttribute('data-theme-icon', 'dark');

  // Keyboard: ArrowDown opens on the checked item, ArrowUp moves to Light, Enter selects.
  await trigger.focus();
  await page.keyboard.press('ArrowDown');
  await expect(item('Dark')).toBeFocused();
  await expect(item('Dark')).toHaveAttribute('aria-checked', 'true');
  await page.keyboard.press('ArrowUp');
  await expect(item('Light')).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(menu).toBeHidden();
  await expect(trigger).toBeFocused();
  await expect(html).toHaveAttribute('data-theme', 'light');
  await expect(trigger).toHaveAttribute('data-theme-icon', 'light');

  // Escape closes and returns focus; End/Home wrap to the ends.
  await page.keyboard.press('Enter');
  await expect(item('Light')).toBeFocused();
  await page.keyboard.press('End');
  await expect(item('System')).toBeFocused();
  await page.keyboard.press('Home');
  await expect(item('Light')).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(menu).toBeHidden();
  await expect(trigger).toBeFocused();
  await expect(html).toHaveAttribute('data-theme', 'light');

  // An outside click closes without changing the theme.
  await trigger.click();
  await expect(menu).toBeVisible();
  await page.getByRole('heading', { name: 'Sign In' }).click();
  await expect(menu).toBeHidden();
  await expect(html).toHaveAttribute('data-theme', 'light');

  await trigger.click();
  await item('System').click();
  await expect(html).not.toHaveAttribute('data-theme');
  await page.reload();
  await expect(html).not.toHaveAttribute('data-theme');
  await expect(trigger).toHaveAttribute('aria-label', 'Color theme: System');
  await expect(trigger).toHaveAttribute('data-theme-icon', 'system');

  guards.assertClean();
});

test('serves SPA fallback on deep links and redirects unauthenticated users to /login', async ({
  page
}) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: [/status of 401/]
  });

  const response = await page.goto(`${baseURL}/profile`);
  expect(response?.status()).toBe(200);
  assertCSPHeader(response?.headers()['content-security-policy']);

  await expect(page).toHaveURL(`${baseURL}/login`);
  await expect(page.getByRole('link', { name: 'Chitragupta' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Sign In' })).toBeVisible();

  guards.assertClean();
});

test('loads and reloads a nested deep link without failed asset requests', async ({ page }) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: [/status of 401/]
  });
  const failedRequests: string[] = [];
  page.on('requestfailed', (req) => {
    failedRequests.push(`${req.method()} ${req.url()}`);
  });
  page.on('response', (res) => {
    if (res.status() >= 400 && !res.url().endsWith('/api/v1/auth/me')) {
      failedRequests.push(`${res.status()} ${res.url()}`);
    }
  });

  await page.goto(`${baseURL}/profile/example`);
  await expect(page).toHaveURL(`${baseURL}/login`);
  await page.reload();
  await expect(page.getByRole('heading', { name: 'Sign In' })).toBeVisible();

  expect(failedRequests).toEqual([]);
  guards.assertClean();
});

test('meets 44x44 CSS px touch target size on mobile viewport without CSP or cross-origin errors', async ({
  page
}) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: [/status of 401/]
  });
  await page.setViewportSize({ width: 390, height: 844 });

  await page.goto(`${baseURL}/login`);
  const brandBox = await page.getByRole('link', { name: 'Chitragupta' }).boundingBox();
  expect(brandBox).not.toBeNull();
  expect(brandBox!.width).toBeGreaterThanOrEqual(44);
  expect(brandBox!.height).toBeGreaterThanOrEqual(44);

  const trigger = page.getByRole('button', { name: /^Color theme/ });
  const triggerBox = await trigger.boundingBox();
  expect(triggerBox).not.toBeNull();
  expect(triggerBox!.width).toBeGreaterThanOrEqual(44);
  expect(triggerBox!.height).toBeGreaterThanOrEqual(44);
  // Signed out, the theme trigger sits on the right of row 1 beside the brand.
  expect(Math.abs(centerY(triggerBox!) - centerY(brandBox!))).toBeLessThanOrEqual(4);
  expect(triggerBox!.x + triggerBox!.width).toBeLessThanOrEqual(390);

  await trigger.click();
  const menu = page.getByRole('menu', { name: 'Color theme' });
  await waitForTransitions(menu);
  const items = menu.getByRole('menuitemradio');
  await expect(items).toHaveCount(3);
  for (const box of await Promise.all((await items.all()).map((item) => item.boundingBox()))) {
    expect(box).not.toBeNull();
    expect(box!.width).toBeGreaterThanOrEqual(44);
    expect(box!.height).toBeGreaterThanOrEqual(44);
    expect(box!.x).toBeGreaterThanOrEqual(0);
    expect(box!.x + box!.width).toBeLessThanOrEqual(390);
  }

  guards.assertClean();
});

test('returns JSON 404 for reserved API and MCP routes', async ({ request }) => {
  const baseURL = getBaseURL();
  for (const path of ['/api/v1/does-not-exist', '/mcp']) {
    const res = await request.get(`${baseURL}${path}`);
    expect(res.status()).toBe(404);
    expect(res.headers()['content-type']).toContain('application/json');
    const body = (await res.json()) as { code: string };
    expect(body.code).toBe('not_found');
  }
});

test('rejects mismatched Host header with 421 Misdirected Request', async () => {
  const target = new URL(getBaseURL());
  const port = target.port ? Number(target.port) : 80;
  const result = await new Promise<{ status: number; body: string }>((resolve, reject) => {
    const req = http.request(
      {
        hostname: target.hostname,
        port,
        path: '/',
        method: 'GET',
        timeout: 5_000,
        headers: {
          Host: 'evil.test'
        }
      },
      (res) => {
        let data = '';
        res.setEncoding('utf8');
        res.on('data', (chunk) => {
          data += chunk;
        });
        res.on('end', () => resolve({ status: res.statusCode ?? 0, body: data }));
      }
    );
    req.on('timeout', () => {
      req.destroy(new Error('Misdirected host check timed out'));
    });
    req.on('error', reject);
    req.end();
  });

  expect(result.status).toBe(421);
  let parsed: { code?: string };
  try {
    parsed = JSON.parse(result.body) as { code?: string };
  } catch {
    throw new Error(`Expected JSON body for 421 response, got: ${result.body}`);
  }
  expect(parsed.code).toBe('misdirected_request');
});
