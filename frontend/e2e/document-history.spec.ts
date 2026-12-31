import { type Page } from '@playwright/test';
import { expect, test } from './fixtures.ts';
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

// Another tab signs in or out: the same cookie jar, and this page is told nothing.
async function signInElsewhere(page: Page, username: string, password: string) {
  const response = await page.request.post(`${getBaseURL()}/api/v1/auth/login`, {
    data: { username, password }
  });
  expect(response.status()).toBe(200);
}

// Answers the reload a refusal starts with nothing, so the emptied page stays up to be looked at.
// Holding the request would not do: evaluating in a page waits for its pending navigation.
async function stopReload(page: Page) {
  const documents = (url: URL) => url.pathname.startsWith('/documents');
  let stopped = 0;
  page.on('requestfailed', (request) => {
    if (request.resourceType() === 'document' && documents(new URL(request.url()))) stopped++;
  });
  await page.route(documents, (route) => {
    if (route.request().resourceType() !== 'document') return route.fallback();
    return route.fulfill({ status: 204 });
  });
  // Then does what the stopped reload would have done. The browser reports the empty answer as a
  // failed navigation, and one started before that report would be aborted by it.
  return async () => {
    await expect.poll(() => stopped).toBe(1);
    await page.unroute(documents);
    await page.reload();
  };
}

async function expectNothingLeft(page: Page, secrets: string[]) {
  await expect
    .poll(() =>
      page.evaluate((hidden) => {
        const everything = document.title + document.body.innerHTML;
        return {
          title: document.title,
          headers: document.querySelectorAll('header').length,
          fields: document.querySelectorAll('input, textarea, select, dialog').length,
          shown: hidden.filter((secret) => everything.includes(secret))
        };
      }, secrets)
    )
    .toEqual({ title: 'Chitragupta', headers: 0, fields: 0, shown: [] });
}

const storedDrafts = (page: Page) =>
  page.evaluate(() =>
    Object.keys(localStorage)
      .filter((key) => key.startsWith('chitragupta.draft.'))
      .sort()
      .map((key) => {
        const record = JSON.parse(localStorage.getItem(key)!);
        return { key, title: record.metadata.title, pending: record.pending_request?.body.title };
      })
  );

