import { expect, test, type Locator, type Page, type TestInfo } from '@playwright/test';
import { attachBrowserGuards, enrollActiveMember, getBaseURL, memberHeaders } from './helpers.ts';

const uniqueName = (projectName: string) =>
  `h${projectName.slice(0, 3)}${Date.now().toString(36)}${Math.random().toString(36).slice(2, 6)}`;

const guardOptions = { allowedConsoleErrors: [/status of (401|409|500)/, /net::ERR_FAILED/] };
const viewports = [
  { label: 'desktop', size: { width: 1280, height: 720 } },
  { label: 'phone', size: { width: 390, height: 844 } }
] as const;

// Set HISTORY_PROOF_DIR to keep screenshots of the settled drawer as acceptance proof.
async function proofShot(page: Page, testInfo: TestInfo, label: string, name: string) {
  const dir = process.env.HISTORY_PROOF_DIR;
  if (!dir) return;
  // A cancelled animation rejects `finished`; the screenshot only needs them all settled.
  await page
    .getByTestId('history-drawer')
    .evaluate((el) =>
      Promise.allSettled(el.getAnimations({ subtree: true }).map((animation) => animation.finished))
    );
  await page.screenshot({
    path: `${dir}/${testInfo.project.name}-${label}-${name}.png`,
    animations: 'disabled'
  });
}

async function expectTapTarget(locator: Locator) {
  const box = await locator.boundingBox();
  expect(box?.height).toBeGreaterThanOrEqual(44);
  expect(box?.width).toBeGreaterThanOrEqual(44);
}

// Saves Basics `count` times starting at the profile's current version.
async function saveBasicsViaApi(page: Page, baseURL: string, count: number, from = 0) {
  const headers = await memberHeaders(page);
  for (let version = from; version < from + count; version++) {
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

// Counts every revision and the ones the member made. The first write also records a system
// "Starting profile" revision, which stays a separate burst.
async function countRevisions(
  page: Page,
  baseURL: string
): Promise<{ total: number; byUser: number; versions: number[] }> {
  const headers = await memberHeaders(page);
  let total = 0;
  let byUser = 0;
  const versions: number[] = [];
  let before: number | null = null;
  do {
    const query: string = before === null ? '' : `?before_version=${before}`;
    const response = await page.request.get(`${baseURL}/api/v1/profile/revisions${query}`, {
      headers
    });
    expect(response.status()).toBe(200);
    const body = (await response.json()) as {
      revisions: { created_by: string; version: number }[];
      next_before_version: number | null;
    };
    total += body.revisions.length;
    versions.push(...body.revisions.map((r) => r.version));
    byUser += body.revisions.filter((r) => r.created_by === 'user').length;
    before = body.next_before_version;
  } while (before !== null);
  return { total, byUser, versions };
}

const userBurst = (drawer: Locator) => drawer.getByRole('button', { name: /saves by You/ });

test('pages older revisions into one burst and keeps the selection', async ({ page }, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, guardOptions);
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'history-pass-0001');
  await saveBasicsViaApi(page, baseURL, 30);
  const { total, byUser, versions } = await countRevisions(page, baseURL);
  expect(byUser).toBeGreaterThan(25);
  expect(total).toBeGreaterThan(byUser);

  await page.goto(`${baseURL}/profile`);
  await page.getByTestId('history-open').click();
  const drawer = page.getByTestId('history-drawer');
  await expect(drawer).toBeVisible();

  // Saves seconds apart are one burst; the first page holds 25 of them.
  const toggle = userBurst(drawer);
  await expect(toggle).toContainText('25 saves by You');
  await toggle.click();
  await expect(drawer.getByTestId('history-revision')).toHaveCount(25);
  await expect(drawer.getByTestId('history-load-older')).toBeVisible();

  const pick = drawer.getByTestId('history-revision').nth(3);
  const pickedVersion = await pick.getAttribute('data-version');
  await pick.click();
  await expect(pick).toHaveAttribute('aria-pressed', 'true');

  await drawer.getByTestId('history-load-older').click();
  await expect(drawer.getByTestId('history-load-older')).toHaveCount(0);
  await expect(drawer.getByTestId('history-burst')).toHaveCount(2);
  await expect(toggle).toContainText(`${byUser} saves by You`);
  // Every appended row, the standalone system row included, in order and exactly once.
  await expect
    .poll(() =>
      drawer
        .getByTestId('history-revision')
        .evaluateAll((els) => els.map((el) => Number((el as HTMLElement).dataset.version)))
    )
    .toEqual(versions);
  const selected = drawer.locator(
    `[data-testid="history-revision"][data-version="${pickedVersion}"]`
  );
  await expect(selected).toHaveAttribute('aria-pressed', 'true');
  await selected.scrollIntoViewIfNeeded();
  await proofShot(page, testInfo, 'desktop', 'paginated-selected');
  guards.assertClean();
});

