import { type Cookie, type Locator, type Page, type Route, type TestInfo } from '@playwright/test';
import { expect, test } from './fixtures.ts';
import {
  attachBrowserGuards,
  enrollActiveMember,
  getBaseURL,
  memberHeaders,
  waitForTransitions
} from './helpers.ts';

const uniqueName = (projectName: string) =>
  `h${projectName.slice(0, 3)}${Date.now().toString(36)}${Math.random().toString(36).slice(2, 6)}`;

const guardOptions = { allowedConsoleErrors: [/status of (401|409|500)/, /net::ERR_FAILED/] };
// Only the checkpoint validation scenario submits a name the server refuses with a 400, which the
// browser reports as a console error; no other history scenario may see one.
const checkpointGuardOptions = {
  allowedConsoleErrors: [...guardOptions.allowedConsoleErrors, /status of 400/]
};
// Only the late password-gate scenario answers with a mocked 403.
const gateGuardOptions = {
  allowedConsoleErrors: [...guardOptions.allowedConsoleErrors, /status of 403/]
};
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
  await page.getByLabel('Name', { exact: true }).fill('Saved from the form');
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
  await page.getByLabel('Name', { exact: true }).fill('Saved from the form');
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

const OLD_BULLET =
  'Cut batch time from 4 hours to 50 minutes. <img src=x onerror="window.__xss=1">';
const NEW_BULLET = 'Cut batch time from 4 hours to 20 minutes. <script>window.__xss=2</script>';

// Creates a work entry and edits its highlight, so the member has revisions to compare.
async function seedEditedHighlight(page: Page, baseURL: string) {
  const headers = await memberHeaders(page);
  const profile = (await (
    await page.request.get(`${baseURL}/api/v1/profile`, { headers })
  ).json()) as { sections: { id: string; slug: string }[] };
  const work = profile.sections.find((s) => s.slug === 'work');
  const created = await page.request.post(
    `${baseURL}/api/v1/profile/sections/${work?.id}/entries`,
    {
      headers,
      data: {
        data: {
          name: 'Fictional Robotics',
          position: 'Data Engineer',
          startDate: '2022-03',
          highlights: [{ text: OLD_BULLET }]
        }
      }
    }
  );
  expect(created.status()).toBe(201);
  const entry = (await created.json()) as {
    id: string;
    version: number;
    data: { highlights: { id: string; text: string }[] };
  };
  const updated = await page.request.put(`${baseURL}/api/v1/profile/entries/${entry.id}`, {
    headers,
    data: {
      expected_version: entry.version,
      data: {
        name: 'Fictional Robotics',
        position: 'Data Engineer',
        startDate: '2022-03',
        highlights: [{ id: entry.data.highlights[0].id, text: NEW_BULLET }]
      }
    }
  });
  expect(updated.status()).toBe(200);
}

// Every sign-in in the e2e run shares one per-IP login throttle (LOGIN_RATE), and a fresh member
// costs two sign-ins. The compare tests only read, so each worker enrols one seeded member and
// every test starts from that member's session cookie.
const compareTest = test.extend<{ page: Page }, { compareMember: { cookies: Cookie[] } }>({
  compareMember: [
    async ({ browser }, use, workerInfo) => {
      const baseURL = getBaseURL();
      const context = await browser.newContext();
      const page = await context.newPage();
      await enrollActiveMember(
        page,
        baseURL,
        uniqueName(workerInfo.project.name),
        'history-pass-compare'
      );
      await seedEditedHighlight(page, baseURL);
      const { cookies } = await context.storageState();
      await context.close();
      await use({ cookies });
    },
    { scope: 'worker' }
  ],
  page: async ({ page, compareMember }, use) => {
    await page.context().addCookies(compareMember.cookies);
    await use(page);
  }
});

for (const { label, size } of viewports) {
  compareTest(
    `${label}: compares a revision with the latest as literal, selectable text`,
    async ({ page }, testInfo) => {
      const baseURL = getBaseURL();
      const guards = await attachBrowserGuards(page, new URL(baseURL).origin, guardOptions);
      await page.setViewportSize(size);

      await page.goto(`${baseURL}/profile`);
      await page.getByTestId('history-open').click();
      const drawer = page.getByTestId('history-drawer');
      await userBurst(drawer).click();
      // The newest row is the edit; the one below it holds the original bullet.
      const rows = drawer.getByTestId('history-revision');
      const latestVersion = Number(await rows.first().getAttribute('data-version'));
      await rows.nth(1).click();
      await expect(drawer.getByTestId('history-compare')).toHaveText('Compare with latest');
      await expectTapTarget(drawer.getByTestId('history-compare'));
      await proofShot(page, testInfo, label, 'compare-bar');
      await drawer.getByTestId('history-compare').click();

      const sides = drawer.getByTestId('history-compare-sides');
      await expect(sides).toContainText(`v${latestVersion - 1}`);
      await expect(sides).toContainText(`v${latestVersion} (latest)`);
      await expect(drawer.getByTestId('history-compare-target')).toHaveValue('latest');
      await expectTapTarget(drawer.getByTestId('history-compare-target'));

      const group = drawer.getByTestId('compare-group').filter({ hasText: 'Fictional Robotics' });
      const field = group.getByTestId('compare-field');
      await expect(field).toHaveCount(1);
      const older = field.getByTestId('compare-older');
      const newer = field.getByTestId('compare-newer');
      // Markup prints as literal text, in full and unchanged.
      await expect(older).toHaveText(OLD_BULLET);
      await expect(newer).toHaveText(NEW_BULLET);
      await expect(older.locator('del')).toContainText(['50']);
      await expect(newer.locator('ins')).toContainText(['20']);
      await expect(drawer.locator('img, script, iframe')).toHaveCount(0);
      expect(await page.evaluate(() => (window as unknown as { __xss?: number }).__xss)).toBe(
        undefined
      );
      await proofShot(page, testInfo, label, 'compare-diff');

      // A member can select the older bullet by hand and get exactly that text.
      await older.evaluate((el) => {
        const range = document.createRange();
        range.selectNodeContents(el);
        const selection = getSelection();
        selection?.removeAllRanges();
        selection?.addRange(range);
      });
      expect(await page.evaluate(() => getSelection()?.toString())).toBe(OLD_BULLET);
      expect(await older.evaluate((el) => getComputedStyle(el).userSelect)).not.toBe('none');

      await drawer.getByRole('button', { name: 'Back to history' }).click();
      await expect(drawer.getByTestId('history-compare')).toBeFocused();
      guards.assertClean();
    }
  );
}

compareTest('compares any two revisions and labels the lower version Older', async ({ page }) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, guardOptions);

  await page.goto(`${baseURL}/profile`);
  await page.getByTestId('history-open').click();
  const drawer = page.getByTestId('history-drawer');
  await userBurst(drawer).click();
  const rows = drawer.getByTestId('history-revision');
  const latestVersion = Number(await rows.first().getAttribute('data-version'));

  // The newest revision has nothing newer, so the member chooses the other side.
  await rows.first().click();
  await expect(drawer.getByTestId('history-compare')).toHaveText('Compare with another');
  await drawer.getByTestId('history-compare').click();
  await expect(drawer.getByTestId('history-compare-pick')).toBeVisible();
  const target = drawer.getByTestId('history-compare-target');
  await target.selectOption({ index: 1 });
  await expect(drawer.getByTestId('history-compare-sides')).toContainText(
    `Older v${latestVersion - 1}`
  );
  await expect(drawer.getByTestId('history-compare-sides')).toContainText(
    `Newer v${latestVersion} (latest)`
  );
  await expect(drawer.getByTestId('compare-group').first()).toBeVisible();
  guards.assertClean();
});

compareTest(
  'a refused account check on a snapshot fetch shows the notice and keeps no data',
  async ({ page }) => {
    const baseURL = getBaseURL();
    const guards = await attachBrowserGuards(page, new URL(baseURL).origin, guardOptions);

    await page.goto(`${baseURL}/profile`);
    await page.getByTestId('history-open').click();
    const drawer = page.getByTestId('history-drawer');
    await userBurst(drawer).click();
    await drawer.getByTestId('history-revision').nth(1).click();

    await page.route(/\/api\/v1\/profile\/revisions\/[^/?]+$/, (route) =>
      route.fulfill({
        status: 409,
        json: {
          code: 'conflict',
          message: 'Another account is signed in',
          details: [{ field: 'member', message: 'mismatch' }]
        }
      })
    );
    await drawer.getByTestId('history-compare').click();
    const notice = drawer.getByTestId('history-member');
    await expect(notice).toBeVisible();
    await expect(notice).toContainText('The active account could not be confirmed.');
    await expect(drawer.getByTestId('history-compare-view')).toHaveCount(0);
    await expect(drawer.getByTestId('compare-group')).toHaveCount(0);
    await expect(drawer.getByTestId('history-revision')).toHaveCount(0);
    await expect(drawer.getByTestId('history-compare')).toHaveCount(0);
    guards.assertClean();
  }
);

