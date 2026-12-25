import { expect, test, type Page } from '@playwright/test';
import {
  attachBrowserGuards,
  getBaseURL,
  memberHeaders,
  signIn,
  waitForTransitions
} from './helpers.ts';
import type { SeededResume } from './seed-resume.ts';

// A refused or dropped request is logged by the browser; the tests below cause them.
// Signing in reads the session first, which answers 401.
const signedOutProbe = /status of 401/;
const expectedErrors = [signedOutProbe, /status of 409/, /ERR_FAILED/, /server|network|access/i];

const restoreRoute = '**/api/v1/documents/*/revisions/*/restore';

interface SavedView {
  document: { id: string; version: number; title: string };
  revisions: unknown[];
  revision: {
    content: {
      sections: { section_id: string; entries: { entry_id: string }[] }[];
    };
  };
}

async function read(page: Page, id: string, version?: number): Promise<SavedView> {
  const query = version ? `?version=${version}` : '';
  const response = await page.request.get(`${getBaseURL()}/api/v1/documents/${id}${query}`, {
    headers: await memberHeaders(page)
  });
  expect(response.status()).toBe(200);
  return (await response.json()) as SavedView;
}

const unchanged = (view: SavedView) => ({
  basics: { refresh_contact: false, refresh_introduction: false },
  sections: view.revision.content.sections.map((section) => ({
    section_id: section.section_id,
    refresh_title: false,
    entries: section.entries.map((entry) => ({ entry_id: entry.entry_id, refresh: false }))
  }))
});

async function append(page: Page, id: string, title: string, dropLastSection = false) {
  const view = await read(page, id);
  const content = unchanged(view);
  if (dropLastSection) content.sections.pop();
  const response = await page.request.post(`${getBaseURL()}/api/v1/documents/${id}/revisions`, {
    headers: await memberHeaders(page),
    data: {
      request_key: `e2e-${Date.now()}-${Math.random()}`,
      base_version: view.document.version,
      expected_version: view.document.version,
      title,
      content
    }
  });
  expect(response.status()).toBe(200);
}

// Saves are permanent, so each test works on its own two-revision copy of the seeded resume.
async function openTwoRevisions(page: Page, title: string): Promise<string> {
  const password = process.env.E2E_SEED_PASSWORD;
  if (!password) throw new Error('Missing seeded test credential');
  const baseURL = getBaseURL();
  const seeded = JSON.parse(process.env.E2E_RESUME!) as SeededResume;

  await signIn(page, baseURL, 'demo', password);
  await expect(page).toHaveURL(`${baseURL}/profile`);
  const source = await read(page, seeded.id);
  const response = await page.request.post(`${baseURL}/api/v1/documents/${seeded.id}/copy`, {
    headers: await memberHeaders(page),
    data: {
      request_key: `e2e-${Date.now()}-${Math.random()}`,
      base_version: source.document.version,
      title: `${title} draft`,
      content: unchanged(source)
    }
  });
  expect(response.status()).toBe(201);
  const { document } = (await response.json()) as SavedView;
  await append(page, document.id, `${title} final`, true);

  await page.goto(`${baseURL}/documents/${document.id}`);
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(`${title} final`);
  return document.id;
}

async function expectHitArea(page: Page, testId: string) {
  const box = await page.getByTestId(testId).boundingBox();
  expect(box!.height).toBeGreaterThanOrEqual(44);
  expect(box!.width).toBeGreaterThanOrEqual(44);
}

