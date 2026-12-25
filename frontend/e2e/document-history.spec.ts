import { expect, test, type Page } from '@playwright/test';
import { readFile } from 'node:fs/promises';
import {
  adminPassword,
  adminUsername,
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

const memberRefusal = {
  status: 409,
  json: { code: 'conflict', message: 'no', details: [{ field: 'member', message: 'no' }] }
};
const signedOut = { status: 401, json: { code: 'unauthorized', message: 'no' } };

for (const refused of [
  { name: 'another account', reply: memberRefusal, notice: 'Account not confirmed' },
  { name: 'an ended session', reply: signedOut, notice: 'Signed out' }
]) {
  for (const from of ['compare', 'restore']) {
    test(`${refused.name} at ${from} takes the resume off the screen`, async ({ page }) => {
      const title = `Refused ${from} ${refused.reply.status} ${test.info().project.name}`;
      await openTwoRevisions(page, title);
      if (from === 'compare') {
        await page.route('**/api/v1/documents/*?version=1', (route) =>
          route.fulfill(refused.reply)
        );
        await page.getByTestId('document-compare-open').click();
      } else {
        await page.route(restoreRoute, (route) => route.fulfill(refused.reply));
        await page.getByTestId('document-compare-open').click();
        await page.getByTestId('document-compare-restore').click();
        await page.getByTestId('document-restore-confirm').click();
      }

      await expect(page.getByTestId('document-refused')).toContainText(refused.notice);
      await expect(page.getByRole('dialog')).toHaveCount(0);
      await expect(page.getByRole('link', { name: /^Revision 1\b/ })).toHaveCount(0);
      await expect(page.getByTestId('document-provenance')).toHaveCount(0);
      await expect(page.getByText(`${title} final`)).toHaveCount(0);
    });
  }
}

test('closing an unanswered restore cannot make it run twice', async ({ page }) => {
  const id = await openTwoRevisions(page, `Reopen ${test.info().project.name}`);
  const sent: string[] = [];
  await page.route(restoreRoute, async (route) => {
    sent.push(route.request().postData()!);
    if (sent.length > 1) return route.continue();
    await route.fetch();
    await route.abort();
  });
  await page.getByRole('link', { name: /^Revision 1\b/ }).click();
  await page.getByTestId('document-restore').click();
  await page.getByTestId('document-restore-confirm').click();
  await expect(page.getByTestId('document-restore-error')).toBeVisible();

  // The page cannot be read again either, so it is rebuilt from scratch afterwards.
  await page.route('**/api/v1/documents/*?version=1', (route) => route.abort());
  await page.getByRole('button', { name: 'Cancel' }).click();
  await expect(page.getByRole('button', { name: 'Try Again' })).toBeVisible();
  await page.unroute('**/api/v1/documents/*?version=1');
  await page.getByRole('button', { name: 'Try Again' }).click();

  await page.getByTestId('document-restore').click();
  await expect(page.getByTestId('document-restore-error')).toContainText(
    'may already have applied'
  );
  await page.getByTestId('document-restore-confirm').click();
  await expect(page.getByTestId('document-restored')).toHaveText('Restored v1 as revision 3.');
  expect(sent[1]).toBe(sent[0]);
  expect((await read(page, id)).revisions).toHaveLength(3);
});

// Draft writes are refused, so the edits exist in this page alone.
async function typeWithoutAutosave(page: Page, title: string) {
  await page.addInitScript(() => {
    const write = Storage.prototype.setItem;
    Storage.prototype.setItem = function (key: string, value: string) {
      if (key.startsWith('chitragupta.draft.'))
        throw new DOMException('full', 'QuotaExceededError');
      write.call(this, key, value);
    };
  });
  const id = await openTwoRevisions(page, title);
  await typeEdit(page);
  return id;
}

async function typeEdit(page: Page) {
  await page.getByRole('button', { name: 'Edit Resume' }).click();
  const field = page.getByTestId('resume-editor').getByLabel('Title', { exact: true }).first();
  await field.fill('Only in memory');
}

async function closeEditorDrawer(page: Page) {
  await page.getByRole('button', { name: 'Close', exact: true }).click();
}

function recordDialogs(page: Page): string[] {
  const asked: string[] = [];
  page.on('dialog', (dialog) => {
    asked.push(dialog.message());
    void dialog.dismiss();
  });
  return asked;
}

test('an ended session asks before unstored edits are lost', async ({ page }) => {
  const id = await typeWithoutAutosave(page, `Expired ${test.info().project.name}`);
  await closeEditorDrawer(page);
  const asked = recordDialogs(page);
  await page.context().clearCookies();
  await page.getByRole('link', { name: /^Revision 1\b/ }).click();

  await expect
    .poll(() => asked)
    .toEqual(['Your edits are only in this tab and are lost if your session has ended. Continue?']);
  await expect(page).toHaveURL(new RegExp(`/documents/${id}`));
  await page.getByRole('button', { name: 'Continue Editing' }).click();
  await expect(
    page.getByTestId('resume-editor').getByLabel('Title', { exact: true }).first()
  ).toHaveValue('Only in memory');
});

test('an account switch asks before unstored edits are lost', async ({ page }) => {
  await typeWithoutAutosave(page, `Switched ${test.info().project.name}`);
  await page.route('**/api/v1/documents/*/revisions', (route) => route.fulfill(memberRefusal));
  await page.getByTestId('resume-editor').getByRole('button', { name: 'Save' }).click();
  await expect(page.getByTestId('document-refused')).toBeVisible();
  const asked = recordDialogs(page);
  await page.getByRole('link', { name: 'Back to Documents' }).click();
  await expect.poll(() => asked).toHaveLength(1);
  await expect(page).toHaveURL(/\/documents\/[^/]+$/);
});

test('the required password change does not ask about stored edits', async ({ page }) => {
  await openTwoRevisions(page, `Gate ${test.info().project.name}`);
  await typeEdit(page);
  await closeEditorDrawer(page);
  await page.route('**/api/v1/documents/*/export', (route) =>
    route.fulfill({
      status: 403,
      json: {
        code: 'forbidden',
        message: 'no',
        details: [{ field: 'must_change_password', message: 'no' }]
      }
    })
  );
  const asked = recordDialogs(page);
  const left = page.waitForRequest((request) => request.url().endsWith('/api/v1/auth/me'));
  await page.getByRole('button', { name: 'Download PDF' }).click();
  await left;
  await expect(page.getByTestId('document-provenance')).toHaveCount(0);
  expect(asked).toEqual([]);
});

// The real export: the server sends the file inline, so only the page can make it a download.
test('a PDF export with unsaved edits downloads and keeps the page', async ({ page }) => {
  const id = await openTwoRevisions(page, `Export ${test.info().project.name}`);
  await typeEdit(page);
  await closeEditorDrawer(page);
  const asked = recordDialogs(page);
  const download = page.waitForEvent('download');
  await page.getByRole('button', { name: 'Download PDF' }).click();
  const file = await download;
  expect(file.suggestedFilename()).toMatch(/\.pdf$/);
  expect((await readFile(await file.path())).subarray(0, 5).toString()).toBe('%PDF-');
  expect(asked).toEqual([]);
  await expect(page).toHaveURL(`${getBaseURL()}/documents/${id}`);
  await expect(page.getByRole('button', { name: 'Continue Editing' })).toBeVisible();
});

// A reply held back until the test has moved on to something else.
async function holdRevision(page: Page, reply: { status: number; json: object }) {
  let release = () => {};
  const held = new Promise<void>((resolve) => (release = resolve));
  await page.route('**/api/v1/documents/*?version=1', async (route) => {
    await held;
    await route.fulfill(reply);
  });
  return () => release();
}

for (const move of ['closing', 'changing']) {
  test(`a refusal that arrives after ${move} the comparison still counts`, async ({ page }) => {
    await openTwoRevisions(page, `Late ${move} ${test.info().project.name}`);
    const release = await holdRevision(page, memberRefusal);
    await page.getByTestId('document-compare-open').click();
    const drawer = page.getByTestId('document-compare');
    if (move === 'closing') await drawer.getByRole('button', { name: 'Close' }).click();
    else await drawer.getByLabel('Older').selectOption('2');
    release();

    await expect(page.getByTestId('document-refused')).toBeVisible();
    await expect(page.getByRole('link', { name: /^Revision 1\b/ })).toHaveCount(0);
    await expect(page).toHaveTitle('Document · Chitragupta');
  });
}

for (const refused of [
  { name: 'another account', reply: memberRefusal },
  { name: 'an ended session', reply: signedOut }
]) {
  test(`${refused.name} at compare keeps unstored edits reachable`, async ({ page }) => {
    await typeWithoutAutosave(page, `Kept ${refused.reply.status} ${test.info().project.name}`);
    await closeEditorDrawer(page);
    await page.route('**/api/v1/documents/*?version=1', (route) => route.fulfill(refused.reply));
    await page.getByTestId('document-compare-open').click();
    await expect(page.getByTestId('document-refused')).toBeVisible();

    const asked = recordDialogs(page);
    await page.getByRole('button', { name: 'Reload' }).click();
    await expect.poll(() => asked).toHaveLength(1);
    // Only the server naming the same member brings them back; here nobody else ever signed in.
    await page.getByRole('button', { name: 'Check Account' }).click();
    await page.getByRole('button', { name: 'Continue Editing' }).click();
    await expect(
      page.getByTestId('resume-editor').getByLabel('Title', { exact: true }).first()
    ).toHaveValue('Only in memory');
  });
}

test('a refused page reloads without asking when the edits are stored', async ({ page }) => {
  await openTwoRevisions(page, `Stored ${test.info().project.name}`);
  await typeEdit(page);
  await closeEditorDrawer(page);
  await page.route('**/api/v1/documents/*?version=1', (route) => route.fulfill(memberRefusal));
  await page.getByTestId('document-compare-open').click();
  await expect(page.getByTestId('document-refused')).toBeVisible();

  const asked = recordDialogs(page);
  await expect(page.getByRole('button', { name: 'Continue Editing' })).toHaveCount(0);
  await page.getByRole('button', { name: 'Reload' }).click();
  await expect(page.getByTestId('document-provenance')).toBeVisible();
  expect(asked).toEqual([]);
});

// Another tab signs in or out: the same cookie jar, and this page is told nothing.
async function signInElsewhere(page: Page, username: string, password: string) {
  const response = await page.request.post(`${getBaseURL()}/api/v1/auth/login`, {
    data: { username, password }
  });
  expect(response.status()).toBe(200);
}

const refusals = [
  { from: 'compare', who: 'another account' },
  { from: 'save', who: 'another account' },
  { from: 'export', who: 'another account' },
  { from: 'compare', who: 'an ended session' },
  { from: 'save', who: 'an ended session' },
  { from: 'export', who: 'an ended session' }
];

for (const { from, who } of refusals) {
  test(`${who} at ${from} hides everything until the member is back`, async ({ page }) => {
    const title = `Hidden ${from} ${who.split(' ')[1]} ${test.info().project.name}`;
    await openTwoRevisions(page, title);
    await page.getByRole('button', { name: 'Edit Resume' }).click();
    const editor = page.getByTestId('resume-editor');
    await editor.getByLabel('Title', { exact: true }).first().fill('Private title');
    await editor.locator('textarea[name=jd_text]').fill('Private job text');
    if (from !== 'save') await closeEditorDrawer(page);

    if (who === 'another account') await signInElsewhere(page, adminUsername, adminPassword);
    else await page.context().clearCookies();
    if (from === 'compare') await page.getByTestId('document-compare-open').click();
    else if (from === 'save') await editor.getByRole('button', { name: 'Save' }).click();
    else await page.getByRole('button', { name: 'Download PDF' }).click();

    const notice = page.getByTestId('document-refused');
    await expect(notice).toBeVisible();
    await expect(editor).toBeHidden();
    await expect(page.locator('textarea[name=jd_text]')).toBeHidden();
    await expect(page.getByRole('button', { name: /Editing|Edit Resume/ })).toHaveCount(0);
    await expect(page.getByTestId('document-provenance')).toHaveCount(0);
    await expect(page.getByRole('main').getByText(title)).toHaveCount(0);
    await expect(page).toHaveTitle('Document · Chitragupta');
    // Asking again changes nothing while the member is still away.
    await page.getByRole('button', { name: 'Check Account' }).click();
    await expect(notice).toContainText('is not signed in');
    await expect(editor).toBeHidden();

    await signInElsewhere(page, 'demo', process.env.E2E_SEED_PASSWORD!);
    await page.getByRole('button', { name: 'Check Account' }).click();
    await expect(notice).toHaveCount(0);
    if (from !== 'save') await page.getByRole('button', { name: 'Continue Editing' }).click();
    await expect(editor.getByLabel('Title', { exact: true }).first()).toHaveValue('Private title');
    await expect(editor.locator('textarea[name=jd_text]')).toHaveValue('Private job text');
    await expect(editor.getByText('could not be confirmed')).toHaveCount(0);
  });
}

test('another account sees nothing of a new resume until the member is back', async ({ page }) => {
  await signIn(page, getBaseURL(), 'demo', process.env.E2E_SEED_PASSWORD!);
  await expect(page).toHaveURL(`${getBaseURL()}/profile`);
  await page.goto(`${getBaseURL()}/documents`);
  await page.getByRole('link', { name: 'New Resume' }).click();
  const editor = page.getByTestId('resume-editor');
  await editor.getByLabel('Title', { exact: true }).first().fill('Private new title');

  await signInElsewhere(page, adminUsername, adminPassword);
  await editor.getByRole('button', { name: 'Save', exact: true }).click();
  const notice = page.getByTestId('document-refused');
  await expect(notice).toBeVisible();
  await expect(editor).toBeHidden();
  await expect(notice.getByRole('button', { name: 'Discard', exact: true })).toBeVisible();

  await signInElsewhere(page, 'demo', process.env.E2E_SEED_PASSWORD!);
  await page.getByRole('button', { name: 'Check Account' }).click();
  await expect(editor.getByLabel('Title', { exact: true }).first()).toHaveValue(
    'Private new title'
  );
  // The request is still unanswered, so it can still be discarded.
  await expect(
    editor.getByTestId('save-notice').getByRole('button', { name: 'Discard', exact: true })
  ).toBeVisible();
});