compareTest('retries a failed snapshot fetch from the comparison', async ({ page }) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, guardOptions);

  await page.goto(`${baseURL}/profile`);
  await page.getByTestId('history-open').click();
  const drawer = page.getByTestId('history-drawer');
  await userBurst(drawer).click();
  await drawer.getByTestId('history-revision').nth(1).click();

  const single = /\/api\/v1\/profile\/revisions\/[^/?]+$/;
  await page.route(single, (route) => route.abort());
  await drawer.getByTestId('history-compare').click();
  await expect(drawer.getByTestId('history-compare-error')).toBeVisible();
  await page.unroute(single);
  await drawer.getByTestId('history-compare-error').getByRole('button', { name: 'Retry' }).click();
  await expect(drawer.getByTestId('compare-group').first()).toBeVisible();
  await expect(drawer.getByTestId('history-compare-error')).toHaveCount(0);
  guards.assertClean();
});

const memberRefusal = {
  status: 409,
  json: {
    code: 'conflict',
    message: 'Another account is signed in',
    details: [{ field: 'member', message: 'mismatch' }]
  }
} as const;

// The newest two revisions, which the compare bar pairs when the second-newest is selected.
async function newestTwoRevisionIds(page: Page, baseURL: string) {
  const response = await page.request.get(`${baseURL}/api/v1/profile/revisions`, {
    headers: await memberHeaders(page)
  });
  const { revisions } = (await response.json()) as { revisions: { id: string }[] };
  return { latestId: revisions[0].id, olderId: revisions[1].id };
}

const revisionUrl = (id: string) => new RegExp(`/api/v1/profile/revisions/${id}$`);

compareTest(
  'a refusal shows at once while the other snapshot request is still pending',
  async ({ page }) => {
    const baseURL = getBaseURL();
    const guards = await attachBrowserGuards(page, new URL(baseURL).origin, guardOptions);
    const { latestId, olderId } = await newestTwoRevisionIds(page, baseURL);

    await page.goto(`${baseURL}/profile`);
    await page.getByTestId('history-open').click();
    const drawer = page.getByTestId('history-drawer');
    await userBurst(drawer).click();
    await drawer.getByTestId('history-revision').nth(1).click();

    // The selected (older) revision stalls; the latest one is refused straight away.
    let release = () => {};
    const held = new Promise<void>((resolve) => (release = resolve));
    await page.route(revisionUrl(olderId), async (route) => {
      await held;
      await route.continue();
    });
    await page.route(revisionUrl(latestId), (route) => route.fulfill(memberRefusal));
    await drawer.getByTestId('history-compare').click();

    const notice = drawer.getByTestId('history-member');
    await expect(notice).toBeVisible();
    await expect(drawer.getByTestId('history-compare-view')).toHaveCount(0);
    await expect(drawer.getByTestId('history-revision')).toHaveCount(0);

    // The stalled sibling finishing later must not bring the comparison back.
    const finished = page.waitForResponse(revisionUrl(olderId));
    release();
    expect((await finished).status()).toBe(200);
    await expect(notice).toBeVisible();
    await expect(drawer.getByTestId('history-compare-view')).toHaveCount(0);
    await expect(drawer.getByTestId('compare-group')).toHaveCount(0);
    guards.assertClean();
  }
);

compareTest(
  'a refusal after the other snapshot already arrived leaves no comparison behind',
  async ({ page }) => {
    const baseURL = getBaseURL();
    const guards = await attachBrowserGuards(page, new URL(baseURL).origin, guardOptions);
    const { latestId, olderId } = await newestTwoRevisionIds(page, baseURL);

    await page.goto(`${baseURL}/profile`);
    await page.getByTestId('history-open').click();
    const drawer = page.getByTestId('history-drawer');
    await userBurst(drawer).click();
    await drawer.getByTestId('history-revision').nth(1).click();

    // The older snapshot arrives first; the refusal for the latest one is held back until then.
    const olderArrived = page.waitForResponse(revisionUrl(olderId));
    await page.route(revisionUrl(latestId), async (route) => {
      await olderArrived;
      await route.fulfill(memberRefusal);
    });
    await drawer.getByTestId('history-compare').click();
    expect((await olderArrived).status()).toBe(200);

    await expect(drawer.getByTestId('history-member')).toBeVisible();
    await expect(drawer.getByTestId('history-compare-view')).toHaveCount(0);
    await expect(drawer.getByTestId('compare-group')).toHaveCount(0);
    await expect(drawer.getByTestId('history-revision')).toHaveCount(0);

    // After the account is confirmed again, nothing from the refused pair is reused.
    await page.unroute(revisionUrl(latestId));
    const requested: string[] = [];
    page.on('request', (request) => {
      if (/\/api\/v1\/profile\/revisions\/[^/?]+$/.test(request.url()))
        requested.push(request.url());
    });
    await page.keyboard.press('Escape');
    await page.getByTestId('history-open').click();
    await userBurst(drawer).click();
    await drawer.getByTestId('history-revision').nth(1).click();
    await drawer.getByTestId('history-compare').click();
    await expect(drawer.getByTestId('compare-group').first()).toBeVisible();
    expect(requested).toHaveLength(2);
    guards.assertClean();
  }
);

// --- Naming checkpoints (CHIT-60) ---

const checkpointUrl = (id: string) => new RegExp(`/api/v1/profile/revisions/${id}/checkpoints$`);

async function checkpointNames(page: Page, baseURL: string, revisionId: string) {
  const response = await page.request.get(`${baseURL}/api/v1/profile/revisions/${revisionId}`, {
    headers: await memberHeaders(page)
  });
  expect(response.status()).toBe(200);
  const body = (await response.json()) as { checkpoints: { name: string }[] };
  return body.checkpoints.map((c) => c.name);
}

test('names a checkpoint in place without losing loaded pages or touching the profile', async ({
  page
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, checkpointGuardOptions);
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'history-pass-0020');
  await saveBasicsViaApi(page, baseURL, 30);
  const before = await countRevisions(page, baseURL);
  const headers = await memberHeaders(page);
  const profileBefore = await (
    await page.request.get(`${baseURL}/api/v1/profile`, { headers })
  ).json();

  // The console allowance for a 400 is only for the one invalid name below: record every 400 and
  // require exactly that request at the end.
  const badRequests: string[] = [];
  page.on('response', (response) => {
    if (response.status() === 400)
      badRequests.push(`${response.request().method()} ${response.url()}`);
  });

  await page.goto(`${baseURL}/profile`);
  await page.getByTestId('history-open').click();
  const drawer = page.getByTestId('history-drawer');
  await userBurst(drawer).click();
  await drawer.getByTestId('history-load-older').click();
  await expect(drawer.getByTestId('history-load-older')).toHaveCount(0);
  const loaded = await drawer.getByTestId('history-revision').count();
  expect(loaded).toBe(before.total);

  const pick = drawer.getByTestId('history-revision').nth(4);
  const pickedVersion = await pick.getAttribute('data-version');
  await pick.click();
  const open = drawer.getByTestId('history-checkpoint-open');
  await expectTapTarget(open);
  await open.click();
  const input = drawer.getByTestId('history-checkpoint-name');
  await expect(input).toBeFocused();

  // Whitespace only is refused by the server and shown inline; nothing is written.
  await input.fill('   ');
  await drawer.getByTestId('history-checkpoint-save').click();
  await expect(drawer.getByTestId('history-checkpoint-error')).toBeVisible();
  await expect(input).toHaveAttribute('aria-invalid', 'true');
  await expect(input).toBeFocused();
  await expect(pick.getByTestId('history-checkpoints')).toHaveCount(0);

  await input.fill('  Before import  ');
  await proofShot(page, testInfo, 'desktop', 'ac1-paginated-checkpoint-form');
  await drawer.getByTestId('history-checkpoint-save').click();
  await expect(drawer.getByTestId('history-checkpoint-form')).toHaveCount(0);
  await expect(drawer.getByTestId('history-checkpoint-notice')).toContainText('Before import');
  // The badge appears on the same row; pages, order and selection are untouched.
  const row = drawer.locator(`[data-testid="history-revision"][data-version="${pickedVersion}"]`);
  await expect(row.getByTestId('history-checkpoints')).toContainText('Before import');
  await expect(row).toHaveAttribute('aria-pressed', 'true');
  await expect(drawer.getByTestId('history-revision')).toHaveCount(loaded);
  await expect(drawer.getByTestId('history-load-older')).toHaveCount(0);
  await expect(open).toBeFocused();
  await proofShot(page, testInfo, 'desktop', 'ac1-paginated-checkpoint-badge');

  // The same name again on that revision is a duplicate, shown inline.
  await open.click();
  await input.fill('Before import');
  await drawer.getByTestId('history-checkpoint-save').click();
  await expect(drawer.getByTestId('history-checkpoint-error')).toContainText('already used');
  await proofShot(page, testInfo, 'desktop', 'ac1-paginated-checkpoint-duplicate');
  await drawer.getByRole('button', { name: 'Cancel' }).click();
  await expect(drawer.getByTestId('history-checkpoint-form')).toHaveCount(0);
  await expect(open).toBeFocused();

  // Naming wrote no revision and left the live profile as it was.
  const after = await countRevisions(page, baseURL);
  expect(after.total).toBe(before.total);
  const profileAfter = await (
    await page.request.get(`${baseURL}/api/v1/profile`, { headers })
  ).json();
  expect(profileAfter).toEqual(profileBefore);
  expect(badRequests).toHaveLength(1);
  expect(badRequests[0]).toMatch(/^POST .*\/api\/v1\/profile\/revisions\/[^/]+\/checkpoints$/);
  guards.assertClean();
});

