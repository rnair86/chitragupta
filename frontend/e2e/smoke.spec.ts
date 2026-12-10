import http from 'node:http';
import { expect, test } from '@playwright/test';
import { assertCSPHeader, attachBrowserGuards, getBaseURL } from './helpers.ts';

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

  // Verify Light / Dark / System theme switcher updates the root theme and persists on reload.
  const themeGroup = page.getByRole('group', { name: 'Theme' });
  await expect(themeGroup.getByRole('button', { name: 'System' })).toHaveAttribute(
    'aria-pressed',
    'true'
  );
  await themeGroup.getByRole('button', { name: 'Dark' }).click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
  await page.reload();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
  await expect(themeGroup.getByRole('button', { name: 'Dark' })).toHaveAttribute(
    'aria-pressed',
    'true'
  );

  await themeGroup.getByRole('button', { name: 'Light' }).click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');

  await themeGroup.getByRole('button', { name: 'System' }).click();
  await expect(page.locator('html')).not.toHaveAttribute('data-theme');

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

  for (const label of ['Light', 'Dark', 'System']) {
    const box = await page
      .getByRole('group', { name: 'Theme' })
      .getByRole('button', { name: label })
      .boundingBox();
    expect(box).not.toBeNull();
    expect(box!.width).toBeGreaterThanOrEqual(44);
    expect(box!.height).toBeGreaterThanOrEqual(44);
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