test('highlights a burst only while it hides the selected revision', async ({ page }, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, guardOptions);
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'history-pass-0007');
  await saveBasicsViaApi(page, baseURL, 3);
  await page.goto(`${baseURL}/profile`);
  await page.getByTestId('history-open').click();
  const drawer = page.getByTestId('history-drawer');
  const toggle = userBurst(drawer);

  await toggle.click();
  const row = drawer.getByTestId('history-revision').nth(1);
  const version = await row.getAttribute('data-version');
  await row.click();
  await expect(row).toHaveAttribute('aria-pressed', 'true');
  // Expanded: only the revision is marked, never the burst.
  await expect(toggle).not.toHaveAttribute('data-selected');
  await expect(toggle).not.toContainText('Selected');

  await toggle.click();
  await expect(drawer.getByTestId('history-revision')).toHaveCount(1);
  await expect(toggle).toHaveAttribute('data-selected', 'true');
  await expect(toggle).toContainText('Selected');
  await expect(toggle).not.toHaveAttribute('aria-controls');

  await toggle.click();
  const controlled = await toggle.getAttribute('aria-controls');
  expect(controlled).toBeTruthy();
  await expect(drawer.locator(`[id="${controlled}"]`)).toBeVisible();
  await expect(
    drawer.locator(`[data-testid="history-revision"][data-version="${version}"]`)
  ).toHaveAttribute('aria-pressed', 'true');
  await expect(toggle).not.toHaveAttribute('data-selected');
  guards.assertClean();
});

test('shows an empty state for a member with no revisions', async ({ page }, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, guardOptions);
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'history-pass-0002');
  expect((await countRevisions(page, baseURL)).total).toBe(0);
  await page.getByTestId('history-open').click();
  await expect(page.getByTestId('history-empty')).toBeVisible();
  await expect(page.getByTestId('history-load-older')).toHaveCount(0);
  await proofShot(page, testInfo, 'desktop', 'empty');
  guards.assertClean();
});

test('phone: full-height modal, 44px targets, Escape returns focus to History', async ({
  page
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, guardOptions);
  await page.setViewportSize({ width: 390, height: 844 });
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'history-pass-0003');
  await saveBasicsViaApi(page, baseURL, 28);
  await page.goto(`${baseURL}/profile`);

  const trigger = page.getByTestId('history-open');
  await expectTapTarget(trigger);
  await trigger.click();
  const drawer = page.getByTestId('history-drawer');
  await expect(drawer).toBeVisible();
  expect(await drawer.evaluate((el: HTMLDialogElement) => el.matches(':modal'))).toBe(true);
  const toggle = userBurst(drawer);
  await expect(toggle).toBeVisible();
  await expect.poll(() => drawer.boundingBox().then((box) => box?.x)).toBe(0);
  const box = await drawer.boundingBox();
  expect(box?.width).toBe(390);
  expect(box?.height).toBe(844);

  await toggle.click();
  const targets = [
    drawer.getByRole('button', { name: 'Close' }),
    toggle,
    drawer.getByTestId('history-load-older'),
    ...(await drawer.getByTestId('history-revision').all())
  ];
  for (const target of targets) {
    await target.scrollIntoViewIfNeeded();
    await expectTapTarget(target);
  }
  await drawer.getByTestId('history-revision').first().scrollIntoViewIfNeeded();
  await drawer.getByTestId('history-revision').nth(1).click();
  await proofShot(page, testInfo, 'phone', 'list-selected');

  await page.keyboard.press('Escape');
  await expect(drawer).toBeHidden();
  await expect(trigger).toBeFocused();
  guards.assertClean();
});

