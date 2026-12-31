import { type Page } from '@playwright/test';
import { expect, test } from './fixtures.ts';
import { attachBrowserGuards, getBaseURL, memberHeaders } from './helpers.ts';
import type { SeededResume } from './seed-resume.ts';

const expectedErrors = [
  /status of 401/,
  /status of 403/,
  /status of 429/,
  /status of 500/,
  /status of 503/
];

function seededResume(): SeededResume {
  const raw = process.env.E2E_RESUME;
  if (!raw) throw new Error('E2E_RESUME was not set by globalSetup');
  return JSON.parse(raw) as SeededResume;
}

async function openResume(page: Page, baseURL: string, query = '') {
  const password = process.env.E2E_SEED_PASSWORD;
  if (!password) throw new Error('Missing seeded test credential');
  await page.goto(`${baseURL}/login`);
  await page.getByLabel('Username').fill('demo');
  await page.getByLabel('Password').fill(password);
  await page.getByRole('button', { name: 'Sign In' }).click();
  await expect(page).not.toHaveURL(`${baseURL}/login`);
  const resume = seededResume();
  await page.goto(`${baseURL}/documents/${resume.id}${query}`);
  const button = page.getByTestId('download-pdf');
  await expect(button).toBeEnabled();
  return { resume, button };
}

test('Download PDF exports the displayed revision through a main-frame navigation', async ({
  page
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: expectedErrors
  });
  // Revision 2 is the latest, so exporting revision 1 proves the button sends the displayed one.
  const { resume, button } = await openResume(page, baseURL, '?version=1');

  const exportURL = `/api/v1/documents/${resume.id}/export`;
  const exported = page.waitForResponse(
    (r) => r.url().endsWith(exportURL) && r.request().method() === 'POST'
  );
  const navigation = page.waitForRequest(
    (r) => new URL(r.url()).pathname.startsWith('/dl/') && r.isNavigationRequest()
  );
  const served = page.waitForResponse((r) => new URL(r.url()).pathname.startsWith('/dl/'));
  await button.click();

  const exportedResponse = await exported;
  expect(exportedResponse.status(), await exportedResponse.text()).toBe(200);
  expect(exportedResponse.request().postDataJSON()).toEqual({ version: 1 });
  const link = (await exportedResponse.json()) as { download_url: string; expires_at: string };
  expect(new URL(link.download_url).pathname).toMatch(/^\/dl\/[^/]+$/);
  expect(Date.parse(link.expires_at)).toBeGreaterThan(Date.now());
  // The browser itself requested the signed link, as a top-level navigation.
  const request = await navigation;
  expect(request.frame()).toBe(page.mainFrame());
  expect(request.url()).toBe(link.download_url);
  const navigated = await served;
  expect(navigated.status()).toBe(200);

  // Headless browsers do not render PDFs, so the response is checked on its own.
  const first = await page.request.get(link.download_url);
  expect(first.status()).toBe(200);
  const headers = first.headers();
  expect(headers['content-type']).toBe('application/pdf');
  expect(headers['content-disposition']).toMatch(/^inline; filename="[^"\r\n]+\.pdf"$/);
  expect(headers['content-security-policy']).toBe("default-src 'none'; frame-ancestors 'none'");
  expect(headers['x-content-type-options']).toBe('nosniff');
  expect(headers['cache-control']).toBe('private, no-store');
  const bytes = await first.body();
  expect(bytes.subarray(0, 5).toString('latin1')).toBe('%PDF-');

  // The button handed out the stored artifact of revision 1, the same as an explicit export.
  const again = await page.request.post(`${baseURL}${exportURL}`, {
    headers: { Origin: new URL(baseURL).origin, ...(await memberHeaders(page)) },
    data: { version: 1 }
  });
  expect(again.status()).toBe(200);
  const second = await page.request.get(
    ((await again.json()) as { download_url: string }).download_url
  );
  expect(Buffer.compare(bytes, await second.body())).toBe(0);

  await testInfo.attach('download-response-headers', {
    body: JSON.stringify(headers, null, 2),
    contentType: 'application/json'
  });
  guards.assertClean();
});

test('a second click while the export is pending sends no second request', async ({ page }) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: expectedErrors
  });
  const { button } = await openResume(page, baseURL);

  let posts = 0;
  let intercepted: () => void = () => {};
  const arrived = new Promise<void>((resolve) => (intercepted = resolve));
  let release: () => void = () => {};
  const gate = new Promise<void>((resolve) => (release = resolve));
  await page.route('**/api/v1/documents/*/export', async (route) => {
    posts += 1;
    intercepted();
    await gate;
    await route.fulfill({
      status: 503,
      headers: { 'Retry-After': '3' },
      json: { code: 'busy', message: 'busy', details: [{ retry_after_s: 3 }] }
    });
  });

  // Two clicks in one task: the second must be ignored even before the DOM updates.
  await button.evaluate((el: HTMLButtonElement) => {
    el.click();
    el.click();
  });
  await expect(button).toBeDisabled();
  await expect(button).toHaveText('Preparing PDF…');
  await expect(button).toHaveAttribute('aria-busy', 'true');
  await arrived;
  expect(posts).toBe(1);

  release();
  await expect(button).toBeEnabled();
  await expect(button).toHaveText('Download PDF');
  expect(posts).toBe(1);
  guards.assertClean();
});

