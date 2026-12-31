import { type Locator, type Page } from '@playwright/test';
import { expect, test } from './fixtures.ts';
import { attachBrowserGuards, getBaseURL, memberHeaders, signIn } from './helpers.ts';
import type { SeededResume } from './seed-resume.ts';

// The signed-out check before sign in and a save against a newer revision are logged by the browser.
const expectedErrors = [/status of 401/, /status of 409/];

interface SavedView {
  document: { id: string; version: number; title: string };
  revision: {
    content: {
      document: { title: string };
      sections: { section_id: string; entries: { entry_id: string }[] }[];
    };
  };
}

interface SaveBody {
  base_version?: number;
  expected_version?: number;
  title: string;
  jd_text?: string;
}

const editorOf = (page: Page) => page.getByTestId('resume-editor');
// By name: a profile section can have a "Title" field of its own.
const titleOf = (page: Page) => editorOf(page).locator('input[name="title"]');
const picker = (page: Page) => page.getByTestId('draft-recovery');
const rows = (page: Page) => page.getByTestId('recovery-draft');
const dialog = (page: Page) => page.getByTestId('stale-compare');

const storedDrafts = (page: Page) =>
  page.evaluate(() =>
    Object.fromEntries(
      Object.entries(localStorage).filter(([key]) => key.startsWith('chitragupta.draft.'))
    )
  );
const draftCount = async (page: Page) => Object.keys(await storedDrafts(page)).length;

const guard = (page: Page) =>
  attachBrowserGuards(page, new URL(getBaseURL()).origin, {
    allowedConsoleErrors: expectedErrors
  });

async function expectHitArea(target: Locator) {
  const box = await target.boundingBox();
  expect(box!.width).toBeGreaterThanOrEqual(44);
  expect(box!.height).toBeGreaterThanOrEqual(44);
}

async function signInMember(page: Page) {
  const password = process.env.E2E_SEED_PASSWORD;
  if (!password) throw new Error('Missing seeded test credential');
  await signIn(page, getBaseURL(), 'demo', password);
  await expect(page).toHaveURL(`${getBaseURL()}/profile`);
}

async function read(page: Page, id: string): Promise<SavedView> {
  const response = await page.request.get(`${getBaseURL()}/api/v1/documents/${id}`, {
    headers: await memberHeaders(page)
  });
  expect(response.status()).toBe(200);
  return (await response.json()) as SavedView;
}

const carried = (view: SavedView) => ({
  basics: { refresh_contact: false, refresh_introduction: false },
  sections: view.revision.content.sections.map((section) => ({
    section_id: section.section_id,
    refresh_title: false,
    entries: section.entries.map((entry) => ({ entry_id: entry.entry_id, refresh: false }))
  }))
});

async function post(page: Page, path: string, data: unknown): Promise<SavedView> {
  const response = await page.request.post(`${getBaseURL()}/api/v1${path}`, {
    headers: await memberHeaders(page),
    data
  });
  expect(response.ok()).toBe(true);
  return (await response.json()) as SavedView;
}

const requestKey = () => `e2e-${Date.now()}-${Math.random()}`;

// Saves are permanent, so each test works on its own copy of the seeded resume.
async function ownResume(page: Page, title: string): Promise<string> {
  await signInMember(page);
  const seeded = JSON.parse(process.env.E2E_RESUME!) as SeededResume;
  const source = await read(page, seeded.id);
  const { document } = await post(page, `/documents/${seeded.id}/copy`, {
    request_key: requestKey(),
    base_version: source.document.version,
    title,
    content: carried(source)
  });
  await page.goto(`${getBaseURL()}/documents/${document.id}`);
  return document.id;
}

// What an agent or another tab does while the editor is open: appends the next revision.
async function saveElsewhere(page: Page, id: string, title: string, jdText?: string) {
  const head = await read(page, id);
  await post(page, `/documents/${id}/revisions`, {
    request_key: requestKey(),
    base_version: head.document.version,
    expected_version: head.document.version,
    title,
    jd_text: jdText,
    content: carried(head)
  });
}

