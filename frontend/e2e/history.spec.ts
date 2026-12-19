import { expect, test, type Page } from '@playwright/test';
import { attachBrowserGuards, enrollActiveMember, getBaseURL, memberHeaders } from './helpers.ts';

const uniqueName = (projectName: string) =>
  `h${projectName.slice(0, 3)}${Date.now().toString(36)}${Math.random().toString(36).slice(2, 6)}`;

const guardOptions = { allowedConsoleErrors: [/status of (401|409|500)/, /net::ERR_FAILED/] };

// Set to a directory to keep screenshots of the open drawer as acceptance proof.
async function proofShot(page: Page, name: string, projectName: string) {
  const dir = process.env.HISTORY_PROOF_DIR;
  if (dir) await page.screenshot({ path: `${dir}/${projectName}-${name}.png` });
}

async function saveBasicsViaApi(page: Page, baseURL: string, count: number) {
  const headers = await memberHeaders(page);
  for (let version = 0; version < count; version++) {
    const response = await page.request.put(`${baseURL}/api/v1/profile/basics`, {
      headers,
      data: {
        expected_version: version,
        name: `Name ${version + 1}`,
        title: '',
        email: '',
        phone: '',
        location: {},
        links: [],
        summary_variants: [],
        custom: {}
      }
    });
    expect(response.status()).toBe(200);
  }
}

// Counts every revision and the ones the member made. Enrolment records one earlier revision by
// someone else, which stays a separate burst.
async function countRevisions(
  page: Page,
  baseURL: string
): Promise<{ total: number; byUser: number }> {
  const headers = await memberHeaders(page);
  let total = 0;
  let byUser = 0;
  let before: number | null = null;
  do {
    const query: string = before === null ? '' : `?before_version=${before}`;
    const response = await page.request.get(`${baseURL}/api/v1/profile/revisions${query}`, {
      headers
    });
    expect(response.status()).toBe(200);
    const body = (await response.json()) as {
      revisions: { created_by: string }[];
      next_before_version: number | null;
    };
    total += body.revisions.length;
    byUser += body.revisions.filter((r) => r.created_by === 'user').length;
    before = body.next_before_version;
  } while (before !== null);
  return { total, byUser };
}

test('pages older revisions into one burst and keeps the selection', async ({ page }, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, guardOptions);
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'history-pass-0001');
  await saveBasicsViaApi(page, baseURL, 30);
  const { total, byUser } = await countRevisions(page, baseURL);
  expect(byUser).toBeGreaterThan(25);
  expect(total).toBeGreaterThan(byUser);

  await page.goto(`${baseURL}/profile`);
  await page.getByTestId('history-open').click();
  const drawer = page.getByTestId('history-drawer');
  await expect(drawer).toBeVisible();

  // Thirty saves seconds apart are one burst; the first page holds 25 of them.
  const toggle = drawer.getByRole('button', { name: /saves by You/ });
  await expect(toggle).toContainText('25 saves by You');
  await toggle.click();
  await expect(drawer.getByTestId('history-revision')).toHaveCount(25);
  await expect(drawer.getByTestId('history-load-older')).toBeVisible();

  const pick = drawer.getByTestId('history-revision').nth(3);
  const pickedVersion = await pick.getAttribute('data-version');
  await pick.click();
  await expect(pick).toHaveAttribute('aria-pressed', 'true');
  await proofShot(page, 'history-selected', testInfo.project.name);

  await drawer.getByTestId('history-load-older').click();
  await expect(drawer.getByTestId('history-load-older')).toHaveCount(0);
  await expect(drawer.getByTestId('history-burst')).toHaveCount(2);
  await expect(toggle).toContainText(`${byUser} saves by You`);
  await expect(drawer.getByTestId('history-revision')).toHaveCount(total);
  await expect(
    drawer.locator(`[data-testid="history-revision"][data-version="${pickedVersion}"]`)
  ).toHaveAttribute('aria-pressed', 'true');
  guards.assertClean();
});

test('shows an empty state when the profile has no revisions', async ({ page }, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, guardOptions);
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'history-pass-0002');
  await page.route('**/api/v1/profile/revisions', (route) =>
    route.fulfill({ json: { revisions: [], next_before_version: null } })
  );
  await page.getByTestId('history-open').click();
  await expect(page.getByTestId('history-empty')).toBeVisible();
  await expect(page.getByTestId('history-load-older')).toHaveCount(0);
  await proofShot(page, 'history-empty', testInfo.project.name);
  guards.assertClean();
});