for (const { label, size } of viewports) {
  compareTest(
    `${label}: checkpoint form keeps 44px targets and a refused account writes nothing`,
    async ({ page }, testInfo) => {
      const baseURL = getBaseURL();
      const guards = await attachBrowserGuards(page, new URL(baseURL).origin, guardOptions);
      await page.setViewportSize(size);
      const { olderId } = await newestTwoRevisionIds(page, baseURL);
      const name = `Mark ${Date.now().toString(36)}`;

      await page.goto(`${baseURL}/profile`);
      await page.getByTestId('history-open').click();
      const drawer = page.getByTestId('history-drawer');
      await userBurst(drawer).click();
      await drawer.getByTestId('history-revision').nth(1).click();
      await drawer.getByTestId('history-checkpoint-open').click();
      await expectTapTarget(drawer.getByTestId('history-checkpoint-name'));
      await expectTapTarget(drawer.getByTestId('history-checkpoint-save'));
      await expectTapTarget(drawer.getByRole('button', { name: 'Cancel' }));
      await proofShot(page, testInfo, label, 'refusal-checkpoint-form');

      // A 409 member refusal shows the confirmation notice and nothing was written.
      await page.route(checkpointUrl(olderId), (route) => route.fulfill(memberRefusal));
      await drawer.getByTestId('history-checkpoint-name').fill(name);
      await drawer.getByTestId('history-checkpoint-save').click();
      await expect(drawer.getByTestId('history-member')).toBeVisible();
      await expect(drawer.getByTestId('history-revision')).toHaveCount(0);
      await proofShot(page, testInfo, label, 'refusal-checkpoint-member-refused');
      expect(await checkpointNames(page, baseURL, olderId)).not.toContain(name);

      // Once the route is real again the same name saves and shows after a reopen.
      await page.unroute(checkpointUrl(olderId));
      await page.keyboard.press('Escape');
      await page.getByTestId('history-open').click();
      await userBurst(drawer).click();
      await drawer.getByTestId('history-revision').nth(1).click();
      await drawer.getByTestId('history-checkpoint-open').click();
      await drawer.getByTestId('history-checkpoint-name').fill(name);
      await drawer.getByTestId('history-checkpoint-save').click();
      await expect(
        drawer.getByTestId('history-revision').nth(1).getByTestId('history-checkpoints')
      ).toContainText(name);
      await proofShot(page, testInfo, label, 'refusal-checkpoint-badge');
      expect(await checkpointNames(page, baseURL, olderId)).toContain(name);
      guards.assertClean();
    }
  );
}

compareTest(
  'a checkpoint saved after another row was selected still shows on its own row',
  async ({ page }) => {
    const baseURL = getBaseURL();
    const guards = await attachBrowserGuards(page, new URL(baseURL).origin, guardOptions);
    const { olderId } = await newestTwoRevisionIds(page, baseURL);
    const name = `Late ${Date.now().toString(36)}`;

    await page.goto(`${baseURL}/profile`);
    await page.getByTestId('history-open').click();
    const drawer = page.getByTestId('history-drawer');
    await userBurst(drawer).click();
    const rows = drawer.getByTestId('history-revision');
    const named = rows.nth(1);
    await named.click();
    await drawer.getByTestId('history-checkpoint-open').click();
    await drawer.getByTestId('history-checkpoint-name').fill(name);

    // The answer is held until the member has moved to another row.
    let release = () => {};
    const held = new Promise<void>((resolve) => (release = resolve));
    await page.route(checkpointUrl(olderId), async (route) => {
      await held;
      await route.continue();
    });
    const answered = page.waitForResponse(checkpointUrl(olderId));
    await drawer.getByTestId('history-checkpoint-save').click();
    await rows.nth(0).click();
    await expect(drawer.getByTestId('history-checkpoint-form')).toHaveCount(0);
    release();
    expect((await answered).status()).toBe(201);

    // The form stayed closed for the new selection, and the write shows on the row it belongs to.
    await expect(drawer.getByTestId('history-checkpoint-form')).toHaveCount(0);
    await expect(drawer.getByTestId('history-checkpoint-notice')).toHaveCount(0);
    await expect(named.getByTestId('history-checkpoints')).toContainText(name);
    await expect(rows.nth(0).getByTestId('history-checkpoints')).toHaveCount(0);
    await named.click();
    await expect(named.getByTestId('history-checkpoints')).toContainText(name);
    await page.unroute(checkpointUrl(olderId));
    guards.assertClean();
  }
);

// A save that is still pending when History opens finishes later and refreshes the list; these tests
// order that refresh against a checkpoint write at the drawer boundary.
const revisionsListUrl = '**/api/v1/profile/revisions';

// Each fresh member costs two sign-ins against the run's shared per-IP login throttle, so the three
// tests below share one member per worker (30 saves, so a second page exists) and use unique names.
const raceTest = test.extend<{ page: Page }, { raceMember: { cookies: Cookie[] } }>({
  raceMember: [
    async ({ browser }, use, workerInfo) => {
      const baseURL = getBaseURL();
      const context = await browser.newContext();
      const page = await context.newPage();
      await enrollActiveMember(
        page,
        baseURL,
        uniqueName(workerInfo.project.name),
        'history-pass-race'
      );
      await saveBasicsViaApi(page, baseURL, 30);
      const { cookies } = await context.storageState();
      await context.close();
      await use({ cookies });
    },
    { scope: 'worker' }
  ],
  page: async ({ page, raceMember }, use) => {
    await page.context().addCookies(raceMember.cookies);
    await use(page);
  }
});

async function openWithPendingSave(page: Page, baseURL: string) {
  await page.goto(`${baseURL}/profile`);
  let releaseSave = () => {};
  const saveHeld = new Promise<void>((resolve) => (releaseSave = resolve));
  await page.route('**/api/v1/profile/basics', async (route) => {
    if (route.request().method() === 'PUT') await saveHeld;
    await route.continue();
  });
  await page.getByRole('button', { name: 'Edit Basics' }).click();
  await page.getByLabel('Name', { exact: true }).fill('Saved from the form');
  await page.getByRole('button', { name: 'Save Basics' }).click();
  await page.getByTestId('history-open').click();
  const drawer = page.getByTestId('history-drawer');
  await userBurst(drawer).click();
  const row = drawer.getByTestId('history-revision').nth(1);
  const version = await row.getAttribute('data-version');
  await row.click();
  const named = drawer.locator(`[data-testid="history-revision"][data-version="${version}"]`);
  return { drawer, named, releaseSave };
}

// A refresh that adds a newer revision can collapse the burst, so reopen it before reading a row.
async function ensureBurstOpen(drawer: Locator) {
  const burst = userBurst(drawer);
  if ((await burst.getAttribute('aria-expanded')) === 'false') await burst.click();
}

const badgeCount = (named: Locator, name: string) =>
  named.getByTestId('history-checkpoints').getByText(name, { exact: true }).count();