// What another tab does to the one stored draft: a later write, with whatever else it changed.
const rewriteDraft = (page: Page, changes: object, metadata: object = {}) =>
  page.evaluate(
    ([changes, metadata]) => {
      const key = Object.keys(localStorage).find((k) => k.startsWith('chitragupta.draft.'))!;
      const record = JSON.parse(localStorage.getItem(key)!);
      localStorage.setItem(
        key,
        JSON.stringify({
          ...record,
          ...changes,
          metadata: { ...record.metadata, ...metadata },
          draft_generation: record.draft_generation + 1,
          updated_at: new Date(Date.parse(record.updated_at) + 1000).toISOString()
        })
      );
    },
    [changes, metadata]
  );

// Holds each matching request until its turn is released.
async function hold(page: Page, url: string, method = 'GET') {
  const held: (() => void)[] = [];
  await page.route(url, async (route) => {
    if (route.request().method() !== method) return route.fallback();
    await new Promise<void>((resolve) => held.push(resolve));
    await route.continue();
  });
  return held;
}

async function edit(page: Page, title: string) {
  await page.getByRole('button', { name: 'Edit Resume' }).click();
  await titleOf(page).fill(title);
}

function sentSaves(page: Page): SaveBody[] {
  const sent: SaveBody[] = [];
  page.on('request', (request) => {
    if (request.method() === 'POST' && request.url().endsWith('/revisions')) {
      sent.push(request.postDataJSON() as SaveBody);
    }
  });
  return sent;
}

for (const viewport of [
  { name: 'desktop', width: 1280, height: 800 },
  { name: 'mobile', width: 390, height: 844 }
]) {
  test(`two drafts are offered and Open forks one (${viewport.name})`, async ({
    page
  }, testInfo) => {
    await page.setViewportSize(viewport);
    const guards = await guard(page);
    const id = await ownResume(page, `Recover ${viewport.name} ${testInfo.project.name}`);

    await edit(page, 'First draft');
    await page.reload();
    await edit(page, 'Second draft');
    await page.reload();

    await expect(rows(page)).toHaveCount(2);
    await expect(picker(page)).toContainText('First draft');
    await expect(picker(page)).toContainText('Edit of v1');
    for (const button of await picker(page).getByRole('button').all()) await expectHitArea(button);
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)
    ).toBe(true);
    const originals = await storedDrafts(page);

    await page.getByRole('button', { name: 'Open First draft, Edit of v1' }).click();

    await expect(titleOf(page)).toHaveValue('First draft');
    const after = await storedDrafts(page);
    expect(Object.keys(after)).toHaveLength(3);
    for (const [key, value] of Object.entries(originals)) expect(after[key]).toBe(value);

    // Saving the fork finishes it and the draft it came from, and leaves the other.
    await editorOf(page).getByRole('button', { name: 'Save' }).click();
    await expect(page.getByTestId('save-status')).toHaveText('Saved as revision 2.');
    expect(await draftCount(page)).toBe(1);
    expect((await read(page, id)).document.title).toBe('First draft');
    guards.assertClean();
  });

  test(`a stale save is compared and saved over (${viewport.name})`, async ({ page }, testInfo) => {
    await page.setViewportSize(viewport);
    const guards = await guard(page);
    const name = `Stale ${viewport.name} ${testInfo.project.name}`;
    const id = await ownResume(page, name);
    await edit(page, 'My wording <b>kept plain</b>');
    await saveElsewhere(page, id, 'Agent wording');
    const sent = sentSaves(page);

    await editorOf(page).getByRole('button', { name: 'Save' }).click();

    await expect(dialog(page)).toBeVisible();
    await expect(dialog(page).getByRole('button', { name: 'Keep Editing' })).toBeFocused();
    await expect(dialog(page)).toContainText('Saved v2');
    await expect(dialog(page)).toContainText('Your draft (from v1)');
    await expect(dialog(page).getByTestId('compare-older').first()).toContainText('Agent wording');
    await expect(dialog(page).getByTestId('compare-newer').first()).toContainText(
      '<b>kept plain</b>'
    );
    await expect(dialog(page).locator('b')).toHaveCount(0);
    const saveMine = dialog(page).getByRole('button', { name: 'Save Mine as v3' });
    await expectHitArea(saveMine);
    await expectHitArea(dialog(page).getByRole('button', { name: 'Discard My Draft' }));
    await expectHitArea(dialog(page).getByRole('button', { name: 'Keep Editing' }));
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)
    ).toBe(true);

    // Keeping the draft saves nothing, and the comparison is one press away.
    await dialog(page).getByRole('button', { name: 'Keep Editing' }).click();
    await expect(dialog(page)).toHaveCount(0);
    await expect(titleOf(page)).toHaveValue('My wording <b>kept plain</b>');
    await page.getByTestId('save-notice').getByRole('button', { name: 'Compare' }).click();
    await saveMine.click();

    await expect(page.getByTestId('save-status')).toHaveText('Saved as revision 3.');
    expect(sent.at(-1)).toMatchObject({ base_version: 1, expected_version: 2 });
    expect(sent.at(-1)).not.toHaveProperty('jd_text');
    expect((await read(page, id)).document.version).toBe(3);
    expect(await draftCount(page)).toBe(0);
    guards.assertClean();
  });
}

