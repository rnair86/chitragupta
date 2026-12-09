import http from 'node:http';
import { expect, test, type Page } from '@playwright/test';

function getBaseURL(): string {
  const url = process.env.E2E_BASE_URL;
  if (!url) {
    throw new Error('E2E_BASE_URL was not set by globalSetup');
  }
  return url;
}

interface BrowserGuards {
  assertClean: () => void;
}

interface BrowserGuardOptions {
  allowedConsoleErrors?: RegExp[];
}

async function attachBrowserGuards(
  page: Page,
  expectedOrigin: string,
  options: BrowserGuardOptions = {}
): Promise<BrowserGuards> {
  const consoleIssues: string[] = [];
  const pageErrors: string[] = [];
  const cspViolations: string[] = [];
  const externalRequests: string[] = [];
  const allowedConsoleErrors = options.allowedConsoleErrors ?? [];

  page.on('console', (msg) => {
    const type = msg.type();
    const text = msg.text();
    if (type === 'warning' && /content security policy|csp/i.test(text)) {
      consoleIssues.push(`${type}: ${text}`);
      return;
    }
    if (type === 'error' && !allowedConsoleErrors.some((pattern) => pattern.test(text))) {
      consoleIssues.push(`${type}: ${text}`);
    }
  });
  page.on('pageerror', (err) => {
    pageErrors.push(err.message);
  });
  page.on('request', (req) => {
    const reqURL = req.url();
    if (/^(https?|wss?):\/\//i.test(reqURL)) {
      const origin = new URL(reqURL).origin;
      if (origin !== expectedOrigin) {
        externalRequests.push(`${req.method()} ${reqURL}`);
      }
    }
  });

  await page.exposeFunction('__recordCspViolation', (detail: string) => {
    cspViolations.push(detail);
  });
  await page.addInitScript(() => {
    window.addEventListener('securitypolicyviolation', (event) => {
      const record = (window as unknown as { __recordCspViolation?: (detail: string) => void })
        .__recordCspViolation;
      if (!record) {
        throw new Error('__recordCspViolation binding is missing');
      }
      record(`${event.effectiveDirective}: ${event.blockedURI}`);
    });
  });

  return {
    assertClean() {
      expect(consoleIssues).toEqual([]);
      expect(pageErrors).toEqual([]);
      expect(cspViolations).toEqual([]);
      expect(externalRequests).toEqual([]);
    }
  };
}

function assertCSPHeader(header: string | undefined): void {
  expect(header).toBeDefined();
  const directives = new Map<string, string[]>();
  for (const part of header!.split(';')) {
    const tokens = part.trim().split(/\s+/).filter(Boolean);
    if (tokens.length > 0) {
      directives.set(tokens[0], tokens.slice(1));
    }
  }
  expect(directives.get('default-src')).toEqual(["'self'"]);
  expect(directives.get('base-uri')).toEqual(["'none'"]);
  expect(directives.get('frame-ancestors')).toEqual(["'none'"]);
  expect(directives.get('script-src')).not.toContain("'unsafe-inline'");
  expect(directives.get('script-src')).not.toContain("'unsafe-eval'");
}

test('loads SPA shell over plain HTTP on a non-localhost host without CSP, cross-origin, or runtime errors', async ({
  page
}) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin);

  const response = await page.goto(`${baseURL}/`);
  expect(response?.status()).toBe(200);
  assertCSPHeader(response?.headers()['content-security-policy']);

  const isSecureContext = await page.evaluate(() => window.isSecureContext);
  expect(isSecureContext).toBe(false);

  await expect(
    page.getByRole('heading', { name: 'Career profile & tailored documents' })
  ).toBeVisible();
  await expect(page.getByTestId('server-status')).toHaveText('Ready');

  const buildVersion = page.getByTestId('build-version');
  await expect(buildVersion).not.toBeEmpty();
  await expect(buildVersion).not.toHaveText('unknown');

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

test('serves SPA fallback on deep links without CSP, cross-origin, or runtime errors', async ({
  page
}) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: [/Not found: \/profile/]
  });

  const response = await page.goto(`${baseURL}/profile`);
  expect(response?.status()).toBe(200);
  assertCSPHeader(response?.headers()['content-security-policy']);

  await expect(page.getByRole('link', { name: 'Chitragupta' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Page not found' })).toBeVisible();

  guards.assertClean();
});

test('loads and reloads a nested deep link without failed asset requests', async ({ page }) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: [/Not found: \/profile\/example/]
  });
  const failedRequests: string[] = [];
  page.on('requestfailed', (req) => {
    failedRequests.push(`${req.method()} ${req.url()}`);
  });
  page.on('response', (res) => {
    if (res.status() >= 400) {
      failedRequests.push(`${res.status()} ${res.url()}`);
    }
  });

  await page.goto(`${baseURL}/profile/example`);
  await expect(page.getByRole('heading', { name: 'Page not found' })).toBeVisible();
  await page.reload();
  await expect(page.getByRole('heading', { name: 'Page not found' })).toBeVisible();

  expect(failedRequests).toEqual([]);
  guards.assertClean();
});

test('meets 44x44 CSS px touch target size on mobile viewport without CSP or cross-origin errors', async ({
  page
}) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: [/Not found: \/profile/, /status of 503/]
  });
  await page.setViewportSize({ width: 390, height: 844 });

  await page.goto(`${baseURL}/profile`);
  const brandBox = await page.getByRole('link', { name: 'Chitragupta' }).boundingBox();
  expect(brandBox).not.toBeNull();
  expect(brandBox!.width).toBeGreaterThanOrEqual(44);
  expect(brandBox!.height).toBeGreaterThanOrEqual(44);

  const returnBox = await page.getByRole('link', { name: 'Return to overview' }).boundingBox();
  expect(returnBox).not.toBeNull();
  expect(returnBox!.width).toBeGreaterThanOrEqual(44);
  expect(returnBox!.height).toBeGreaterThanOrEqual(44);

  for (const label of ['Light', 'Dark', 'System']) {
    const box = await page
      .getByRole('group', { name: 'Theme' })
      .getByRole('button', { name: label })
      .boundingBox();
    expect(box).not.toBeNull();
    expect(box!.width).toBeGreaterThanOrEqual(44);
    expect(box!.height).toBeGreaterThanOrEqual(44);
  }

  // Stub a failed /ready response to measure the home screen's retry button on mobile.
  await page.route('**/ready', (route) =>
    route.fulfill({ status: 503, contentType: 'application/json', body: '{"status":"error"}' })
  );
  await page.goto(`${baseURL}/`);
  const retryButton = page.getByRole('button', { name: 'Check again' });
  await expect(retryButton).toBeVisible();
  const retryBox = await retryButton.boundingBox();
  expect(retryBox).not.toBeNull();
  expect(retryBox!.width).toBeGreaterThanOrEqual(44);
  expect(retryBox!.height).toBeGreaterThanOrEqual(44);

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