test('phone: full-height modal dialog, 44px targets, Escape returns focus to History', async ({
  page
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, guardOptions);
  await page.setViewportSize({ width: 390, height: 844 });
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'history-pass-0003');
  await saveBasicsViaApi(page, baseURL, 3);
  await page.goto(`${baseURL}/profile`);

  const trigger = page.getByTestId('history-open');
  await trigger.click();
  const drawer = page.getByTestId('history-drawer');
  await expect(drawer).toBeVisible();
  expect(await drawer.evaluate((el: HTMLDialogElement) => el.matches(':modal'))).toBe(true);
  await drawer.getByRole('button', { name: /saves by You/ }).click();
  await expect(drawer.getByTestId('history-revision').first()).toBeVisible();
  await expect.poll(() => drawer.boundingBox().then((box) => box?.x)).toBe(0);
  const box = await drawer.boundingBox();
  expect(box?.width).toBe(390);
  expect(box?.height).toBe(844);

  const targets = [
    drawer.getByRole('button', { name: 'Close' }),
    ...(await drawer.getByTestId('history-revision').all())
  ];
  for (const target of targets) {
    const size = await target.boundingBox();
    expect(size?.height).toBeGreaterThanOrEqual(44);
    expect(size?.width).toBeGreaterThanOrEqual(44);
  }
  await proofShot(page, 'history-phone', testInfo.project.name);

  await page.keyboard.press('Escape');
  await expect(drawer).toBeHidden();
  await expect(trigger).toBeFocused();
  guards.assertClean();
});

test('retries a failed first load and a failed Load older without losing pages', async ({
  page
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, guardOptions);
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'history-pass-0004');
  await saveBasicsViaApi(page, baseURL, 28);
  await page.goto(`${baseURL}/profile`);

  const pattern = '**/api/v1/profile/revisions?*';
  const firstPage = '**/api/v1/profile/revisions';
  await page.route(firstPage, (route) => route.abort());
  await page.getByTestId('history-open').click();
  const drawer = page.getByTestId('history-drawer');
  await expect(drawer.getByTestId('history-error')).toBeVisible();
  await proofShot(page, 'history-error', testInfo.project.name);
  await page.unroute(firstPage);
  await drawer.getByRole('button', { name: 'Retry' }).click();
  await expect(drawer.getByTestId('history-list')).toBeVisible();
  const toggle = drawer.getByRole('button', { name: /saves by You/ });
  await toggle.click();
  const loadedBefore = await drawer.getByTestId('history-revision').count();
  expect(loadedBefore).toBe(25);

  await page.route(pattern, (route) =>
    route.fulfill({ status: 500, json: { code: 'internal', message: 'boom' } })
  );
  await drawer.getByTestId('history-load-older').click();
  await expect(drawer.getByTestId('history-more-error')).toBeVisible();
  await expect(drawer.getByTestId('history-revision')).toHaveCount(loadedBefore);
  await page.unroute(pattern);
  await drawer.getByTestId('history-more-error').getByRole('button', { name: 'Retry' }).click();
  await expect(drawer.getByTestId('history-more-error')).toHaveCount(0);
  await expect(drawer.getByTestId('history-load-older')).toHaveCount(0);
  expect(await drawer.getByTestId('history-revision').count()).toBeGreaterThan(loadedBefore);
  guards.assertClean();
});

test('a refused account check shows the confirmation notice and drops loaded revisions', async ({
  page
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, guardOptions);
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'history-pass-0005');
  await saveBasicsViaApi(page, baseURL, 2);
  await page.goto(`${baseURL}/profile`);

  await page.route('**/api/v1/profile/revisions', (route) =>
    route.fulfill({
      status: 409,
      json: {
        code: 'conflict',
        message: 'The active account could not be confirmed.',
        details: [{ field: 'member', message: 'mismatch' }]
      }
    })
  );
  await page.getByTestId('history-open').click();
  const notice = page.getByTestId('history-member');
  await expect(notice).toContainText(
    'The active account could not be confirmed. Reload and try again.'
  );
  await expect(notice.getByRole('button', { name: 'Reload' })).toBeVisible();
  await expect(page.getByTestId('history-revision')).toHaveCount(0);
  guards.assertClean();
});

test('a profile save adds its revision the next time History opens', async ({ page }, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, guardOptions);
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'history-pass-0006');
  await saveBasicsViaApi(page, baseURL, 1);
  await page.goto(`${baseURL}/profile`);

  await page.getByTestId('history-open').click();
  const drawer = page.getByTestId('history-drawer');
  await expect(drawer.getByTestId('history-revision')).toHaveCount(2);
  await page.keyboard.press('Escape');

  await page.getByRole('button', { name: 'Edit Basics' }).click();
  await page.getByLabel('Name').fill('Saved from the form');
  await page.getByRole('button', { name: 'Save Basics' }).click();
  await expect(page.getByTestId('basics-status')).toContainText('Basics saved');

  await page.getByTestId('history-open').click();
  await expect(drawer.getByRole('button', { name: /saves by You/ })).toContainText(
    '2 saves by You'
  );
  guards.assertClean();
});