raceTest(
  'a list refresh that left before the write landed after it keeps the badge once',
  async ({ page }) => {
    const baseURL = getBaseURL();
    const guards = await attachBrowserGuards(page, new URL(baseURL).origin, guardOptions);
    const { drawer, named, releaseSave } = await openWithPendingSave(page, baseURL);
    const name = `Stale ${Date.now().toString(36)}`;
    await drawer.getByTestId('history-checkpoint-open').click();
    await drawer.getByTestId('history-checkpoint-name').fill(name);

    // The refresh's response is read now, before the write, and delivered after it.
    let deliver = () => {};
    const delivered = new Promise<void>((resolve) => (deliver = resolve));
    let captured = () => {};
    const wasCaptured = new Promise<void>((resolve) => (captured = resolve));
    await page.route(revisionsListUrl, async (route) => {
      const stale = await route.fetch();
      captured();
      await delivered;
      await route.fulfill({ response: stale });
    });
    releaseSave();
    await wasCaptured;
    await drawer.getByTestId('history-checkpoint-save').click();
    await expect(drawer.getByTestId('history-checkpoint-notice')).toContainText(name);
    expect(await badgeCount(named, name)).toBe(1);

    deliver();
    await expect(drawer.locator('.history-body')).toHaveAttribute('aria-busy', 'false');
    await ensureBurstOpen(drawer);
    await expect(named.getByTestId('history-checkpoints')).toContainText(name);
    expect(await badgeCount(named, name)).toBe(1);
    guards.assertClean();
  }
);

raceTest(
  'a list refresh that already carries the write is not doubled when the answer lands',
  async ({ page }) => {
    const baseURL = getBaseURL();
    const guards = await attachBrowserGuards(page, new URL(baseURL).origin, guardOptions);
    const { drawer, named, releaseSave } = await openWithPendingSave(page, baseURL);
    const name = `Fresh ${Date.now().toString(36)}`;
    await drawer.getByTestId('history-checkpoint-open').click();
    await drawer.getByTestId('history-checkpoint-name').fill(name);

    // The write commits, but its answer is held until the refreshed list has been applied.
    let answer = () => {};
    const answerHeld = new Promise<void>((resolve) => (answer = resolve));
    let committed = () => {};
    const wasCommitted = new Promise<void>((resolve) => (committed = resolve));
    await page.route(/\/api\/v1\/profile\/revisions\/[^/]+\/checkpoints$/, async (route) => {
      const real = await route.fetch();
      committed();
      await answerHeld;
      await route.fulfill({ response: real });
    });
    await drawer.getByTestId('history-checkpoint-save').click();
    await wasCommitted;
    const refreshed = page.waitForResponse(
      (r) => r.url().endsWith('/api/v1/profile/revisions') && r.request().method() === 'GET'
    );
    releaseSave();
    await refreshed;
    await expect(drawer.locator('.history-body')).toHaveAttribute('aria-busy', 'false');
    // The list itself shows the badge before the write's own answer has arrived.
    await ensureBurstOpen(drawer);
    await expect(named.getByTestId('history-checkpoints')).toContainText(name);

    answer();
    await expect(drawer.getByTestId('history-checkpoint-notice')).toContainText(name);
    await ensureBurstOpen(drawer);
    expect(await badgeCount(named, name)).toBe(1);
    guards.assertClean();
  }
);

raceTest(
  'a write answered after closing and reopening History reaches an older retained row',
  async ({ page }) => {
    const baseURL = getBaseURL();
    const guards = await attachBrowserGuards(page, new URL(baseURL).origin, guardOptions);
    await page.goto(`${baseURL}/profile`);
    await page.getByTestId('history-open').click();
    const drawer = page.getByTestId('history-drawer');
    await userBurst(drawer).click();
    await drawer.getByTestId('history-load-older').click();
    await expect(drawer.getByTestId('history-load-older')).toHaveCount(0);
    // A row from the second page: reopening fetches only the first page, so this row is retained, not reloaded.
    const old = drawer.getByTestId('history-revision').nth(26);
    const version = await old.getAttribute('data-version');
    await old.click();
    await drawer.getByTestId('history-checkpoint-open').click();
    const name = `Old ${Date.now().toString(36)}`;
    await drawer.getByTestId('history-checkpoint-name').fill(name);

    let answer = () => {};
    const answerHeld = new Promise<void>((resolve) => (answer = resolve));
    let committed = () => {};
    const wasCommitted = new Promise<void>((resolve) => (committed = resolve));
    await page.route(/\/api\/v1\/profile\/revisions\/[^/]+\/checkpoints$/, async (route) => {
      const real = await route.fetch();
      committed();
      await answerHeld;
      await route.fulfill({ response: real });
    });
    await drawer.getByTestId('history-checkpoint-save').click();
    await wasCommitted;
    await page.keyboard.press('Escape');
    await expect(drawer).toBeHidden();
    await page.getByTestId('history-open').click();
    await expect(drawer.getByRole('status')).toHaveCount(0);
    await expect(userBurst(drawer)).toBeVisible();

    answer();
    await ensureBurstOpen(drawer);
    const row = drawer.locator(`[data-testid="history-revision"][data-version="${version}"]`);
    await expect(row.getByTestId('history-checkpoints')).toContainText(name);
    expect(await badgeCount(row, name)).toBe(1);
    guards.assertClean();
  }
);

// A checkpoint answer the test controls: the request is held until release(), then answered with
// `refusal` instead of reaching the server, so nothing is ever written.
async function startHeldCheckpoint(
  page: Page,
  baseURL: string,
  refusal: { status: number; json: unknown }
) {
  await page.goto(`${baseURL}/profile`);
  await page.getByTestId('history-open').click();
  const drawer = page.getByTestId('history-drawer');
  await ensureBurstOpen(drawer);
  await drawer.getByTestId('history-revision').nth(1).click();
  await drawer.getByTestId('history-checkpoint-open').click();
  await drawer.getByTestId('history-checkpoint-name').fill(`Held ${Date.now().toString(36)}`);
  let release = () => {};
  const held = new Promise<void>((resolve) => (release = resolve));
  const answered = page.waitForResponse(
    (r) =>
      /\/profile\/revisions\/[^/]+\/checkpoints$/.test(r.url()) && r.request().method() === 'POST'
  );
  await page.route(/\/api\/v1\/profile\/revisions\/[^/]+\/checkpoints$/, async (route) => {
    await held;
    await route.fulfill(refusal);
  });
  await drawer.getByTestId('history-checkpoint-save').click();
  return { drawer, release, answered };
}

async function closeAndReopen(page: Page, drawer: Locator) {
  await page.keyboard.press('Escape');
  await expect(drawer).toBeHidden();
  await page.getByTestId('history-open').click();
  await expect(drawer.getByRole('status')).toHaveCount(0);
  await expect(userBurst(drawer)).toBeVisible();
}

const sessionRefusal = {
  status: 401,
  json: { code: 'unauthorized', message: 'Sign in to continue' }
} as const;
const gateRefusal = {
  status: 403,
  json: {
    code: 'forbidden',
    message: 'Change your password first',
    details: [{ field: 'must_change_password', message: 'Change your password first' }]
  }
} as const;

for (const [label, refusal, notice] of [
  ['member', memberRefusal, 'history-member'],
  ['session', sessionRefusal, 'history-session']
] as const) {
  raceTest(
    `a late ${label} refusal after closing and reopening History drops the held rows and shows its notice`,
    async ({ page }) => {
      const baseURL = getBaseURL();
      const guards = await attachBrowserGuards(page, new URL(baseURL).origin, guardOptions);
      const { drawer, release, answered } = await startHeldCheckpoint(page, baseURL, refusal);
      await closeAndReopen(page, drawer);
      expect(await drawer.getByTestId('history-revision').count()).toBeGreaterThan(0);

      release();
      await answered;
      await expect(drawer.getByTestId(notice)).toBeVisible();
      await expect(drawer.getByTestId('history-revision')).toHaveCount(0);
      await expect(drawer.getByTestId('history-burst')).toHaveCount(0);
      guards.assertClean();
    }
  );
}

raceTest('a late password gate after History closed does not navigate', async ({ page }) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, gateGuardOptions);
  const { drawer, release, answered } = await startHeldCheckpoint(page, baseURL, gateRefusal);
  await page.keyboard.press('Escape');
  await expect(drawer).toBeHidden();

  release();
  await answered;
  // Let any redirect the answer would cause run before asserting that none happened.
  await page.waitForTimeout(400);
  await expect(page).toHaveURL(`${baseURL}/profile`);
  await expect(page.getByTestId('history-open')).toBeVisible();
  guards.assertClean();
});

raceTest(
  'a password gate while History is open sends the member to change their password',
  async ({ page }) => {
    const baseURL = getBaseURL();
    const { release } = await startHeldCheckpoint(page, baseURL, gateRefusal);
    release();
    await expect(page).toHaveURL(`${baseURL}/change-password`);
  }
);

// --- Restore only (CHIT-61) ---

const restorePhone = { width: 390, height: 844 } as const;
const restoreUrl = /\/api\/v1\/profile\/revisions\/[^/]+\/restore$/;

type LiveEntry = { id: string; version: number };