for (const { label, size } of viewports) {
  test(`${label}: retries a failed first load and a failed Load older without losing pages`, async ({
    page
  }, testInfo) => {
    const baseURL = getBaseURL();
    const guards = await attachBrowserGuards(page, new URL(baseURL).origin, guardOptions);
    await page.setViewportSize(size);
    await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'history-pass-0004');
    await saveBasicsViaApi(page, baseURL, 28);
    await page.goto(`${baseURL}/profile`);

    const firstPage = '**/api/v1/profile/revisions';
    const olderPages = '**/api/v1/profile/revisions?*';
    await page.route(firstPage, (route) => route.abort());
    await page.getByTestId('history-open').click();
    const drawer = page.getByTestId('history-drawer');
    const failed = drawer.getByTestId('history-error');
    await expect(failed).toBeVisible();
    await expectTapTarget(failed.getByRole('button', { name: 'Retry' }));
    await proofShot(page, testInfo, label, 'load-error');
    await page.unroute(firstPage);
    await failed.getByRole('button', { name: 'Retry' }).click();
    await expect(drawer.getByTestId('history-list')).toBeVisible();
    await userBurst(drawer).click();
    await expect(drawer.getByTestId('history-revision')).toHaveCount(25);

    await page.route(olderPages, (route) =>
      route.fulfill({ status: 500, json: { code: 'internal', message: 'boom' } })
    );
    await drawer.getByTestId('history-load-older').click();
    const moreError = drawer.getByTestId('history-more-error');
    await expect(moreError).toBeVisible();
    await expect(drawer.getByTestId('history-revision')).toHaveCount(25);
    await moreError.scrollIntoViewIfNeeded();
    await expectTapTarget(moreError.getByRole('button', { name: 'Retry' }));
    await proofShot(page, testInfo, label, 'load-older-error');
    await page.unroute(olderPages);
    await moreError.getByRole('button', { name: 'Retry' }).click();
    await expect(moreError).toHaveCount(0);
    await expect(drawer.getByTestId('history-load-older')).toHaveCount(0);
    expect(await drawer.getByTestId('history-revision').count()).toBeGreaterThan(25);
    guards.assertClean();
  });

  test(`${label}: a refused account check on Load older replaces the loaded rows`, async ({
    page
  }, testInfo) => {
    const baseURL = getBaseURL();
    const guards = await attachBrowserGuards(page, new URL(baseURL).origin, guardOptions);
    await page.setViewportSize(size);
    await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'history-pass-0005');
    await saveBasicsViaApi(page, baseURL, 28);
    await page.goto(`${baseURL}/profile`);

    await page.getByTestId('history-open').click();
    const drawer = page.getByTestId('history-drawer');
    await userBurst(drawer).click();
    await expect(drawer.getByTestId('history-revision')).toHaveCount(25);

    await page.route('**/api/v1/profile/revisions?*', (route) =>
      route.fulfill({
        status: 409,
        json: {
          code: 'conflict',
          message: 'The active account could not be confirmed.',
          details: [{ field: 'member', message: 'mismatch' }]
        }
      })
    );
    await drawer.getByTestId('history-load-older').click();
    const notice = drawer.getByTestId('history-member');
    await expect(notice).toContainText(
      'The active account could not be confirmed. Reload and try again.'
    );
    await expectTapTarget(notice.getByRole('button', { name: 'Reload' }));
    await expect(drawer.getByTestId('history-revision')).toHaveCount(0);
    await expect(drawer.getByTestId('history-burst')).toHaveCount(0);
    await expect(drawer.getByTestId('history-load-older')).toHaveCount(0);
    await expect(drawer.getByTestId('history-more-error')).toHaveCount(0);
    await proofShot(page, testInfo, label, 'member-refused');
    guards.assertClean();
  });
}

test('reopening revalidates, hides held rows meanwhile, and shows a save from another tab', async ({
  page
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, guardOptions);
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'history-pass-0008');
  await saveBasicsViaApi(page, baseURL, 3);
  await page.goto(`${baseURL}/profile`);

  await page.getByTestId('history-open').click();
  const drawer = page.getByTestId('history-drawer');
  const toggle = userBurst(drawer);
  await expect(toggle).toContainText('3 saves by You');
  await toggle.click();
  const row = drawer.getByTestId('history-revision').nth(1);
  const version = await row.getAttribute('data-version');
  await row.click();
  await page.keyboard.press('Escape');
  await expect(drawer).toBeHidden();

  // A second tab saves while this one has History closed.
  const other = await page.context().newPage();
  await other.goto(`${baseURL}/profile`);
  await saveBasicsViaApi(other, baseURL, 1, 3);
  await other.close();

  let release = () => {};
  const held = new Promise<void>((resolve) => (release = resolve));
  let requests = 0;
  await page.route('**/api/v1/profile/revisions', async (route) => {
    requests++;
    await held;
    await route.continue();
  });
  await page.getByTestId('history-open').click();
  // Held rows from the first view stay hidden until the member is confirmed again.
  await expect(drawer.getByRole('status')).toContainText('Loading history');
  await expect(drawer.getByTestId('history-revision')).toHaveCount(0);
  await expect(drawer.getByTestId('history-burst')).toHaveCount(0);
  release();

  await expect(toggle).toContainText('4 saves by You');
  expect(requests).toBe(1);
  // The selection survives, now inside a collapsed burst.
  await expect(toggle).toContainText('Selected');
  await toggle.click();
  await expect(
    drawer.locator(`[data-testid="history-revision"][data-version="${version}"]`)
  ).toHaveAttribute('aria-pressed', 'true');
  await page.keyboard.press('Escape');
  await page.unroute('**/api/v1/profile/revisions');

  // An ended session on reopen discards what was held.
  await page.route('**/api/v1/profile/revisions', (route) =>
    route.fulfill({ status: 401, json: { code: 'unauthorized', message: 'sign in' } })
  );
  await page.getByTestId('history-open').click();
  await expect(drawer.getByTestId('history-session')).toBeVisible();
  await expect(drawer.getByTestId('history-revision')).toHaveCount(0);
  await expect(drawer.getByTestId('history-burst')).toHaveCount(0);
  await page.keyboard.press('Escape');

  // A refused account check on reopen shows the confirmation notice, also with nothing held.
  await page.unroute('**/api/v1/profile/revisions');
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
  await expect(drawer.getByTestId('history-member')).toBeVisible();
  await expect(drawer.getByTestId('history-revision')).toHaveCount(0);
  guards.assertClean();
});