test('a revision saved during the comparison is compared in turn', async ({ page }, testInfo) => {
  const guards = await guard(page);
  const id = await ownResume(page, `Again ${testInfo.project.name}`);
  await edit(page, 'Mine');
  await saveElsewhere(page, id, 'Second');
  await editorOf(page).getByRole('button', { name: 'Save' }).click();
  await expect(dialog(page)).toBeVisible();

  await saveElsewhere(page, id, 'Third');
  await dialog(page).getByRole('button', { name: 'Save Mine as v3' }).click();

  await expect(dialog(page).getByRole('button', { name: 'Save Mine as v4' })).toBeVisible();
  await expect(dialog(page)).toContainText('Third');
  expect((await read(page, id)).document.version).toBe(3);
  guards.assertClean();
});

test('a comparison read after the editor closed does not open', async ({ page }, testInfo) => {
  const guards = await guard(page);
  const id = await ownResume(page, `Closed ${testInfo.project.name}`);
  await edit(page, 'Mine');
  await saveElsewhere(page, id, 'Agent');
  let release = () => {};
  const held = new Promise<void>((resolve) => (release = resolve));
  await page.route(`**/api/v1/documents/${id}`, async (route) => {
    await held;
    await route.continue();
  });
  const reading = page.waitForRequest((r) => r.url().endsWith(`/documents/${id}`));

  await editorOf(page).getByRole('button', { name: 'Save' }).click();
  await reading;
  await editorOf(page).getByRole('button', { name: 'Close' }).click();
  const answered = page.waitForResponse((r) => r.url().endsWith(`/documents/${id}`));
  release();
  await answered;

  await expect(page.getByRole('button', { name: 'Continue Editing' })).toBeVisible();
  await expect(dialog(page)).toHaveCount(0);
  guards.assertClean();
});

test('New Resume resumes an unconfirmed create without also offering it', async ({
  page
}, testInfo) => {
  await signInMember(page);
  const name = `Unanswered ${testInfo.project.name}`;
  await page.route('**/api/v1/documents', (route) =>
    route.request().method() === 'POST' ? route.abort() : route.continue()
  );
  await page.goto(`${getBaseURL()}/documents/new`);
  await titleOf(page).fill(name);
  await editorOf(page).getByRole('button', { name: 'Save' }).click();
  await expect(page.getByTestId('save-notice')).toContainText('Save not confirmed');

  await page.reload();

  await expect(titleOf(page)).toHaveValue(name);
  await expect(page.getByTestId('save-notice')).toContainText('An earlier save was not confirmed');
  await expect(picker(page)).toHaveCount(0);
});

test('a job description edit outlives saving over a newer revision', async ({ page }, testInfo) => {
  const guards = await guard(page);
  const id = await ownResume(page, `Notes ${testInfo.project.name}`);
  await edit(page, 'Mine');
  const jd = editorOf(page).getByLabel('Job description');
  await jd.fill('My notes on the role');
  await saveElsewhere(page, id, 'Agent');
  await editorOf(page).getByRole('button', { name: 'Save' }).click();
  await expect(dialog(page)).toContainText('Your job description edit stays in the draft');

  await dialog(page).getByRole('button', { name: 'Save Mine as v3' }).click();

  await expect(page.getByTestId('save-status')).toHaveText(
    'Saved as revision 3. Your job description change is not saved yet.'
  );
  await expect(jd).toHaveValue('My notes on the role');
  await page.reload();
  await page.getByRole('button', { name: /^Open Mine, Edit of v3/ }).click();
  await expect(jd).toHaveValue('My notes on the role');
  const sent = sentSaves(page);
  await editorOf(page).getByRole('button', { name: 'Save' }).click();
  await expect(page.getByTestId('save-status')).toHaveText('Saved as revision 4.');
  expect(sent.at(-1)).toMatchObject({ expected_version: 3, jd_text: 'My notes on the role' });
  guards.assertClean();
});