async function liveProfile(page: Page, baseURL: string) {
  const response = await page.request.get(`${baseURL}/api/v1/profile`, {
    headers: await memberHeaders(page)
  });
  expect(response.status()).toBe(200);
  return (await response.json()) as {
    basics: { version: number };
    sections: { id: string; slug: string }[];
  };
}

async function setBasicsName(page: Page, baseURL: string, name: string) {
  const { basics } = await liveProfile(page, baseURL);
  const response = await page.request.put(`${baseURL}/api/v1/profile/basics`, {
    headers: await memberHeaders(page),
    data: {
      expected_version: basics.version,
      name,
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

async function addWorkEntry(
  page: Page,
  baseURL: string,
  name: string,
  position: string
): Promise<LiveEntry> {
  const work = (await liveProfile(page, baseURL)).sections.find((s) => s.slug === 'work');
  const response = await page.request.post(
    `${baseURL}/api/v1/profile/sections/${work?.id}/entries`,
    { headers: await memberHeaders(page), data: { data: { name, position, startDate: '2022-03' } } }
  );
  expect(response.status()).toBe(201);
  return (await response.json()) as LiveEntry;
}

async function newestVersion(page: Page, baseURL: string) {
  const response = await page.request.get(`${baseURL}/api/v1/profile/revisions`, {
    headers: await memberHeaders(page)
  });
  const { revisions } = (await response.json()) as { revisions: { version: number }[] };
  return revisions[0].version;
}

async function openRestoreFor(page: Page, version: number) {
  await page.getByTestId('history-open').click();
  const drawer = page.getByTestId('history-drawer');
  await expect(drawer.getByTestId('history-revision').first()).toBeVisible();
  await ensureBurstOpen(drawer);
  await drawer.locator(`[data-testid="history-revision"][data-version="${version}"]`).click();
  await drawer.getByTestId('history-restore').click();
  const dialog = page.getByTestId('restore-dialog');
  await expect(dialog.getByTestId('restore-cancel')).toBeFocused();
  return { drawer, dialog };
}

test('restore only: previews exact changes, restores, and resets open editors', async ({
  page
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, guardOptions);
  await page.setViewportSize(restorePhone);
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'history-pass-0011');
  await setBasicsName(page, baseURL, 'Original Name');
  const kept = await addWorkEntry(page, baseURL, 'Acme', 'Dev');
  const dropped = await addWorkEntry(page, baseURL, 'Beta', 'Intern');
  const targetVersion = await newestVersion(page, baseURL);

  const headers = await memberHeaders(page);
  await setBasicsName(page, baseURL, 'Changed Name');
  const edit = await page.request.put(`${baseURL}/api/v1/profile/entries/${kept.id}`, {
    headers,
    data: {
      expected_version: kept.version,
      data: { name: 'Acme', position: 'Lead', startDate: '2022-03' }
    }
  });
  expect(edit.status()).toBe(200);
  const removal = await page.request.delete(
    `${baseURL}/api/v1/profile/entries/${dropped.id}?expected_version=${dropped.version}`,
    { headers }
  );
  expect(removal.status()).toBe(204);
  const gamma = await addWorkEntry(page, baseURL, 'Gamma', 'Founder');

  await page.goto(`${baseURL}/profile`);
  await page.getByRole('button', { name: 'Edit Basics' }).click();
  await page.getByLabel('Name', { exact: true }).fill('Unsaved draft');
  // An editor open on an entry the restore will remove.
  await page.locator(`#edit-${gamma.id}`).click();
  await expect(page.locator('#add-work')).toBeDisabled();

  const { drawer, dialog } = await openRestoreFor(page, targetVersion);
  await expect(dialog.getByRole('heading', { name: `Restore v${targetVersion}?` })).toBeVisible();
  const summary = dialog.getByTestId('restore-summary');
  await expect(summary).toContainText('Basics will change');
  await expect(summary.getByTestId('restore-group-entries-changed')).toContainText(
    '1 entry changed'
  );
  await expect(summary.getByTestId('restore-group-entries-changed')).toContainText('Acme · Dev');
  await expect(summary.getByTestId('restore-group-entries-removed')).toContainText(
    '1 entry removed'
  );
  await expect(summary.getByTestId('restore-group-entries-removed')).toContainText('Gamma');
  await expect(summary.getByTestId('restore-group-entries-back')).toContainText(
    '1 entry brought back'
  );
  await expect(summary.getByTestId('restore-group-entries-back')).toContainText('Beta');
  await waitForTransitions(dialog);
  await expectTapTarget(dialog.getByTestId('restore-cancel'));
  await expectTapTarget(dialog.getByTestId('restore-confirm'));
  await proofShot(page, testInfo, 'phone', 'restore-preview');

  let posts = 0;
  page.on('request', (request) => {
    if (request.method() === 'POST' && restoreUrl.test(request.url())) posts++;
  });
  await dialog.getByTestId('restore-confirm').dblclick();
  await expect(dialog).toBeHidden();
  expect(posts).toBe(1);

  await expect(drawer.getByTestId('history-restore-notice')).toContainText(
    `Restored v${targetVersion}`
  );
  await ensureBurstOpen(drawer);
  await expect(drawer.getByTestId('history-revision').first()).toContainText(
    `Restored from v${targetVersion}`
  );
  await proofShot(page, testInfo, 'phone', 'restored');
  await page.keyboard.press('Escape');

  // The open Basics form was rebuilt from the restored profile; the draft is gone.
  await expect(page.getByLabel('Name', { exact: true })).toHaveValue('Original Name');
  await page.getByRole('button', { name: 'Cancel' }).click();
  await expect(page.getByTestId('profile-basics')).toContainText('Original Name');
  const rows = page.getByTestId('entry-row');
  await expect(rows.filter({ hasText: 'Beta' })).toHaveCount(1);
  await expect(rows.filter({ hasText: 'Gamma' })).toHaveCount(0);
  await expect(rows.filter({ hasText: 'Lead' })).toHaveCount(0);
  // Its editor closed with it, so the other Add Entry buttons work again.
  await expect(page.locator(`#edit-${gamma.id}`)).toHaveCount(0);
  await expect(page.locator('#add-work')).toBeEnabled();
  guards.assertClean();
});

test('restore only: a stale preview refreshes, keeps the open form text, and asks again', async ({
  page
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, guardOptions);
  await page.setViewportSize(restorePhone);
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'history-pass-0012');
  await setBasicsName(page, baseURL, 'Original Name');
  const targetVersion = await newestVersion(page, baseURL);
  await setBasicsName(page, baseURL, 'Changed Name');

  await page.goto(`${baseURL}/profile`);
  await page.getByRole('button', { name: 'Edit Basics' }).click();
  await page.getByLabel('Name', { exact: true }).fill('Keep this draft');
  const bodies: { current_revision_id: string }[] = [];
  page.on('request', (request) => {
    if (request.method() === 'POST' && restoreUrl.test(request.url())) {
      bodies.push(request.postDataJSON() as { current_revision_id: string });
    }
  });

  const { dialog } = await openRestoreFor(page, targetVersion);
  await expect(dialog.getByTestId('restore-summary')).toContainText('Basics will change');
  // Another save lands while the dialog is open.
  await setBasicsName(page, baseURL, 'Saved elsewhere');

  await dialog.getByTestId('restore-confirm').click();
  const notice = dialog.getByTestId('restore-stale');
  await expect(notice).toContainText('Your profile changed since this preview opened');
  await expect(notice).toContainText('may already have applied');
  await expect(dialog).toBeVisible();
  await expect(dialog.getByTestId('restore-cancel')).toBeFocused();
  await expect(dialog.getByTestId('restore-confirm')).toBeEnabled();
  await expect(page.getByLabel('Name', { exact: true })).toHaveValue('Keep this draft');
  expect(bodies).toHaveLength(1);
  await proofShot(page, testInfo, 'phone', 'restore-stale');

  // The second confirmation uses the revision the rebuilt preview was made from.
  await dialog.getByTestId('restore-confirm').click();
  await expect(dialog).toBeHidden();
  expect(bodies).toHaveLength(2);
  expect(bodies[1].current_revision_id).not.toBe(bodies[0].current_revision_id);
  await page.keyboard.press('Escape');
  await expect(page.getByLabel('Name', { exact: true })).toHaveValue('Original Name');
  guards.assertClean();
});

const olderRevisionRow = async (drawer: Locator) => {
  await expect(drawer.getByTestId('history-revision').first()).toBeVisible();
  await ensureBurstOpen(drawer);
  return drawer.getByTestId('history-revision').nth(1);
};

compareTest(
  'restore only: restoring the latest revision says nothing changes',
  async ({ page }) => {
    const baseURL = getBaseURL();
    const guards = await attachBrowserGuards(page, new URL(baseURL).origin, guardOptions);
    await page.setViewportSize(restorePhone);
    let posts = 0;
    page.on('request', (request) => {
      if (request.method() === 'POST' && restoreUrl.test(request.url())) posts++;
    });
    await page.goto(`${baseURL}/profile`);
    await page.getByTestId('history-open').click();
    const drawer = page.getByTestId('history-drawer');
    await expect(drawer.getByTestId('history-revision').first()).toBeVisible();
    await ensureBurstOpen(drawer);
    await drawer.getByTestId('history-revision').first().click();
    await drawer.getByTestId('history-restore').click();

    const dialog = page.getByTestId('restore-dialog');
    await expect(dialog.getByTestId('restore-noop')).toContainText('makes no changes');
    await expect(dialog.getByTestId('restore-confirm')).toHaveCount(0);
    await expect(dialog.getByTestId('restore-cancel')).toHaveText('Close');
    await dialog.getByTestId('restore-cancel').click();
    await expect(dialog).toBeHidden();
    await expect(drawer.getByTestId('history-restore')).toBeFocused();
    expect(posts).toBe(0);
    guards.assertClean();
  }
);

compareTest(
  'restore only: a server answer of restored false says nothing changed',
  async ({ page }) => {
    const baseURL = getBaseURL();
    const guards = await attachBrowserGuards(page, new URL(baseURL).origin, guardOptions);
    await page.setViewportSize(restorePhone);
    const list = await page.request.get(`${baseURL}/api/v1/profile/revisions`, {
      headers: await memberHeaders(page)
    });
    const { revisions } = (await list.json()) as { revisions: unknown[] };
    await page.route(restoreUrl, (route) =>
      route.fulfill({ status: 200, json: { restored: false, revision: revisions[0] } })
    );
    await page.goto(`${baseURL}/profile`);
    await page.getByTestId('history-open').click();
    const drawer = page.getByTestId('history-drawer');
    await (await olderRevisionRow(drawer)).click();
    await drawer.getByTestId('history-restore').click();
    const dialog = page.getByTestId('restore-dialog');
    await dialog.getByTestId('restore-confirm').click();
    await expect(dialog.getByTestId('restore-unchanged')).toContainText('Nothing changed');
    await expect(dialog.getByTestId('restore-confirm')).toHaveCount(0);
    guards.assertClean();
  }
);

compareTest(
  'restore only: a member refusal is not mistaken for a stale preview',
  async ({ page }) => {
    const baseURL = getBaseURL();
    const guards = await attachBrowserGuards(page, new URL(baseURL).origin, guardOptions);
    await page.setViewportSize(restorePhone);
    await page.route(restoreUrl, (route) => route.fulfill(memberRefusal));
    await page.goto(`${baseURL}/profile`);
    await page.getByTestId('history-open').click();
    const drawer = page.getByTestId('history-drawer');
    await (await olderRevisionRow(drawer)).click();
    await drawer.getByTestId('history-restore').click();
    const dialog = page.getByTestId('restore-dialog');
    await dialog.getByTestId('restore-confirm').click();
    await expect(dialog.getByTestId('restore-member-conflict')).toContainText(
      'active account could not be confirmed'
    );
    await expect(dialog.getByTestId('restore-stale')).toHaveCount(0);
    await expect(dialog.getByTestId('restore-confirm')).toHaveCount(0);
    guards.assertClean();
  }
);

compareTest(
  'restore only: a failed or refused request keeps the dialog open and Retry works',
  async ({ page }) => {
    const baseURL = getBaseURL();
    const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
      allowedConsoleErrors: [...guardOptions.allowedConsoleErrors, /status of 400/]
    });
    await page.setViewportSize(restorePhone);
    const list = await page.request.get(`${baseURL}/api/v1/profile/revisions`, {
      headers: await memberHeaders(page)
    });
    const { revisions } = (await list.json()) as { revisions: unknown[] };
    const answers = [
      (route: Route) => route.abort(),
      (route: Route) =>
        route.fulfill({
          status: 400,
          json: {
            code: 'invalid_input',
            message: 'Some fields are not valid',
            details: [{ field: 'mode', message: 'is required' }]
          }
        }),
      (route: Route) =>
        route.fulfill({ status: 200, json: { restored: false, revision: revisions[0] } })
    ];
    await page.route(restoreUrl, (route) =>
      (answers.shift() as (r: Route) => Promise<void>)(route)
    );
    await page.goto(`${baseURL}/profile`);
    await page.getByTestId('history-open').click();
    const drawer = page.getByTestId('history-drawer');
    await (await olderRevisionRow(drawer)).click();
    await drawer.getByTestId('history-restore').click();
    const dialog = page.getByTestId('restore-dialog');
    await dialog.getByTestId('restore-confirm').click();
    const error = dialog.getByTestId('restore-error');
    await expect(error).toContainText('may already have applied');
    await expect(dialog).toBeVisible();
    await error.getByRole('button', { name: 'Retry' }).click();
    // A 400 is a definite refusal, not a lost answer.
    await expect(error).toContainText('Nothing was changed');
    await expect(error).not.toContainText('may already have applied');
    await error.getByRole('button', { name: 'Retry' }).click();
    await expect(dialog.getByTestId('restore-unchanged')).toBeVisible();
    guards.assertClean();
  }
);