for (const viewport of [
  { name: 'desktop', width: 1280, height: 800 },
  { name: 'mobile', width: 390, height: 844 }
]) {
  test(`member compares two revisions and restores the older one (${viewport.name})`, async ({
    page
  }) => {
    await page.setViewportSize(viewport);
    const guards = await attachBrowserGuards(page, getBaseURL(), {
      allowedConsoleErrors: [signedOutProbe]
    });
    const title = `Restore ${viewport.name} ${test.info().project.name}`;
    const id = await openTwoRevisions(page, title);

    await expectHitArea(page, 'document-compare-open');
    await page.getByTestId('document-compare-open').click();
    const drawer = page.getByTestId('document-compare');
    await expect(drawer.getByLabel('Older')).toHaveValue('1');
    await expect(drawer.getByLabel('Newer')).toHaveValue('2');
    await expect(drawer.getByLabel('Older')).toHaveCSS('font-size', '16px');
    const details = drawer.getByTestId('compare-group').first();
    await expect(details).toContainText('Changed');
    await expect(details.locator('del').first()).toContainText('draft');
    await expect(details.locator('ins').first()).toContainText('final');
    await expect(drawer.locator('[data-kind="removed"]').first()).toContainText('Removed');
    // Picking the newer revision on the Older side keeps the lower one labelled Older.
    await drawer.getByLabel('Older').selectOption('2');
    await expect(drawer).toContainText('Pick two different revisions');
    await drawer.getByLabel('Older').selectOption('1');
    await expect(drawer.getByTestId('compare-result')).toBeVisible();

    await waitForTransitions(drawer);
    await expectHitArea(page, 'document-compare-restore');
    await page.getByTestId('document-compare-restore').click();
    const dialog = page.getByTestId('document-restore-dialog');
    await expect(dialog).toContainText('job description stays');
    await expect(dialog.getByRole('button', { name: 'Cancel' })).toBeFocused();
    await waitForTransitions(dialog);
    await expectHitArea(page, 'document-restore-confirm');
    await page.getByTestId('document-restore-confirm').click();

    await expect(dialog).toHaveCount(0);
    await expect(drawer).toBeHidden();
    await expect(page.getByRole('heading', { level: 1 })).toHaveText(`${title} draft`);
    await expect(page.getByTestId('document-restored')).toHaveText('Restored v1 as revision 3.');
    await expect(page.getByTestId('document-provenance')).toContainText('Revision 3');
    expect((await read(page, id)).revisions).toHaveLength(3);

    const overflow = await page.evaluate(
      () => document.documentElement.scrollWidth - document.documentElement.clientWidth
    );
    expect(overflow).toBeLessThanOrEqual(0);
    guards.assertClean();
  });
}

test('a restore from a version address lands on the new head', async ({ page }) => {
  const id = await openTwoRevisions(page, `Address ${test.info().project.name}`);
  await page.getByRole('link', { name: /^Revision 1\b/ }).click();
  await page.getByTestId('document-restore').click();
  await page.getByTestId('document-restore-confirm').click();
  await expect(page).toHaveURL(`${getBaseURL()}/documents/${id}`);
  await expect(page.getByTestId('document-provenance')).toContainText('Revision 3');
});

test('a stale restore warns, appends nothing, and can be confirmed again', async ({ page }) => {
  const guards = await attachBrowserGuards(page, getBaseURL(), {
    allowedConsoleErrors: expectedErrors
  });
  const id = await openTwoRevisions(page, `Stale ${test.info().project.name}`);
  await page.getByRole('link', { name: /^Revision 1\b/ }).click();
  await page.getByTestId('document-restore').click();
  await append(page, id, 'Saved somewhere else');

  await page.getByTestId('document-restore-confirm').click();
  await expect(page.getByTestId('document-restore-stale')).toContainText('Revision 3');
  expect((await read(page, id)).revisions).toHaveLength(3);

  await page.getByTestId('document-restore-confirm').click();
  await expect(page.getByTestId('document-restored')).toHaveText('Restored v1 as revision 4.');
  guards.assertClean();
});

test('retrying a lost reply replays the same restore', async ({ page }) => {
  const guards = await attachBrowserGuards(page, getBaseURL(), {
    allowedConsoleErrors: expectedErrors
  });
  const id = await openTwoRevisions(page, `Lost ${test.info().project.name}`);
  const sent: string[] = [];
  await page.route(restoreRoute, async (route) => {
    sent.push(route.request().postData()!);
    if (sent.length > 1) return route.continue();
    // The server applies it; only the answer is lost.
    await route.fetch();
    await route.abort();
  });

  await page.getByRole('link', { name: /^Revision 1\b/ }).click();
  await page.getByTestId('document-restore').click();
  await page.getByTestId('document-restore-confirm').click();
  await expect(page.getByTestId('document-restore-error')).toContainText(
    'may already have applied'
  );
  await page.getByRole('button', { name: 'Retry' }).click();

  await expect(page.getByTestId('document-restored')).toHaveText('Restored v1 as revision 3.');
  expect(sent[1]).toBe(sent[0]);
  expect((await read(page, id)).revisions).toHaveLength(3);
  guards.assertClean();
});

test('an unknown content format shows an error instead of a comparison', async ({ page }) => {
  await openTwoRevisions(page, `Format ${test.info().project.name}`);
  await page.route('**/api/v1/documents/*?version=1', async (route) => {
    const response = await route.fetch();
    const body = await response.json();
    body.revision.content_schema_version = 2;
    body.revision.content.content_schema_version = 2;
    await route.fulfill({ response, json: body });
  });

  await page.getByTestId('document-compare-open').click();
  await expect(page.getByTestId('document-compare-unsupported')).toBeVisible();
  await expect(page.getByTestId('compare-result')).toHaveCount(0);
  await expect(page.getByTestId('document-compare-restore')).toHaveCount(0);
});