test('a recovered draft of an older revision is compared, and Discard leaves the newer one', async ({
  page
}, testInfo) => {
  const guards = await guard(page);
  const id = await ownResume(page, `Discard ${testInfo.project.name}`);
  await edit(page, 'Typed before the agent');
  await saveElsewhere(page, id, 'Agent wording');
  await page.reload();

  await page.getByRole('button', { name: /^Open Typed before the agent/ }).click();
  await editorOf(page).getByRole('button', { name: 'Save' }).click();
  await expect(dialog(page)).toContainText('Your draft (from v1)');
  await dialog(page).getByRole('button', { name: 'Discard My Draft' }).click();
  // Nothing goes until the second press.
  expect(await draftCount(page)).toBe(2);
  await dialog(page).getByRole('button', { name: 'Discard Draft' }).click();

  await expect(editorOf(page)).toHaveCount(0);
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('Agent wording');
  await expect(picker(page)).toHaveCount(0);
  expect(await draftCount(page)).toBe(0);
  expect((await read(page, id)).document.version).toBe(2);
  guards.assertClean();
});

test('New Resume offers a stored draft, and Discard removes it', async ({ page }, testInfo) => {
  const guards = await guard(page);
  await signInMember(page);
  const name = `Unsent ${testInfo.project.name}`;
  await page.goto(`${getBaseURL()}/documents/new`);
  await titleOf(page).fill(name);
  await page.reload();

  await expect(rows(page)).toHaveCount(1);
  await expect(picker(page)).toContainText('New resume');
  await page.getByRole('button', { name: `Open ${name}, New resume` }).click();
  await expect(titleOf(page)).toHaveValue(name);
  await expect(picker(page)).toHaveCount(0);

  await page.reload();
  await expect(rows(page)).toHaveCount(2);
  page.on('dialog', (prompt) => void prompt.accept());
  await rows(page)
    .first()
    .getByRole('button', { name: /^Discard/ })
    .click();
  await rows(page)
    .first()
    .getByRole('button', { name: /^Discard/ })
    .click();
  await expect(picker(page)).toHaveCount(0);
  expect(await draftCount(page)).toBe(0);
  guards.assertClean();
});

test('a copy draft opened from New Resume goes to the resume it copies', async ({
  page
}, testInfo) => {
  const guards = await guard(page);
  const name = `Copied ${testInfo.project.name}`;
  const id = await ownResume(page, name);
  await page.getByTestId('copy-resume').click();
  await titleOf(page).fill(`${name} draft`);
  await page.goto(`${getBaseURL()}/documents/new`);

  await page.getByRole('button', { name: `Open ${name} draft, Copy of v1` }).click();

  await expect(page).toHaveURL(`${getBaseURL()}/documents/new?copyFrom=${id}&version=1`);
  await expect(titleOf(page)).toHaveValue(`${name} draft`);
  guards.assertClean();
});

for (const failure of ['QuotaExceededError', 'SecurityError']) {
  test(`blocked storage says autosave is off and Save still works (${failure})`, async ({
    page
  }, testInfo) => {
    const guards = await guard(page);
    const id = await ownResume(page, `Blocked ${failure} ${testInfo.project.name}`);
    await page.addInitScript((name) => {
      Storage.prototype.setItem = () => {
        throw new DOMException('blocked', name);
      };
    }, failure);
    await page.reload();

    await edit(page, 'Held in memory');
    await expect(page.getByTestId('autosave-off')).toContainText(
      'last only while this tab stays open'
    );
    await editorOf(page).getByRole('button', { name: 'Save' }).click();

    await expect(page.getByTestId('save-status')).toHaveText('Saved as revision 2.');
    expect((await read(page, id)).document.title).toBe('Held in memory');
    guards.assertClean();
  });
}