compareTest(
  'restore only: closing after a lost answer rereads the profile and history',
  async ({ page }) => {
    const baseURL = getBaseURL();
    const guards = await attachBrowserGuards(page, new URL(baseURL).origin, guardOptions);
    await page.setViewportSize(restorePhone);
    await page.route(restoreUrl, (route) => route.abort());
    await page.goto(`${baseURL}/profile`);
    await page.getByTestId('history-open').click();
    const drawer = page.getByTestId('history-drawer');
    await (await olderRevisionRow(drawer)).click();
    await drawer.getByTestId('history-restore').click();
    const dialog = page.getByTestId('restore-dialog');
    await dialog.getByTestId('restore-confirm').click();
    await expect(dialog.getByTestId('restore-error')).toBeVisible();

    const reread = page.waitForRequest(
      (request) =>
        request.method() === 'GET' && /\/api\/v1\/profile\/revisions(\?|$)/.test(request.url())
    );
    await dialog.getByTestId('restore-cancel').click();
    await reread;
    await expect(dialog).toBeHidden();
    await expect(drawer.getByTestId('history-restore')).toBeFocused();
    guards.assertClean();
  }
);

test('restore only: a lost answer that did apply restarts open editors on close', async ({
  page
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, guardOptions);
  await page.setViewportSize(restorePhone);
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'history-pass-0013');
  await setBasicsName(page, baseURL, 'Original Name');
  const targetVersion = await newestVersion(page, baseURL);
  await setBasicsName(page, baseURL, 'Changed Name');

  await page.goto(`${baseURL}/profile`);
  await page.getByRole('button', { name: 'Edit Basics' }).click();
  await page.getByLabel('Name', { exact: true }).fill('Stale draft');
  // The server applies the restore, then the answer is lost.
  await page.route(restoreUrl, async (route) => {
    await route.fetch();
    await route.abort();
  });
  const { dialog } = await openRestoreFor(page, targetVersion);
  await dialog.getByTestId('restore-confirm').click();
  await expect(dialog.getByTestId('restore-error')).toContainText('may already have applied');
  await dialog.getByTestId('restore-cancel').click();
  await expect(dialog).toBeHidden();
  await page.keyboard.press('Escape');
  await expect(page.getByLabel('Name', { exact: true })).toHaveValue('Original Name');
  guards.assertClean();
});

test('restore only: a lost answer with a failed history reload still restarts open editors', async ({
  page
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, guardOptions);
  await page.setViewportSize(restorePhone);
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'history-pass-0014');
  await setBasicsName(page, baseURL, 'Original Name');
  const targetVersion = await newestVersion(page, baseURL);
  await setBasicsName(page, baseURL, 'Changed Name');

  await page.goto(`${baseURL}/profile`);
  await page.getByRole('button', { name: 'Edit Basics' }).click();
  await page.getByLabel('Name', { exact: true }).fill('Stale draft');
  // The server applies the restore, then the answer is lost.
  await page.route(restoreUrl, async (route) => {
    await route.fetch();
    await route.abort();
  });
  const { dialog } = await openRestoreFor(page, targetVersion);
  await dialog.getByTestId('restore-confirm').click();
  await expect(dialog.getByTestId('restore-error')).toContainText('may already have applied');
  // The list reread after closing fails, so the outcome is unknown to the drawer.
  await page.route('**/api/v1/profile/revisions', (route) => route.abort());
  await dialog.getByTestId('restore-cancel').click();
  await expect(dialog).toBeHidden();
  await page.keyboard.press('Escape');
  await expect(page.getByLabel('Name', { exact: true })).toHaveValue('Original Name');
  guards.assertClean();
});