for (const who of ['another account', 'an ended session']) {
  for (const from of ['compare', 'restore', 'export', 'save']) {
    test(`${who} at ${from} leaves nothing of the member behind`, async ({ page }) => {
      const title = `Gone ${from} ${who.split(' ')[1]} ${test.info().project.name}`;
      const id = await openTwoRevisions(page, title);
      // Restore is off while there are unsaved edits, so it is refused without an editor.
      if (from === 'restore') {
        await page.getByRole('link', { name: /^Revision 1\b/ }).click();
        await page.getByTestId('document-restore').click();
      } else {
        await page.getByRole('button', { name: 'Edit Resume' }).click();
        const editor = page.getByTestId('resume-editor');
        await editor.getByLabel('Title', { exact: true }).first().fill('Private title');
        await editor.locator('textarea[name=jd_text]').fill('Private job text');
        if (from !== 'save') await closeEditorDrawer(page);
      }
      const before = await storedDrafts(page);
      const reload = await stopReload(page);
      const asked = recordDialogs(page);

      if (who === 'another account') await signInElsewhere(page, adminUsername, adminPassword);
      else await page.context().clearCookies();
      if (from === 'compare') await page.getByTestId('document-compare-open').click();
      else if (from === 'restore') await page.getByTestId('document-restore-confirm').click();
      else if (from === 'export') await page.getByRole('button', { name: 'Download PDF' }).click();
      else await page.getByTestId('resume-editor').getByRole('button', { name: 'Save' }).click();

      await expectNothingLeft(page, [title, 'Private title', 'Private job text', 'Alex Morgan']);
      await reload();

      if (who === 'another account') {
        await expect(page.getByTestId('signed-in-user')).toHaveText(adminUsername);
        await expect(page.getByRole('main').getByText(title)).toHaveCount(0);
      } else {
        // The ordinary sign-in flow takes over.
        await expect(page).toHaveURL(`${getBaseURL()}/login`);
        await signIn(page, getBaseURL(), 'demo', process.env.E2E_SEED_PASSWORD!);
        await expect(page).toHaveURL(`${getBaseURL()}/profile`);
      }
      expect(asked).toEqual([]);
      // What was stored stays, under the same member's keys.
      const after = await storedDrafts(page);
      expect(after.map((draft) => draft.key)).toEqual(
        expect.arrayContaining(before.map((draft) => draft.key))
      );
      if (from !== 'restore') {
        expect(after.map((draft) => draft.title)).toContain('Private title');
      }
      if (from === 'save') {
        expect(after.map((draft) => draft.pending)).toContain('Private title');
      }
      await signInElsewhere(page, 'demo', process.env.E2E_SEED_PASSWORD!);
      expect((await read(page, id)).revisions).toHaveLength(2);
    });
  }

  test(`${who} at a new resume keeps its unanswered save for the member`, async ({ page }) => {
    await signIn(page, getBaseURL(), 'demo', process.env.E2E_SEED_PASSWORD!);
    await expect(page).toHaveURL(`${getBaseURL()}/profile`);
    await page.goto(`${getBaseURL()}/documents`);
    await page.getByRole('link', { name: 'New Resume' }).click();
    const editor = page.getByTestId('resume-editor');
    const title = `Private new ${who.split(' ')[1]} ${test.info().project.name}`;
    await editor.getByLabel('Title', { exact: true }).first().fill(title);
    const reload = await stopReload(page);

    if (who === 'another account') await signInElsewhere(page, adminUsername, adminPassword);
    else await page.context().clearCookies();
    await editor.getByRole('button', { name: 'Save', exact: true }).click();
    await expectNothingLeft(page, [title, 'Alex Morgan']);
    await reload();
    await expect(page.getByTestId('signed-in-user')).toHaveCount(who === 'another account' ? 1 : 0);
    await expect(page.getByTestId('resume-editor').locator(`input[value="${title}"]`)).toHaveCount(
      0
    );
    expect((await storedDrafts(page)).map((draft) => draft.pending)).toContain(title);

    await signInElsewhere(page, 'demo', process.env.E2E_SEED_PASSWORD!);
    await page.goto(`${getBaseURL()}/documents/new`);
    await expect(editor.getByTestId('save-notice')).toContainText(
      'An earlier save was not confirmed'
    );
    await expect(editor.getByLabel('Title', { exact: true }).first()).toHaveValue(title);
    await editor.getByRole('button', { name: 'Discard', exact: true }).click();
  });
}

test('an export answered after a refusal redeems nothing', async ({ page }) => {
  await openTwoRevisions(page, `Late export ${test.info().project.name}`);
  let answer = () => {};
  const held = new Promise<void>((resolve) => (answer = resolve));
  let answered = () => {};
  const handled = new Promise<void>((resolve) => (answered = resolve));
  await page.route('**/api/v1/documents/*/export', async (route) => {
    await held;
    // WebKit on Linux cancels the request when the reload starts, leaving nothing to answer.
    await route.fulfill({ json: { download_url: '/dl/e2e-fictional' } }).catch(() => {});
    answered();
  });
  await page.route('**/api/v1/documents/*?version=1', (route) => route.fulfill(memberRefusal));
  const redeemed: string[] = [];
  page.on('request', (request) => {
    if (request.url().includes('/dl/')) redeemed.push(request.url());
  });
  await page.getByRole('button', { name: 'Download PDF' }).click();
  const reload = await stopReload(page);
  await page.getByTestId('document-compare-open').click();
  await expectNothingLeft(page, ['Late export']);

  answer();
  await handled;
  // Long enough for the page to have acted on the answer.
  await page.evaluate(() => new Promise((resolve) => setTimeout(resolve, 500)));
  expect(redeemed).toEqual([]);
  await reload();
  await expect(page.getByTestId('document-provenance')).toBeVisible();
});

for (const [status, who] of [
  [401, 'an ended session'],
  [409, 'another account']
] as const) {
  test(`an export refused (${status}) after another revision is shown still counts`, async ({
    page
  }) => {
    const title = `Stale export ${status} ${test.info().project.name}`;
    await openTwoRevisions(page, title);
    let answer = () => {};
    const held = new Promise<void>((resolve) => (answer = resolve));
    await page.route('**/api/v1/documents/*/export', async (route) => {
      await held;
      await route.fulfill(
        status === 409 ? memberRefusal : { status, json: { code: 'unauthorized', message: 'no' } }
      );
    });
    await page.getByRole('button', { name: 'Download PDF' }).click();
    await page.getByRole('link', { name: /^Revision 1\b/ }).click();
    await expect(page.getByTestId('document-restore')).toBeVisible();
    const reload = await stopReload(page);

    if (status === 409) await signInElsewhere(page, adminUsername, adminPassword);
    else await page.context().clearCookies();
    answer();

    await expectNothingLeft(page, [title, 'Alex Morgan']);
    await reload();
    if (who === 'another account') {
      await expect(page.getByTestId('signed-in-user')).toHaveText(adminUsername);
    } else {
      await expect(page).toHaveURL(`${getBaseURL()}/login`);
    }
  });
}