test('Discard keeps a draft another tab has written since it was listed', async ({
  page
}, testInfo) => {
  const guards = await guard(page);
  await ownResume(page, `Newer ${testInfo.project.name}`);
  await edit(page, 'Listed');
  await page.reload();
  await expect(rows(page)).toHaveCount(1);
  await rewriteDraft(page, {}, { title: 'Typed in another tab' });
  page.on('dialog', (prompt) => void prompt.accept());

  await page.getByRole('button', { name: 'Discard Listed, Edit of v1' }).click();

  await expect(picker(page)).toContainText('changed in another tab');
  await expect(picker(page)).toContainText('Typed in another tab');
  expect(await draftCount(page)).toBe(1);
  guards.assertClean();
});

test('a draft saved in another tab while it was being opened is not posted on the old base', async ({
  page
}, testInfo) => {
  const guards = await guard(page);
  const id = await ownResume(page, `Racing ${testInfo.project.name}`);
  await edit(page, 'Recovered');
  await saveElsewhere(page, id, 'Saved there');
  await page.reload();
  const held = await hold(page, `**/api/v1/documents/${id}?version=1`);

  await page.getByRole('button', { name: /^Open Recovered/ }).click();
  await expect.poll(() => held.length).toBe(1);
  // The original tab's save is answered: the record moves to the new revision.
  await rewriteDraft(page, { base_version: 2, expected_version: 2 });
  held[0]();

  await expect(picker(page)).toContainText('changed in another tab');
  await expect(picker(page)).toContainText('Edit of v2');
  await expect(editorOf(page)).toHaveCount(0);
  guards.assertClean();
});

test('a copy draft saved in another tab while it was being opened is not sent as a copy', async ({
  page
}, testInfo) => {
  const guards = await guard(page);
  const name = `Moved ${testInfo.project.name}`;
  const id = await ownResume(page, name);
  await page.getByTestId('copy-resume').click();
  await titleOf(page).fill(`${name} draft`);
  await page.goto(`${getBaseURL()}/documents/new`);
  const held = await hold(page, `**/api/v1/documents/${id}?version=1`);

  await page.getByRole('button', { name: `Open ${name} draft, Copy of v1` }).click();
  await expect.poll(() => held.length).toBe(1);
  await rewriteDraft(page, { operation: 'append', document_id: id, source_document_id: null });
  held[0]();

  await expect(page.getByTestId('save-notice')).toContainText('Draft not opened');
  await expect(titleOf(page)).not.toHaveValue(`${name} draft`);
  guards.assertClean();
});

test('an earlier comparison read does not reopen over Save Mine', async ({ page }, testInfo) => {
  const guards = await guard(page);
  const id = await ownResume(page, `Twice ${testInfo.project.name}`);
  await edit(page, 'Mine');
  await saveElsewhere(page, id, 'Agent');
  await editorOf(page).getByRole('button', { name: 'Save' }).click();
  await dialog(page).getByRole('button', { name: 'Keep Editing' }).click();
  const reads = await hold(page, `**/api/v1/documents/${id}`);
  const saves = await hold(page, `**/api/v1/documents/${id}/revisions`, 'POST');
  const compare = page.getByTestId('save-notice').getByRole('button', { name: 'Compare' });
  await compare.click();
  await compare.click();
  await expect.poll(() => reads.length).toBe(2);

  reads[1]();
  await dialog(page).getByRole('button', { name: 'Save Mine as v3' }).click();
  await expect.poll(() => saves.length).toBe(1);
  const late = page.waitForResponse((r) => r.url().endsWith(`/documents/${id}`));
  reads[0]();
  await (await late).finished();

  await expect(page.getByTestId('save-status')).toHaveText('Saving…');
  await expect(dialog(page)).toHaveCount(0);
  guards.assertClean();
});

test('a draft from before the opened job description keeps the newer one until asked', async ({
  page
}, testInfo) => {
  const guards = await guard(page);
  const id = await ownResume(page, `Older ${testInfo.project.name}`);
  await edit(page, 'Mine');
  await editorOf(page).getByLabel('Job description').fill('Typed back then');
  await page.reload();
  await rewriteDraft(page, { opened_jd_text: undefined });
  await saveElsewhere(page, id, 'Agent', 'From the agent');
  await page.reload();

  await page.getByRole('button', { name: /^Open Mine/ }).click();

  const jd = editorOf(page).getByLabel('Job description');
  await expect(jd).toHaveValue('From the agent');
  const kept = page.getByTestId('kept-jd');
  await expect(kept).toContainText('Typed back then');
  await editorOf(page).getByRole('button', { name: 'Save' }).click();
  await expect(dialog(page)).not.toContainText('Your job description edit');
  await dialog(page).getByRole('button', { name: 'Keep Editing' }).click();
  await kept.getByRole('button', { name: 'Use This Job Description' }).click();
  await expect(jd).toHaveValue('Typed back then');
  await expect(kept).toHaveCount(0);
  guards.assertClean();
});