// --- Restore and merge (CHIT-62) ---

type LiveWorkEntry = { id: string; sort_order: number; data: { name?: string; position?: string } };

async function liveWorkEntries(page: Page, baseURL: string): Promise<LiveWorkEntry[]> {
  const response = await page.request.get(`${baseURL}/api/v1/profile`, {
    headers: await memberHeaders(page)
  });
  const { sections } = (await response.json()) as {
    sections: { slug: string; entries: LiveWorkEntry[] }[];
  };
  const work = sections.find((s) => s.slug === 'work')?.entries ?? [];
  return [...work].sort((a, b) => a.sort_order - b.sort_order);
}

async function deleteEntry(page: Page, baseURL: string, entry: LiveEntry) {
  const response = await page.request.delete(
    `${baseURL}/api/v1/profile/entries/${entry.id}?expected_version=${entry.version}`,
    { headers: await memberHeaders(page) }
  );
  expect(response.status()).toBe(204);
}

// Atlas was deleted and created again under a new ID since the target revision, and Comet is new.
async function seedRecreatedAtlas(page: Page, baseURL: string) {
  const atlasOld = await addWorkEntry(page, baseURL, 'Atlas', 'Older role');
  const borealis = await addWorkEntry(page, baseURL, 'Borealis', 'Analyst');
  const targetVersion = await newestVersion(page, baseURL);
  await deleteEntry(page, baseURL, atlasOld);
  const atlasNew = await addWorkEntry(page, baseURL, 'Atlas', 'Newer role');
  const comet = await addWorkEntry(page, baseURL, 'Comet', 'Founder');
  return { atlasOld, borealis, atlasNew, comet, targetVersion };
}

type RestoreBody = {
  current_revision_id: string;
  mode: string;
  merge?: Record<string, unknown> | null;
};

function captureRestoreBodies(page: Page) {
  const bodies: RestoreBody[] = [];
  page.on('request', (request) => {
    if (request.method() === 'POST' && restoreUrl.test(request.url())) {
      bodies.push(request.postDataJSON() as RestoreBody);
    }
  });
  return bodies;
}

const entryAction = (dialog: Locator, id: string) =>
  dialog.locator(`[data-testid="restore-entry-action"][data-entry-id="${id}"]`);
const conflictFor = (dialog: Locator, id: string) =>
  dialog.locator(`[data-testid="restore-conflict"][data-entry-id="${id}"]`);

test('restore and merge: pairs a recreated entry, keeps a newer one, and confirms once resolved', async ({
  page
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, guardOptions);
  await page.setViewportSize(restorePhone);
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'history-pass-0021');
  const { atlasOld, borealis, atlasNew, comet, targetVersion } = await seedRecreatedAtlas(
    page,
    baseURL
  );
  const bodies = captureRestoreBodies(page);

  await page.goto(`${baseURL}/profile`);
  const { drawer, dialog } = await openRestoreFor(page, targetVersion);
  await dialog.getByText('Restore and merge', { exact: true }).click();
  await expect(dialog.getByTestId('restore-mode-merge')).toBeChecked();
  await waitForTransitions(dialog);
  // A full-screen sheet on a phone.
  const box = await dialog.boundingBox();
  expect(box?.width).toBe(restorePhone.width);
  expect(box?.height).toBe(restorePhone.height);

  // Same title, different IDs: never paired by default.
  await expect(entryAction(dialog, atlasNew.id)).toHaveValue('remove');
  await expect(entryAction(dialog, comet.id)).toHaveValue('remove');
  const summary = dialog.getByTestId('restore-summary');
  await expect(summary.getByTestId('restore-group-entries-back')).toContainText(
    'Atlas · Older role'
  );
  await expect(summary.getByTestId('restore-group-entries-removed')).toContainText(
    'Atlas · Newer role'
  );
  await expect(dialog.getByTestId('restore-conflict')).toHaveCount(0);
  await expectTapTarget(entryAction(dialog, atlasNew.id));
  await expectTapTarget(dialog.locator('.restore-mode').first());

  await entryAction(dialog, atlasNew.id).selectOption(`pair:${atlasOld.id}`);
  await entryAction(dialog, comet.id).selectOption('keep');
  const conflict = conflictFor(dialog, atlasNew.id);
  await expect(conflict).toContainText('Older role');
  await expect(conflict).toContainText('Newer role');
  await expect(dialog.getByTestId('restore-conflicts-left')).toHaveText(
    '1 conflict left to resolve'
  );
  await expect(dialog.getByTestId('restore-confirm')).toBeDisabled();
  await expectTapTarget(conflict.locator('label').first());
  await proofShot(page, testInfo, 'phone', 'merge-conflict');

  await conflict.getByText('Use older version').click();
  await expect(conflict.getByTestId('restore-use-restored')).toBeChecked();
  await expect(dialog.getByTestId('restore-conflicts-left')).toHaveText('All conflicts resolved');
  await expect(dialog.getByTestId('restore-confirm')).toBeEnabled();
  await expect(dialog.getByTestId('restore-confirm')).toHaveText(
    `Restore and merge v${targetVersion}`
  );
  const order = summary.getByTestId(/^restore-group-order-/);
  await expect(order.locator('li')).toHaveText([
    'Atlas · Older role (paired)',
    'Borealis · Analyst',
    'Comet · Founder (kept)'
  ]);
  await proofShot(page, testInfo, 'phone', 'merge-resolved');

  await dialog.getByTestId('restore-confirm').click();
  await expect(dialog).toBeHidden();
  expect(bodies).toHaveLength(1);
  expect(bodies[0]).toEqual({
    current_revision_id: bodies[0].current_revision_id,
    mode: 'restore_and_merge',
    merge: {
      section_pairs: [],
      entry_pairs: [{ restored_entry_id: atlasOld.id, current_entry_id: atlasNew.id }],
      conflict_resolutions: [{ entry_id: atlasNew.id, keep: 'restored' }],
      keep_current_entry_ids: [comet.id]
    }
  });
  await expect(drawer.getByTestId('history-restore-notice')).toContainText(
    `Restored v${targetVersion}`
  );

  // One Atlas, with the older text under the current ID, then Borealis, then the kept Comet.
  const live = await liveWorkEntries(page, baseURL);
  expect(live.map((e) => [e.id, e.data.name, e.data.position])).toEqual([
    [atlasNew.id, 'Atlas', 'Older role'],
    [borealis.id, 'Borealis', 'Analyst'],
    [comet.id, 'Comet', 'Founder']
  ]);
  await page.keyboard.press('Escape');
  await expect(page.getByTestId('entry-row').filter({ hasText: 'Atlas' })).toHaveCount(1);
  await expect(page.getByTestId('entry-row').filter({ hasText: 'Newer role' })).toHaveCount(0);
  guards.assertClean();
});

test('restore and merge: a stale preview keeps the choices and open form text, then asks again', async ({
  page
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, guardOptions);
  await page.setViewportSize({ width: 1280, height: 800 });
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'history-pass-0022');
  const { atlasOld, atlasNew, comet, targetVersion } = await seedRecreatedAtlas(page, baseURL);
  const bodies = captureRestoreBodies(page);

  await page.goto(`${baseURL}/profile`);
  await page.getByRole('button', { name: 'Edit Basics' }).click();
  await page.getByLabel('Name', { exact: true }).fill('Keep this draft');
  const { dialog } = await openRestoreFor(page, targetVersion);
  await dialog.getByTestId('restore-mode-merge').check();
  await waitForTransitions(dialog);
  // Wider than the 28rem confirm dialog on desktop.
  expect((await dialog.boundingBox())?.width).toBeGreaterThan(700);

  await entryAction(dialog, atlasNew.id).selectOption(`pair:${atlasOld.id}`);
  await conflictFor(dialog, atlasNew.id).getByText('Use current version').click();
  await entryAction(dialog, comet.id).selectOption('keep');
  await proofShot(page, testInfo, 'desktop', 'merge-desktop');

  // Another save lands while the dialog is open.
  await setBasicsName(page, baseURL, 'Saved elsewhere');
  await dialog.getByTestId('restore-confirm').click();
  await expect(dialog.getByTestId('restore-stale')).toContainText(
    'Your profile changed since this preview opened'
  );
  await expect(dialog.getByTestId('restore-member-conflict')).toHaveCount(0);
  // The rebuilt preview keeps every choice that still applies.
  await expect(dialog.getByTestId('restore-mode-merge')).toBeChecked();
  await expect(entryAction(dialog, atlasNew.id)).toHaveValue(`pair:${atlasOld.id}`);
  await expect(entryAction(dialog, comet.id)).toHaveValue('keep');
  await expect(conflictFor(dialog, atlasNew.id).getByTestId('restore-use-current')).toBeChecked();
  await expect(dialog.getByTestId('restore-confirm')).toBeEnabled();
  await expect(page.getByLabel('Name', { exact: true })).toHaveValue('Keep this draft');
  expect(bodies).toHaveLength(1);

  await dialog.getByTestId('restore-confirm').click();
  await expect(dialog).toBeHidden();
  expect(bodies).toHaveLength(2);
  expect(bodies[1].current_revision_id).not.toBe(bodies[0].current_revision_id);
  expect(bodies[1].merge).toEqual(bodies[0].merge);
  const live = await liveWorkEntries(page, baseURL);
  expect(live.map((e) => [e.id, e.data.position])).toEqual([
    [atlasNew.id, 'Newer role'],
    [expect.any(String), 'Analyst'],
    [comet.id, 'Founder']
  ]);
  guards.assertClean();
});

