import http from 'node:http';
import { expect, test, type Locator, type Page } from '@playwright/test';
import {
  assertCSPHeader,
  attachBrowserGuards,
  expectBrandLogo,
  getBaseURL,
  waitForTransitions
} from './helpers.ts';

function centerY(box: { y: number; height: number }): number {
  return box.y + box.height / 2;
}

// Each mode draws a distinct shape: sun (circle), moon (single path), monitor (rect).
async function expectThemeIcon(trigger: Locator, mode: 'light' | 'dark' | 'system') {
  await expect(trigger).toHaveAttribute('data-theme-icon', mode);
  const svg = trigger.locator('svg');
  await expect(svg.locator('circle')).toHaveCount(mode === 'light' ? 1 : 0);
  await expect(svg.locator('rect')).toHaveCount(mode === 'system' ? 1 : 0);
  await expect(svg.locator('path')).toHaveCount(1);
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
  await expectBrandLogo(page);

  // Dark themes, whether from the OS or chosen explicitly, outline the navy tile.
  const html = page.locator('html');
  const chooseTheme = async (name: 'Light' | 'Dark' | 'System') => {
    await page.getByRole('button', { name: /^Color theme/ }).click();
    await page
      .getByRole('menu', { name: 'Color theme' })
      .getByRole('menuitemradio', { name })
      .click();
  };
  await page.emulateMedia({ colorScheme: 'dark' });
  await page.reload();
  await expect(html).not.toHaveAttribute('data-theme');
  await expectBrandLogo(page, 'dark');
  await chooseTheme('Light');
  await expect(html).toHaveAttribute('data-theme', 'light');
  await expectBrandLogo(page, 'light');

  await page.emulateMedia({ colorScheme: 'light' });
  await chooseTheme('Dark');
  await expect(html).toHaveAttribute('data-theme', 'dark');
  await expectBrandLogo(page, 'dark');
  await chooseTheme('System');

  guards.assertClean();
});

test('reserves the brand mark before the logo loads so the wordmark does not shift', async ({
  page
}) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: [/status of 401/]
  });
  let release: () => void = () => {};
  const held = new Promise<void>((resolve) => (release = resolve));
  await page.route('**/android-chrome-192x192.png', async (route) => {
    await held;
    await route.continue();
  });

  // The held image would block the load event, so wait only for the DOM.
  await page.goto(`${baseURL}/login`, { waitUntil: 'domcontentloaded' });
  await expect(page.getByRole('heading', { name: 'Sign In' })).toBeVisible();
  // Settle web fonts first so a font swap cannot be mistaken for an image-driven shift.
  await page.evaluate(() => document.fonts.ready.then(() => undefined));
  const brand = page.getByRole('link', { name: 'Chitragupta' });
  const logo = brand.getByTestId('brand-logo');
  const wordmark = brand.getByText('Chitragupta', { exact: true });
  expect(await logo.evaluate((img: HTMLImageElement) => img.complete)).toBe(false);
  const markBefore = await brand.locator('.brand-mark').boundingBox();
  const wordBefore = await wordmark.boundingBox();
  expect(markBefore).toMatchObject({ width: 28, height: 28 });

  release();
  await expect
    .poll(() => logo.evaluate((img: HTMLImageElement) => img.complete && img.naturalWidth > 0))
    .toBe(true);
  expect(await brand.locator('.brand-mark').boundingBox()).toEqual(markBefore);
  expect(await wordmark.boundingBox()).toEqual(wordBefore);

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
  await expectThemeIcon(trigger, 'system');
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
  await expectThemeIcon(trigger, 'dark');

  await page.reload();
  await expect(html).toHaveAttribute('data-theme', 'dark');
  await expect(trigger).toHaveAttribute('aria-label', 'Color theme: Dark');
  await expectThemeIcon(trigger, 'dark');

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
  await expectThemeIcon(trigger, 'light');

  await page.reload();
  await expect(html).toHaveAttribute('data-theme', 'light');
  await expect(trigger).toHaveAttribute('aria-label', 'Color theme: Light');
  await expectThemeIcon(trigger, 'light');

  // Escape closes and returns focus; End/Home jump to the ends.
  await trigger.focus();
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

  // Shift+Tab from an item closes the menu and leaves focus on the trigger.
  await page.keyboard.press('ArrowDown');
  await expect(item('Light')).toBeFocused();
  await page.keyboard.press('Shift+Tab');
  await expect(menu).toBeHidden();
  await expect(trigger).toBeFocused();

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
  await expectThemeIcon(trigger, 'system');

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

// The heading renders in the web fonts, so once it is visible their downloads have started;
// document.fonts reports 'loaded' only after every pending font load has finished.
async function waitForSettledPage(page: Page): Promise<void> {
  await expect(page.getByRole('heading', { name: 'Sign In' })).toBeVisible();
  await page.evaluate(() => document.fonts.ready.then(() => undefined));
  await expect.poll(() => page.evaluate(() => document.fonts.status)).toBe('loaded');
}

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
  // Reloading while the self-hosted fonts are still downloading aborts them, and Chromium
  // reports those as failed requests. Let the page settle first, and again before asserting.
  await waitForSettledPage(page);
  await page.reload();
  await expect(page.getByRole('heading', { name: 'Sign In' })).toBeVisible();
  await waitForSettledPage(page);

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
  await expectBrandLogo(page);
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

test('returns JSON 404 for unknown API and MCP subpaths, and enforces /mcp method, auth and origin gates', async ({
  request
}) => {
  const baseURL = getBaseURL();
  for (const path of ['/api/v1/does-not-exist', '/mcp/does-not-exist']) {
    const res = await request.get(`${baseURL}${path}`);
    expect(res.status()).toBe(404);
    expect(res.headers()['content-type']).toContain('application/json');
    const body = (await res.json()) as { code: string };
    expect(body.code).toBe('not_found');
  }

  const getMCP = await request.get(`${baseURL}/mcp`);
  expect(getMCP.status()).toBe(405);
  expect(getMCP.headers()['allow']).toBe('POST');
  expect(((await getMCP.json()) as { code: string }).code).toBe('method_not_allowed');

  const unauthMCP = await request.post(`${baseURL}/mcp`, {
    headers: { 'Content-Type': 'application/json', Accept: 'application/json, text/event-stream' },
    data: { jsonrpc: '2.0', id: 1, method: 'initialize', params: {} }
  });
  expect(unauthMCP.status()).toBe(401);
  expect(((await unauthMCP.json()) as { code: string }).code).toBe('unauthorized');

  const badOriginMCP = await request.post(`${baseURL}/mcp`, {
    headers: {
      Origin: 'http://evil.example',
      'Content-Type': 'application/json',
      Accept: 'application/json, text/event-stream'
    },
    data: { jsonrpc: '2.0', id: 1, method: 'initialize', params: {} }
  });
  expect(badOriginMCP.status()).toBe(403);
  expect(((await badOriginMCP.json()) as { code: string }).code).toBe('forbidden');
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