for (const refusal of [
  { name: 'ended session', status: 401, body: { code: 'unauthorized', message: 'x' } },
  {
    name: 'member mismatch',
    status: 409,
    body: { code: 'conflict', message: 'x', details: [{ field: 'member', message: 'x' }] }
  }
]) {
  test(`opening a copy draft reloads the page on an ${refusal.name}`, async ({
    page
  }, testInfo) => {
    const guards = await guard(page);
    const name = `Refused ${refusal.status} ${testInfo.project.name}`;
    const id = await ownResume(page, name);
    await page.getByTestId('copy-resume').click();
    await titleOf(page).fill(`${name} draft`);
    await page.goto(`${getBaseURL()}/documents/new`);
    await page.route(
      `**/api/v1/documents/${id}?version=1`,
      (route) => route.fulfill({ status: refusal.status, json: refusal.body }),
      { times: 1 }
    );
    await page.evaluate(() => Object.assign(window, { beforeReload: true }));
    const reloaded = page.waitForEvent('load');

    await page.getByRole('button', { name: `Open ${name} draft, Copy of v1` }).click();

    // The reload, not the client navigation before it, fires load.
    await reloaded;
    expect(await page.evaluate(() => 'beforeReload' in window)).toBe(false);
    expect(await draftCount(page)).toBe(1);
    guards.assertClean();
  });
}

test('saving mine keeps an older draft whose job description was not chosen', async ({
  page
}, testInfo) => {
  const guards = await guard(page);
  const id = await ownResume(page, `Unchosen ${testInfo.project.name}`);
  await edit(page, 'Mine');
  await editorOf(page).getByLabel('Job description').fill('Typed back then');
  await page.reload();
  await rewriteDraft(page, { opened_jd_text: undefined });
  await saveElsewhere(page, id, 'Agent', 'From the agent');
  await page.reload();
  await page.getByRole('button', { name: /^Open Mine/ }).click();
  await editorOf(page).getByRole('button', { name: 'Save' }).click();

  await dialog(page).getByRole('button', { name: 'Save Mine as v3' }).click();

  await expect(page.getByTestId('save-status')).toHaveText('Saved as revision 3.');
  await page.reload();
  await page.getByRole('button', { name: /^Open Mine, Edit of v1/ }).click();
  await expect(page.getByTestId('kept-jd')).toContainText('Typed back then');
  guards.assertClean();
});

const profileRoute = '**/api/v1/profile';
for (const failing of [
  { name: 'the source is missing and the profile says 401', source: 404, profile: 401 },
  { name: 'the profile fails and the source says 401', source: 401, profile: 503 }
]) {
  test(`opening a copy draft reloads the page when ${failing.name}`, async ({ page }, testInfo) => {
    const guards = await attachBrowserGuards(page, new URL(getBaseURL()).origin, {
      allowedConsoleErrors: [...expectedErrors, /status of (404|503)/]
    });
    const name = `Masked ${failing.profile} ${testInfo.project.name}`;
    const id = await ownResume(page, name);
    await page.getByTestId('copy-resume').click();
    await titleOf(page).fill(`${name} draft`);
    await page.goto(`${getBaseURL()}/documents/new`);
    await expect(rows(page).first()).toBeVisible();
    for (const [url, status] of [
      [`**/api/v1/documents/${id}?version=1`, failing.source],
      [profileRoute, failing.profile]
    ] as const) {
      await page.route(
        url,
        (route) => route.fulfill({ status, json: { code: 'x', message: 'x' } }),
        {
          times: 1
        }
      );
    }
    await page.evaluate(() => Object.assign(window, { beforeReload: true }));
    const reloaded = page.waitForEvent('load');

    await page.getByRole('button', { name: `Open ${name} draft, Copy of v1` }).click();

    // The reload, not the client navigation before it, fires load.
    await reloaded;
    expect(await page.evaluate(() => 'beforeReload' in window)).toBe(false);
    guards.assertClean();
  });
}