for (const viewport of [
  { name: 'desktop', width: 1280, height: 800 },
  { name: 'mobile', width: 390, height: 844 }
]) {
  test(`an export failure shows a retry message, navigates nowhere and re-enables (${viewport.name})`, async ({
    page
  }) => {
    const baseURL = getBaseURL();
    await page.setViewportSize(viewport);
    const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
      allowedConsoleErrors: expectedErrors
    });
    const { resume, button } = await openResume(page, baseURL);
    const pageURL = page.url();

    let dlRequests = 0;
    page.on('request', (r) => {
      if (new URL(r.url()).pathname.startsWith('/dl/')) dlRequests += 1;
    });
    await page.route('**/api/v1/documents/*/export', (route) =>
      route.fulfill({
        status: 429,
        headers: { 'Retry-After': '9' },
        json: { code: 'rate_limited', message: 'x', details: [{ retry_after_s: 9 }] }
      })
    );
    const box = await button.boundingBox();
    expect(box!.height).toBeGreaterThanOrEqual(44);
    expect(box!.width).toBeGreaterThanOrEqual(44);
    if (viewport.name === 'mobile') {
      const main = await page.locator('main').boundingBox();
      expect(box!.width).toBeGreaterThan(main!.width * 0.8);
    }

    await button.click();
    await expect(page.getByTestId('export-error-message')).toHaveText(
      'Too many downloads. Try again in 9 seconds.'
    );
    await expect(button).toBeEnabled();
    expect(page.url()).toBe(pageURL);
    expect(dlRequests).toBe(0);

    await page.unroute('**/api/v1/documents/*/export');
    await page.route('**/api/v1/documents/*/export', (route) =>
      route.fulfill({
        status: 500,
        json: { code: 'render_failed', message: 'x', details: [{ category: 'timeout' }] }
      })
    );
    await button.click();
    await expect(page.getByTestId('export-error-message')).toContainText('too long');
    await expect(button).toBeEnabled();
    expect(resume.id).toBeTruthy();
    guards.assertClean();
  });
}

test('a cross-origin export POST is refused and renders nothing', async ({ page }) => {
  const baseURL = getBaseURL();
  const { resume } = await openResume(page, baseURL);
  const response = await page.request.post(`${baseURL}/api/v1/documents/${resume.id}/export`, {
    headers: {
      Origin: 'http://evil.test',
      'Sec-Fetch-Site': 'cross-site',
      ...(await memberHeaders(page))
    },
    data: {}
  });
  expect(response.status()).toBe(403);
  expect(((await response.json()) as { code: string }).code).toBe('forbidden');
});

for (const outcome of ['success', 'failure'] as const) {
  test(`a late export ${outcome} after leaving the revision neither navigates nor shows an error`, async ({
    page
  }) => {
    const baseURL = getBaseURL();
    const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
      allowedConsoleErrors: expectedErrors
    });
    const { button } = await openResume(page, baseURL, '?version=1');

    let intercepted: () => void = () => {};
    const arrived = new Promise<void>((resolve) => (intercepted = resolve));
    let release: () => void = () => {};
    const gate = new Promise<void>((resolve) => (release = resolve));
    let delivered: () => void = () => {};
    const replied = new Promise<void>((resolve) => (delivered = resolve));
    let dlRequests = 0;
    page.on('request', (r) => {
      if (new URL(r.url()).pathname.startsWith('/dl/')) dlRequests += 1;
    });
    await page.route('**/api/v1/documents/*/export', async (route) => {
      intercepted();
      await gate;
      if (outcome === 'success') {
        await route.fulfill({
          json: { download_url: `${baseURL}/dl/late.token`, expires_at: '2099-01-01T00:00:00Z' }
        });
      } else {
        await route.fulfill({
          status: 503,
          headers: { 'Retry-After': '3' },
          json: { code: 'busy', message: 'x', details: [{ retry_after_s: 3 }] }
        });
      }
      delivered();
    });

    await button.click();
    await arrived;
    await page.getByRole('link', { name: /^Show the latest, revision 2/ }).click();
    await expect(page.getByTestId('older-revision')).toHaveCount(0);
    const pageURL = page.url();
    // The new revision starts with a usable button and no leftover state.
    await expect(button).toBeEnabled();

    release();
    await replied;
    // Two frames give the page time to act on the late reply before asserting it did nothing.
    await page.evaluate(
      () =>
        new Promise<void>((resolve) =>
          requestAnimationFrame(() => requestAnimationFrame(() => resolve()))
        )
    );
    await expect(button).toBeEnabled();
    await expect(page.getByTestId('export-error')).toHaveCount(0);
    expect(page.url()).toBe(pageURL);
    expect(dlRequests).toBe(0);
    guards.assertClean();
  });
}

test('a password-change gate during export sends the member to change their password', async ({
  page
}) => {
  const baseURL = getBaseURL();
  const { button } = await openResume(page, baseURL);
  await page.route('**/api/v1/documents/*/export', (route) =>
    route.fulfill({
      status: 403,
      json: {
        code: 'forbidden',
        message: 'x',
        details: [{ field: 'must_change_password', message: 'Change your password first' }]
      }
    })
  );
  await button.click();
  await expect(page).toHaveURL(`${baseURL}/change-password`);
});
