import http from 'node:http';
import { expect, test } from '@playwright/test';

function getBaseURL(): string {
  const url = process.env.E2E_BASE_URL;
  if (!url) {
    throw new Error('E2E_BASE_URL was not set by globalSetup');
  }
  return url;
}

test('loads SPA shell over plain HTTP on a non-localhost host without CSP or runtime errors', async ({
  page
}) => {
  const baseURL = getBaseURL();
  const consoleErrors: string[] = [];
  const pageErrors: string[] = [];
  const cspViolations: string[] = [];

  page.on('console', (msg) => {
    if (msg.type() === 'error') {
      consoleErrors.push(msg.text());
    }
  });
  page.on('pageerror', (err) => {
    pageErrors.push(err.message);
  });

  await page.exposeFunction('__recordCspViolation', (detail: string) => {
    cspViolations.push(detail);
  });
  await page.addInitScript(() => {
    window.addEventListener('securitypolicyviolation', (event) => {
      const record = (window as unknown as { __recordCspViolation?: (detail: string) => void })
        .__recordCspViolation;
      record?.(`${event.effectiveDirective}: ${event.blockedURI}`);
    });
  });

  const response = await page.goto(`${baseURL}/`);
  expect(response?.status()).toBe(200);
  expect(response?.headers()['content-security-policy']).toContain("default-src 'self'");

  const isSecureContext = await page.evaluate(() => window.isSecureContext);
  expect(isSecureContext).toBe(false);

  await expect(
    page.getByRole('heading', { name: 'Career profile & tailored documents' })
  ).toBeVisible();
  await expect(page.getByTestId('server-status')).toHaveText('Ready');
  await expect(page.getByTestId('build-version')).not.toBeEmpty();

  expect(consoleErrors).toEqual([]);
  expect(pageErrors).toEqual([]);
  expect(cspViolations).toEqual([]);
});

test('serves SPA fallback on client-side routes', async ({ page }) => {
  const baseURL = getBaseURL();
  const response = await page.goto(`${baseURL}/profile`);
  expect(response?.status()).toBe(200);
  await expect(page.getByRole('link', { name: 'Chitragupta' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Page not found' })).toBeVisible();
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
  const result = await new Promise<{ status: number; body: string }>((resolve, reject) => {
    const req = http.request(
      {
        hostname: target.hostname,
        port: Number(target.port),
        path: '/',
        method: 'GET',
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
    req.on('error', reject);
    req.end();
  });

  expect(result.status).toBe(421);
  const parsed = JSON.parse(result.body) as { code: string };
  expect(parsed.code).toBe('misdirected_request');
});