for (const [status, who] of [
  [401, 'an ended session'],
  [409, 'another account']
] as const) {
  test(`a restore refused (${status}) after its dialog is left still counts`, async ({ page }) => {
    const title = `Left restore ${status} ${test.info().project.name}`;
    await openTwoRevisions(page, title);
    // In-app navigations from here, so that history can leave the dialog without a page load.
    await page.getByRole('link', { name: 'Back to Documents' }).click();
    await page.getByRole('link', { name: `${title} final` }).click();
    await page.getByRole('link', { name: /^Revision 1\b/ }).click();

    let answer = () => {};
    const held = new Promise<void>((resolve) => (answer = resolve));
    let caught = () => {};
    const intercepted = new Promise<void>((resolve) => (caught = resolve));
    await page.route(restoreRoute, async (route) => {
      caught();
      await held;
      await route.fulfill(
        status === 409 ? memberRefusal : { status, json: { code: 'unauthorized', message: 'no' } }
      );
    });

    await page.getByTestId('document-restore').click();
    await page.getByTestId('document-restore-confirm').click();
    await intercepted;
    // The dialog is modal, so its links cannot be clicked.
    await page.evaluate(() => history.go(-2));
    await expect(page.getByRole('heading', { name: 'Documents', level: 1 })).toBeVisible();
    await expect(page.getByTestId('document-restore-dialog')).toHaveCount(0);
    const reload = await stopReload(page);

    if (status === 409) await signInElsewhere(page, adminUsername, adminPassword);
    else await page.context().clearCookies();
    answer();

    await expectNothingLeft(page, [title, 'Alex Morgan']);
    await reload();
    if (who === 'another account') {
      await expect(page.getByTestId('signed-in-user')).toHaveText(adminUsername);
      await expect(page.getByRole('main').getByText(title)).toHaveCount(0);
    } else {
      await expect(page).toHaveURL(`${getBaseURL()}/login`);
    }
  });
}

test('two comparison reads refused together reload once', async ({ page }) => {
  const title = `Both reads ${test.info().project.name}`;
  const id = await openTwoRevisions(page, title);
  // A third revision, so that neither compared side need be the one already on the page.
  await append(page, id, `${title} third`);
  await page.reload();

  const held: (() => Promise<void>)[] = [];
  await page.route('**/api/v1/documents/*?version=*', (route) => {
    held.push(() => route.fulfill(memberRefusal));
  });
  await page.getByTestId('document-compare-open').click();
  await expect.poll(() => held.length).toBe(1);
  await page.getByTestId('document-compare').getByLabel('Newer').selectOption('1');
  await expect.poll(() => held.length).toBe(3);
  const reload = await stopReload(page);

  // The first held read belongs to the replaced comparison; the other two were sent together.
  const [, first, second] = held;
  await first();
  await expectNothingLeft(page, [title]);
  // WebKit on Linux cancels the request when the reload starts, leaving nothing to answer.
  await second().catch(() => {});
  // Long enough for a second reload to have started, which would fail the count in `reload`.
  await page.evaluate(() => new Promise((resolve) => setTimeout(resolve, 500)));
  await reload();
});

for (const move of ['closing', 'changing']) {
  test(`a refusal that arrives after ${move} the comparison still counts`, async ({ page }) => {
    await openTwoRevisions(page, `Late ${move} ${test.info().project.name}`);
    let answer = () => {};
    const held = new Promise<void>((resolve) => (answer = resolve));
    await page.route('**/api/v1/documents/*?version=1', async (route) => {
      await held;
      await route.fulfill(memberRefusal);
    });
    await page.getByTestId('document-compare-open').click();
    const drawer = page.getByTestId('document-compare');
    if (move === 'closing') await drawer.getByRole('button', { name: 'Close' }).click();
    else await drawer.getByLabel('Older').selectOption('2');
    const reload = await stopReload(page);
    answer();
    await expectNothingLeft(page, [`Late ${move}`]);
    await reload();
  });
}