compareTest(
  'restore and merge: a member refusal is not mistaken for a stale preview',
  async ({ page }) => {
    const baseURL = getBaseURL();
    const guards = await attachBrowserGuards(page, new URL(baseURL).origin, guardOptions);
    await page.setViewportSize(restorePhone);
    await page.route(restoreUrl, (route) => route.fulfill(memberRefusal));
    await page.goto(`${baseURL}/profile`);
    await page.getByTestId('history-open').click();
    const drawer = page.getByTestId('history-drawer');
    await (await olderRevisionRow(drawer)).click();
    await drawer.getByTestId('history-restore').click();
    const dialog = page.getByTestId('restore-dialog');
    await dialog.getByTestId('restore-mode-merge').check();
    // The seeded profile edited a highlight since, so one conflict needs a choice first.
    await expect(dialog.getByTestId('restore-confirm')).toBeDisabled();
    await dialog.getByTestId('restore-use-restored').check();
    await dialog.getByTestId('restore-confirm').click();
    await expect(dialog.getByTestId('restore-member-conflict')).toContainText(
      'active account could not be confirmed'
    );
    await expect(dialog.getByTestId('restore-stale')).toHaveCount(0);
    await expect(dialog.getByTestId('restore-confirm')).toHaveCount(0);
    guards.assertClean();
  }
);

// No route creates or deletes sections, so the section pair runs on served snapshots. The server
// side of a section pair is covered by TestRestoreMergeAppliesPairsConflictsAndKeptOrdering.
test('restore and merge: pairs a newer section, moves its kept entry in, and hides it', async ({
  page
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, guardOptions);
  await page.setViewportSize({ width: 1280, height: 800 });
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'history-pass-0023');
  await addWorkEntry(page, baseURL, 'Seed', 'Engineer');
  await setBasicsName(page, baseURL, 'Two revisions');
  const list = await page.request.get(`${baseURL}/api/v1/profile/revisions`, {
    headers: await memberHeaders(page)
  });
  const { revisions } = (await list.json()) as {
    revisions: { id: string; version: number }[];
  };
  const [latest, older] = revisions;
  const id = (n: number) => `0196${String(n).padStart(4, '0')}-0000-7000-8000-000000000000`;
  const basics = { name: 'Ada', links: [], summary_variants: [], custom: {} };
  const work = (sectionId: string, title: string, entries: unknown[], sort = 0) => ({
    id: sectionId,
    slug: `slug-${sectionId}`,
    title,
    entry_type: 'work',
    sort_order: sort,
    is_hidden: false,
    is_custom: sort > 0,
    entries
  });
  const job = (entryId: string, name: string, sort: number) => ({
    id: entryId,
    data: { name, position: 'Engineer' },
    display_style: 'full',
    is_featured: false,
    sort_order: sort
  });
  const snapshotOf = (sections: unknown[]) => ({
    snapshot_schema_version: 1,
    basics,
    sections
  });
  const served: Record<string, unknown> = {
    [older.id]: snapshotOf([work(id(1), 'Work', [job(id(11), 'Acme', 0)])]),
    [latest.id]: snapshotOf([
      work(id(1), 'Work', [job(id(11), 'Acme', 0)]),
      work(id(2), 'Recent Work', [job(id(21), 'Gamma', 0), job(id(22), 'Dropped', 1)], 5)
    ])
  };
  await page.route(/\/api\/v1\/profile\/revisions\/[^/?]+$/, async (route) => {
    const revisionId = new URL(route.request().url()).pathname.split('/').pop() as string;
    const snapshot = served[revisionId];
    if (route.request().method() !== 'GET' || !snapshot) return route.fallback();
    const response = await route.fetch();
    const detail = (await response.json()) as Record<string, unknown>;
    await route.fulfill({ response, json: { ...detail, snapshot } });
  });
  const bodies = captureRestoreBodies(page);
  await page.route(restoreUrl, (route) =>
    route.fulfill({ status: 200, json: { restored: true, revision: latest } })
  );

  await page.goto(`${baseURL}/profile`);
  const { dialog } = await openRestoreFor(page, older.version);
  await dialog.getByTestId('restore-mode-merge').check();
  const sectionPair = dialog.locator(
    `[data-testid="restore-section-pair"][data-section-id="${id(2)}"]`
  );
  await expect(sectionPair).toHaveValue('');
  // Entries of an unpaired newer section offer no choice; they go with the section.
  await expect(dialog.getByTestId('restore-entry-action')).toHaveCount(0);
  await expect(dialog.getByTestId('restore-group-sections-hidden')).toContainText(
    'Recent Work: section hidden, its 2 entries removed'
  );
  await expect(dialog.getByTestId('restore-merge-panel')).toContainText('Newer sections');

  await expectTapTarget(sectionPair);
  await sectionPair.selectOption(id(1));
  await entryAction(dialog, id(21)).selectOption('keep');
  // Unpairing drops the keep for good: pairing again starts from Remove.
  await sectionPair.selectOption('');
  await expect(dialog.getByTestId('restore-entry-action')).toHaveCount(0);
  await sectionPair.selectOption(id(1));
  await expect(entryAction(dialog, id(21))).toHaveValue('remove');
  await entryAction(dialog, id(21)).selectOption('keep');
  await expect(dialog.getByTestId('restore-group-sections-hidden')).toContainText(
    'Recent Work: section hidden, paired with Work, 1 entry removed'
  );
  await expect(dialog.getByTestId(`restore-group-order-${id(1)}`).locator('li')).toHaveText([
    'Acme · Engineer',
    'Gamma · Engineer (kept)'
  ]);
  await expect(dialog.getByTestId('restore-conflicts-left')).toHaveText('No conflicts to resolve');
  await proofShot(page, testInfo, 'desktop', 'merge-section-pair');

  await dialog.getByTestId('restore-confirm').click();
  await expect(dialog).toBeHidden();
  expect(bodies).toEqual([
    {
      current_revision_id: latest.id,
      mode: 'restore_and_merge',
      merge: {
        section_pairs: [{ restored_section_id: id(1), current_section_id: id(2) }],
        entry_pairs: [],
        conflict_resolutions: [],
        keep_current_entry_ids: [id(21)]
      }
    }
  ]);
  guards.assertClean();
});

test('restore and merge: choices that reproduce the latest profile say nothing changes', async ({
  page
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, guardOptions);
  await page.setViewportSize(restorePhone);
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'history-pass-0024');
  const acme = await addWorkEntry(page, baseURL, 'Acme', 'Engineer');
  const targetVersion = await newestVersion(page, baseURL);
  const edit = await page.request.put(`${baseURL}/api/v1/profile/entries/${acme.id}`, {
    headers: await memberHeaders(page),
    data: {
      expected_version: acme.version,
      data: { name: 'Acme', position: 'Lead', startDate: '2022-03' }
    }
  });
  expect(edit.status()).toBe(200);
  const newer = await addWorkEntry(page, baseURL, 'NewCo', 'Founder');

  await page.goto(`${baseURL}/profile`);
  const { dialog } = await openRestoreFor(page, targetVersion);
  await dialog.getByTestId('restore-mode-merge').check();
  await conflictFor(dialog, acme.id).getByText('Use current version').click();
  await entryAction(dialog, newer.id).selectOption('keep');
  await expect(dialog.getByTestId('restore-noop')).toHaveText(
    `With these choices, restoring and merging v${targetVersion} makes no changes. Your profile would stay as it is.`
  );
  await expect(dialog.getByTestId('restore-confirm')).toHaveCount(0);
  await expect(dialog.getByTestId('restore-cancel')).toHaveText('Close');
  // Changing a choice makes it a restore again.
  await conflictFor(dialog, acme.id).getByText('Use older version').click();
  await expect(dialog.getByTestId('restore-confirm')).toBeEnabled();
  guards.assertClean();
});