test('a save that finishes while History is open refreshes the list', async ({
  page
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, guardOptions);
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'history-pass-0006');
  await saveBasicsViaApi(page, baseURL, 2);
  await page.goto(`${baseURL}/profile`);

  let release = () => {};
  const held = new Promise<void>((resolve) => (release = resolve));
  await page.route('**/api/v1/profile/basics', async (route) => {
    if (route.request().method() === 'PUT') await held;
    await route.continue();
  });
  await page.getByRole('button', { name: 'Edit Basics' }).click();
  await page.getByLabel('Name').fill('Saved from the form');
  await page.getByRole('button', { name: 'Save Basics' }).click();

  // History opens and loads while the save is still pending.
  await page.getByTestId('history-open').click();
  const drawer = page.getByTestId('history-drawer');
  const toggle = userBurst(drawer);
  await expect(toggle).toContainText('2 saves by You');

  release();
  await expect(toggle).toContainText('3 saves by You');
  guards.assertClean();
});

test('Load older cannot cancel the refresh a finished save triggered', async ({
  page
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, guardOptions);
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'history-pass-0009');
  await saveBasicsViaApi(page, baseURL, 28);
  const { versions } = await countRevisions(page, baseURL);
  const newest = versions[0];
  await page.goto(`${baseURL}/profile`);

  let releaseSave = () => {};
  const saveHeld = new Promise<void>((resolve) => (releaseSave = resolve));
  await page.route('**/api/v1/profile/basics', async (route) => {
    if (route.request().method() === 'PUT') await saveHeld;
    await route.continue();
  });
  await page.getByRole('button', { name: 'Edit Basics' }).click();
  await page.getByLabel('Name').fill('Saved from the form');
  await page.getByRole('button', { name: 'Save Basics' }).click();

  await page.getByTestId('history-open').click();
  const drawer = page.getByTestId('history-drawer');
  const toggle = userBurst(drawer);
  await toggle.click();
  await expect(drawer.getByTestId('history-revision').first()).toHaveAttribute(
    'data-version',
    String(newest)
  );

  // Hold the refresh the save triggers, and watch for any older-page request.
  let releaseRefresh = () => {};
  const refreshHeld = new Promise<void>((resolve) => (releaseRefresh = resolve));
  await page.route('**/api/v1/profile/revisions', async (route) => {
    await refreshHeld;
    await route.continue();
  });
  const olderRequests: string[] = [];
  page.on('request', (request) => {
    if (request.url().includes('before_version=')) olderRequests.push(request.url());
  });
  releaseSave();
  const loadOlder = drawer.getByTestId('history-load-older');
  await expect(loadOlder).toBeDisabled();
  await expect(drawer.locator('.history-body')).toHaveAttribute('aria-busy', 'true');
  expect(olderRequests).toEqual([]);

  releaseRefresh();
  await expect(drawer.locator('.history-body')).toHaveAttribute('aria-busy', 'false');
  await expect(loadOlder).toBeEnabled();
  await userBurst(drawer).click();
  await expect(drawer.getByTestId('history-revision').first()).toHaveAttribute(
    'data-version',
    String(newest + 1)
  );
  expect(olderRequests).toEqual([]);
  guards.assertClean();
});