test('a refused account check during compare shows the account notice', async ({ page }) => {
  await openTwoRevisions(page, `Member ${test.info().project.name}`);
  await page.route('**/api/v1/documents/*?version=1', (route) =>
    route.fulfill({
      status: 409,
      json: { code: 'conflict', message: 'no', details: [{ field: 'member', message: 'no' }] }
    })
  );
  await page.getByTestId('document-compare-open').click();
  await expect(page.getByTestId('document-compare-member')).toBeVisible();
  await expect(page.getByTestId('compare-result')).toHaveCount(0);
});

test('unsaved edits block restore and survive navigation', async ({ page }) => {
  const id = await openTwoRevisions(page, `Edits ${test.info().project.name}`);
  const url = `${getBaseURL()}/documents/${id}`;
  await page.getByRole('button', { name: 'Edit Resume' }).click();
  const title = page.getByTestId('resume-editor').getByLabel('Title', { exact: true }).first();
  await title.fill('Unsaved title');
  await page.getByRole('button', { name: 'Close', exact: true }).click();

  await expect(page.getByTestId('document-restore-blocked')).toBeVisible();
  await page.getByRole('link', { name: /^Revision 1\b/ }).click();
  await expect(page).toHaveURL(`${url}?version=1`);
  await expect(page.getByTestId('document-restore')).toHaveCount(0);
  await page.getByTestId('document-compare-open').click();
  await expect(page.getByTestId('compare-result')).toBeVisible();
  await expect(page.getByTestId('document-compare-restore')).toHaveCount(0);
  await page.getByTestId('document-compare').getByRole('button', { name: 'Close' }).click();

  page.once('dialog', (dialog) => void dialog.dismiss());
  await page.getByRole('link', { name: 'Back to Documents' }).click();
  await page.getByRole('button', { name: 'Continue Editing' }).click();
  await expect(title).toHaveValue('Unsaved title');

  // Open with edits, leaving asks too; accepting it leaves.
  page.once('dialog', (dialog) => void dialog.accept());
  await page.getByRole('link', { name: 'Back to Documents' }).click();
  await expect(page).toHaveURL(`${getBaseURL()}/documents`);
});

test('an untouched editor leaves without asking', async ({ page }) => {
  await openTwoRevisions(page, `Clean ${test.info().project.name}`);
  let asked = false;
  page.on('dialog', (dialog) => {
    asked = true;
    void dialog.accept();
  });
  await page.getByRole('button', { name: 'Edit Resume' }).click();
  await page.getByRole('link', { name: 'Back to Documents' }).click();
  await expect(page).toHaveURL(`${getBaseURL()}/documents`);
  expect(asked).toBe(false);
});

test('a refused account check during restore drops the comparison behind it', async ({ page }) => {
  await openTwoRevisions(page, `Refused ${test.info().project.name}`);
  await page.route(restoreRoute, (route) =>
    route.fulfill({
      status: 409,
      json: { code: 'conflict', message: 'no', details: [{ field: 'member', message: 'no' }] }
    })
  );
  await page.getByTestId('document-compare-open').click();
  await page.getByTestId('document-compare-restore').click();
  await page.getByTestId('document-restore-confirm').click();
  await expect(page.getByTestId('document-restore-member')).toBeVisible();
  await expect(page.getByTestId('compare-result')).toHaveCount(0);
  await expect(page.getByTestId('document-compare-member')).toBeAttached();
});

test('signing out with unsaved edits asks once and leaves', async ({ page }) => {
  await openTwoRevisions(page, `Sign out ${test.info().project.name}`);
  const nativeDialogs: string[] = [];
  page.on('dialog', (dialog) => {
    nativeDialogs.push(dialog.message());
    void dialog.dismiss();
  });
  await page.getByRole('button', { name: 'Edit Resume' }).click();
  await page
    .getByTestId('resume-editor')
    .getByLabel('Title', { exact: true })
    .first()
    .fill('Typed');
  await page.getByTestId('user-menu-button').click();
  await page.getByRole('menuitem', { name: 'Sign Out' }).click();
  // The app's own draft warning, not the leave prompt.
  await page.getByRole('button', { name: 'Sign Out and Delete Drafts' }).click();
  await expect(page).toHaveURL(`${getBaseURL()}/login`);
  expect(nativeDialogs).toEqual([]);
});
