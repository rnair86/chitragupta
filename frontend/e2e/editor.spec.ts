import { type Browser, type Locator, type Page } from '@playwright/test';
import { expect, test } from './fixtures.ts';
import {
  adminPassword,
  adminUsername,
  attachBrowserGuards,
  enrollActiveMember,
  expectBrandLogo,
  getBaseURL,
  memberHeaders,
  signIn
} from './helpers.ts';
import type { SeededResume } from './seed-resume.ts';

// A refused or dropped save is logged by the browser; the tests below cause both.
const expectedErrors = [/status of 401/, /status of 409/, /ERR_FAILED/, /server|network|access/i];

const revisionsRoute = '**/api/v1/documents/*/revisions';

interface SavedEntry {
  entry_id: string;
  display_style?: string;
  is_featured?: boolean;
  data: Record<string, unknown> & { highlights?: { id: string; text: string }[] };
}

interface SavedSection {
  section_id: string;
  title?: string;
  entries: SavedEntry[];
}

interface SavedView {
  document: {
    id: string;
    version: number;
    title: string;
    company?: string;
    role?: string;
    jd_text?: string;
  };
  revision: {
    content: {
      basics?: Record<string, unknown>;
      sections: SavedSection[];
    };
  };
}

interface SaveBody {
  request_key: string;
  title: string;
  content: {
    basics: { refresh_contact: boolean; refresh_introduction: boolean };
    sections: { section_id: string; refresh_title: boolean; entries: { refresh: boolean }[] }[];
  };
}

async function read(page: Page, id: string): Promise<SavedView> {
  const response = await page.request.get(`${getBaseURL()}/api/v1/documents/${id}`, {
    headers: await memberHeaders(page)
  });
  expect(response.status()).toBe(200);
  return (await response.json()) as SavedView;
}

// Saves are permanent, so each test edits its own copy and leaves the seeded resume alone.
async function openCopy(page: Page, title: string): Promise<SavedView> {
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
      title,
      content: {
        basics: { refresh_contact: false, refresh_introduction: false },
        sections: source.revision.content.sections.map((section) => ({
          section_id: section.section_id,
          refresh_title: false,
          entries: section.entries.map((entry) => ({ entry_id: entry.entry_id, refresh: false }))
        }))
      }
    }
  });
  expect(response.status()).toBe(201);
  const { document } = (await response.json()) as SavedView;

  await page.goto(`${baseURL}/documents/${document.id}`);
  await page.getByRole('button', { name: 'Edit Resume' }).click();
  await expect(page.getByTestId('resume-editor')).toBeVisible();
  return read(page, document.id);
}

interface Profile {
  basics: {
    version: number;
    name: string;
    title: string;
    email: string;
    phone: string;
    location: Record<string, string>;
    links: unknown[];
    summary_variants: unknown[];
    custom: Record<string, unknown>;
  };
  sections: {
    id: string;
    version: number;
    slug: string;
    title: string;
    entries: {
      id: string;
      version: number;
      display_style: string;
      is_featured: boolean;
      data: Record<string, unknown> & { highlights?: { id: string; text: string }[] };
    }[];
  }[];
}

// The seed has one highlight per entry, so reordering needs a member of its own.
async function openOwnResume(page: Page, username: string): Promise<SavedView> {
  const baseURL = getBaseURL();
  await enrollActiveMember(page, baseURL, username, 'editor-member-password-9');
  const headers = await memberHeaders(page);
  const profile = async () =>
    (await (await page.request.get(`${baseURL}/api/v1/profile`, { headers })).json()) as Profile;

  const { sections } = await profile();
  const work = sections.find((s) => s.slug === 'work')!;
  for (const name of ['Northwind Labs', 'Contoso Works']) {
    const added = await page.request.post(`${baseURL}/api/v1/profile/sections/${work.id}/entries`, {
      headers,
      data: {
        data: {
          name,
          position: 'Engineer',
          startDate: '2020',
          highlights: [{ text: `${name} first` }, { text: `${name} second` }]
        }
      }
    });
    expect(added.status()).toBe(201);
  }

  const { basics, sections: live } = await profile();
  const { name, title, email, phone, location, links, custom } = basics;
  const chosen = ['work', 'education'].map((slug) => live.find((s) => s.slug === slug)!);
  const response = await page.request.post(`${baseURL}/api/v1/documents`, {
    headers,
    data: {
      request_key: `e2e-${Date.now()}-${Math.random()}`,
      title: `Reorder ${username}`,
      content: {
        basics: {
          refresh_contact: true,
          expected_contact: { name, email, phone, location, links, custom },
          refresh_introduction: true,
          expected_introduction: { headline: title }
        },
        sections: chosen.map((section) => ({
          section_id: section.id,
          refresh_title: true,
          expected_section_title: section.title,
          entries: section.entries.map((entry) => ({
            entry_id: entry.id,
            refresh: true,
            expected_entry: {
              display_style: entry.display_style,
              is_featured: entry.is_featured,
              data: entry.data
            },
            highlight_ids: (entry.data.highlights ?? []).map((h) => h.id)
          }))
        }))
      }
    }
  });
  expect(response.status()).toBe(201);
  const { document } = (await response.json()) as SavedView;

  await page.goto(`${baseURL}/documents/${document.id}`);
  await page.getByRole('button', { name: 'Edit Resume' }).click();
  await expect(page.getByTestId('resume-editor')).toBeVisible();
  return read(page, document.id);
}

async function expectHitArea(target: Locator) {
  const box = await target.boundingBox();
  expect(box).not.toBeNull();
  expect(box!.width).toBeGreaterThanOrEqual(44);
  expect(box!.height).toBeGreaterThanOrEqual(44);
}

for (const viewport of [
  { name: 'desktop', width: 1280, height: 800 },
  { name: 'mobile', width: 390, height: 844 }
]) {
  test(`reorders by keyboard, keeps focus and saves without refreshing (${viewport.name})`, async ({
    page
  }, testInfo) => {
    await page.setViewportSize(viewport);
    const guards = await attachBrowserGuards(page, new URL(getBaseURL()).origin, {
      allowedConsoleErrors: expectedErrors
    });
    const username = `e${testInfo.project.name.slice(0, 3)}${viewport.name[0]}${Date.now().toString(36)}`;
    const before = await openOwnResume(page, username);
    const editor = page.getByTestId('resume-editor');
    const sections = editor.getByTestId('editor-section');

    for (const control of await editor
      .locator(
        'button, input:not([type="checkbox"]), select, textarea, summary, label.check-row, label.pick'
      )
      .all()) {
      if (await control.isVisible()) {
        await expectHitArea(control);
      }
    }

    // Mutate the profile behind the open editor so a reorder-only save must keep v1 frozen text.
    const headers = await memberHeaders(page);
    const liveProfile = (await (
      await page.request.get(`${getBaseURL()}/api/v1/profile`, { headers })
    ).json()) as Profile;
    const basicsPut = await page.request.put(`${getBaseURL()}/api/v1/profile/basics`, {
      headers,
      data: {
        expected_version: liveProfile.basics.version,
        name: 'Edited Profile Name',
        title: 'Edited Profile Title',
        email: liveProfile.basics.email,
        phone: liveProfile.basics.phone,
        location: liveProfile.basics.location,
        links: liveProfile.basics.links,
        summary_variants: liveProfile.basics.summary_variants,
        custom: liveProfile.basics.custom
      }
    });
    expect(basicsPut.status()).toBe(200);
    const liveWork = liveProfile.sections.find((s) => s.slug === 'work')!;
    const contoso = liveWork.entries.find((e) => e.data.name === 'Contoso Works')!;
    const entryPut = await page.request.put(
      `${getBaseURL()}/api/v1/profile/entries/${contoso.id}`,
      {
        headers,
        data: {
          expected_version: contoso.version,
          data: {
            ...contoso.data,
            position: 'Edited Principal Engineer',
            highlights: [
              { id: contoso.data.highlights![0].id, text: 'Edited profile highlight' },
              contoso.data.highlights![1]
            ]
          }
        }
      }
    );
    expect(entryPut.status()).toBe(200);

    // Moving to the end of a list leaves the button unable to move, but still focused.
    const sectionDown = editor.getByRole('button', { name: 'Move Work section down' });
    await sectionDown.focus();
    await page.keyboard.press('Enter');
    await expect(sectionDown).toBeFocused();
    await expect(sections.nth(1)).toHaveAttribute('aria-label', 'Work section');

    const work = editor.getByRole('region', { name: 'Work section' });
    const entries = work.getByTestId('editor-entry');
    const entryUp = work.getByRole('button', { name: 'Move Engineer · Contoso Works up' });
    await entryUp.focus();
    await page.keyboard.press('Enter');
    await expect(entryUp).toBeFocused();
    await expect(entryUp).toHaveAttribute('aria-disabled', 'true');
    await expect(entries.first()).toContainText('Contoso Works');

    const highlights = entries.first().getByRole('list', { name: /^Highlights of/ });
    const lower = highlights.getByRole('button', { name: 'Move highlight 1 down' });
    await lower.focus();
    await page.keyboard.press('Enter');
    await expect(highlights.getByRole('textbox').nth(1)).toHaveValue('Contoso Works first');
    await expect(highlights.getByRole('button', { name: 'Move highlight 2 down' })).toBeFocused();

    const overflow = await page.evaluate(
      () => document.documentElement.scrollWidth - document.documentElement.clientWidth
    );
    expect(overflow).toBeLessThanOrEqual(0);

    // The action bar stays on screen, clear of the sticky header, however far the page scrolls.
    await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight / 2));
    await expect(editor.getByRole('button', { name: 'Save' })).toBeInViewport({ ratio: 1 });
    await editor.getByRole('button', { name: 'Save' }).click({ trial: true });

    const save = page.waitForRequest(revisionsRoute);
    await editor.getByRole('button', { name: 'Save' }).click();
    const body = (await save).postDataJSON() as SaveBody;
    expect(body.content.basics).toMatchObject({
      refresh_contact: false,
      refresh_introduction: false
    });
    for (const section of body.content.sections) {
      expect(section.refresh_title).toBe(false);
      expect(section.entries.every((entry) => !entry.refresh)).toBe(true);
    }
    await expect(page.getByTestId('save-status')).toHaveText('Saved as revision 2.');
    await expect(page.getByTestId('document-provenance')).toContainText('Revision 2');

    const after = await read(page, before.document.id);
    expect(after.document.version).toBe(2);
    expect(after.revision.content.sections.map((s) => s.section_id)).toEqual(
      body.content.sections.map((s) => s.section_id)
    );
    // Reorder-only save leaves every frozen text field byte-identical to revision 1.
    expect(after.revision.content.basics).toEqual(before.revision.content.basics);
    const beforeWork = before.revision.content.sections.find((s) => s.section_id === liveWork.id)!;
    const afterWork = after.revision.content.sections.find((s) => s.section_id === liveWork.id)!;
    expect(afterWork.title).toBe(beforeWork.title);
    const beforeContoso = beforeWork.entries.find((e) => e.entry_id === contoso.id)!;
    const afterContoso = afterWork.entries.find((e) => e.entry_id === contoso.id)!;
    expect(afterContoso.data.position).toBe(beforeContoso.data.position);
    expect(afterContoso.data.highlights).toEqual([
      beforeContoso.data.highlights![1],
      beforeContoso.data.highlights![0]
    ]);
    guards.assertClean();
  });
}

test('a lost reply is replayed before newer typing is saved', async ({ page }, testInfo) => {
  const guards = await attachBrowserGuards(page, new URL(getBaseURL()).origin, {
    allowedConsoleErrors: expectedErrors
  });
  const before = await openCopy(page, `Replay ${testInfo.project.name}`);
  const editor = page.getByTestId('resume-editor');
  const title = editor.getByLabel('Title', { exact: true });
  const save = editor.getByRole('button', { name: 'Save' });
  const sent: SaveBody[] = [];

  // The server applies the first save, but its reply never arrives.
  await page.route(revisionsRoute, async (route) => {
    sent.push(route.request().postDataJSON() as SaveBody);
    if (sent.length === 1) {
      await route.fetch();
      await route.abort();
    } else {
      await route.continue();
    }
  });

  await title.fill('First title');
  await save.click();
  await expect(page.getByTestId('save-notice')).toContainText('Save not confirmed');

  await title.fill('Second title');
  await save.click();
  await expect(page.getByTestId('save-status')).toHaveText(
    'Saved as revision 2. Your newer edits are not saved yet.'
  );
  expect(sent[1]).toEqual(sent[0]);
  await expect(title).toHaveValue('Second title');
  expect((await read(page, before.document.id)).document).toMatchObject({
    version: 2,
    title: 'First title'
  });

  await save.click();
  await expect(page.getByTestId('save-status')).toHaveText('Saved as revision 3.');
  expect(sent[2].request_key).not.toBe(sent[0].request_key);
  expect((await read(page, before.document.id)).document).toMatchObject({
    version: 3,
    title: 'Second title'
  });
  guards.assertClean();
});

test('an account switch refuses the save and keeps it pending', async ({ page }, testInfo) => {
  const guards = await attachBrowserGuards(page, new URL(getBaseURL()).origin, {
    allowedConsoleErrors: expectedErrors
  });
  const before = await openCopy(page, `Switch ${testInfo.project.name}`);
  const editor = page.getByTestId('resume-editor');
  await editor.getByLabel('Title', { exact: true }).fill('Never written');

  // Another tab signs in as someone else: same cookie jar, no sign out here.
  const login = await page.request.post(`${getBaseURL()}/api/v1/auth/login`, {
    data: { username: adminUsername, password: adminPassword }
  });
  expect(login.status()).toBe(200);

  await editor.getByRole('button', { name: 'Save' }).click();
  // The page reloads as the other account, with nothing of this one on it.
  await expect(page.getByTestId('signed-in-user')).toHaveText(adminUsername);
  await expect(editor).toHaveCount(0);
  await expect(page.getByRole('main').getByText(before.document.title)).toHaveCount(0);
  const pending = await page.evaluate(() =>
    Object.keys(localStorage)
      .filter((key) => key.startsWith('chitragupta.draft.'))
      .map((key) => JSON.parse(localStorage.getItem(key)!).pending_request?.body.title)
  );
  expect(pending).toEqual(['Never written']);

  const password = process.env.E2E_SEED_PASSWORD!;
  await page.request.post(`${getBaseURL()}/api/v1/auth/login`, {
    data: { username: 'demo', password }
  });
  expect((await read(page, before.document.id)).document.version).toBe(1);
  guards.assertClean();
});

test('edit, undo and close leave the saved resume unchanged', async ({ page }, testInfo) => {
  const before = await openCopy(page, `Undo ${testInfo.project.name}`);
  const editor = page.getByTestId('resume-editor');
  const title = editor.getByLabel('Title', { exact: true });

  await title.press('End');
  await title.pressSequentially(' x');
  await editor.getByRole('button', { name: 'Undo' }).click();
  await expect(title).toHaveValue(before.document.title);
  await editor.getByRole('button', { name: 'Redo' }).click();
  await expect(title).toHaveValue(`${before.document.title} x`);

  await editor.getByRole('button', { name: 'Close' }).click();
  await expect(editor).toBeHidden();
  await page.getByRole('button', { name: 'Continue Editing' }).click();
  await expect(title).toHaveValue(`${before.document.title} x`);
});

test('text typed after a failed read-back survives Try Again', async ({ page }, testInfo) => {
  const guards = await attachBrowserGuards(page, new URL(getBaseURL()).origin, {
    allowedConsoleErrors: expectedErrors
  });
  const before = await openCopy(page, `Read back ${testInfo.project.name}`);
  const editor = page.getByTestId('resume-editor');
  const title = editor.getByLabel('Title', { exact: true });
  await page.route('**/api/v1/documents/*?version=2', (route) => route.abort(), { times: 1 });

  await title.fill('Saved title');
  await editor.getByRole('button', { name: 'Save' }).click();
  await expect(page.getByTestId('save-notice')).toContainText('Saved as revision 2');

  await title.fill('Typed afterwards');
  await page.getByRole('button', { name: 'Try Again' }).click();
  await expect(page.getByTestId('save-status')).toHaveText(
    'Saved as revision 2. Your newer edits are not saved yet.'
  );
  await expect(title).toHaveValue('Typed afterwards');
  expect((await read(page, before.document.id)).document.title).toBe('Saved title');
  guards.assertClean();
});

// The server's refusals are stubbed: making real ones needs a second writer.
async function refuseSave(page: Page, field: string) {
  await page.route(revisionsRoute, (route) =>
    route.fulfill({
      status: 409,
      json: { code: 'conflict', message: 'changed', details: [{ field, message: 'changed' }] }
    })
  );
}

test('a profile conflict is reported even if the profile cannot be reread', async ({
  page
}, testInfo) => {
  const guards = await attachBrowserGuards(page, new URL(getBaseURL()).origin, {
    allowedConsoleErrors: expectedErrors
  });
  await openCopy(page, `Conflict ${testInfo.project.name}`);
  const editor = page.getByTestId('resume-editor');
  await refuseSave(page, 'content.sections[0].title');
  await page.route('**/api/v1/profile', (route) => route.abort());

  await editor.getByLabel('Title', { exact: true }).fill('Refused');
  await editor.getByRole('button', { name: 'Save' }).click();
  await expect(page.getByTestId('save-notice')).toContainText('Your profile changed');
  await expect(page.getByTestId('save-notice')).toContainText('could not be reread');
  guards.assertClean();
});

test('discarding after a stale save removes the stored draft', async ({ page }, testInfo) => {
  const guards = await attachBrowserGuards(page, new URL(getBaseURL()).origin, {
    allowedConsoleErrors: expectedErrors
  });
  const before = await openCopy(page, `Stale ${testInfo.project.name}`);
  const editor = page.getByTestId('resume-editor');
  const drafts = () =>
    page.evaluate(
      () => Object.keys(localStorage).filter((key) => key.startsWith('chitragupta.draft.')).length
    );
  await refuseSave(page, 'expected_version');

  await editor.getByLabel('Title', { exact: true }).fill('Stale');
  await editor.getByRole('button', { name: 'Save' }).click();
  expect(await drafts()).toBe(1);
  const dialog = page.getByTestId('stale-compare');
  await dialog.getByRole('button', { name: 'Discard My Draft' }).click();
  await dialog.getByRole('button', { name: 'Discard Draft' }).click();

  await expect(editor).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Edit Resume' })).toBeVisible();
  expect(await drafts()).toBe(0);
  expect((await read(page, before.document.id)).document.version).toBe(1);
  guards.assertClean();
});

test('edits made through a version address stay reachable after a save', async ({
  page
}, testInfo) => {
  const before = await openCopy(page, `Versioned ${testInfo.project.name}`);
  const editor = page.getByTestId('resume-editor');
  const title = editor.getByLabel('Title', { exact: true });
  await page.goto(`${getBaseURL()}/documents/${before.document.id}?version=1`);
  await page.getByRole('button', { name: 'Edit Resume' }).click();

  await title.fill('Saved title');
  await editor.getByRole('button', { name: 'Save' }).click();
  await expect(page.getByTestId('save-status')).toHaveText('Saved as revision 2.');
  await expect(page.getByTestId('document-provenance')).toContainText('Revision 2');

  await title.fill('Still unsaved');
  await editor.getByRole('button', { name: 'Close' }).click();
  await page.getByRole('button', { name: 'Continue Editing' }).click();
  await expect(title).toHaveValue('Still unsaved');

  // An older revision shown behind kept edits must not hide the way back to them.
  await editor.getByRole('button', { name: 'Close' }).click();
  await page.getByRole('link', { name: /^Revision 1\b/ }).click();
  await expect(page.getByTestId('document-provenance')).toContainText('Revision 1');
  await page.getByRole('button', { name: 'Continue Editing' }).click();
  await expect(title).toHaveValue('Still unsaved');
});

test('a late read-back leaves the revision the member moved to', async ({ page }, testInfo) => {
  const before = await openCopy(page, `Late ${testInfo.project.name}`);
  const editor = page.getByTestId('resume-editor');
  const title = editor.getByLabel('Title', { exact: true });
  const save = editor.getByRole('button', { name: 'Save' });
  await title.fill('Second revision');
  await save.click();
  await expect(page.getByTestId('save-status')).toHaveText('Saved as revision 2.');
  await page.goto(`${getBaseURL()}/documents/${before.document.id}?version=2`);
  await page.getByRole('button', { name: 'Edit Resume' }).click();

  let release = () => {};
  const held = new Promise<void>((resolve) => (release = resolve));
  await page.route('**/api/v1/documents/*?version=3', async (route) => {
    await held;
    await route.continue();
  });
  await title.fill('Third revision');
  const asked = page.waitForRequest(/version=3/);
  await save.click();
  await asked;
  await editor.getByRole('button', { name: 'Close' }).click();
  await page.getByRole('link', { name: /^Revision 1\b/ }).click();
  await expect(page.getByTestId('document-provenance')).toContainText('Revision 1');

  // The reload that follows the read-back, whichever address it asks for.
  const reloaded = page.waitForResponse(
    (r) => r.url().includes(`/api/v1/documents/${before.document.id}`) && !/=3/.test(r.url())
  );
  release();
  await reloaded;
  await page.waitForTimeout(500);
  await expect(page).toHaveURL(/\?version=1$/);
  await expect(page.getByTestId('document-provenance')).toContainText('Revision 1');
});

const exportRoute = '**/api/v1/documents/*/export';

// The export and the signed link are mocked: what matters here is which revision is asked for.
async function mockExport(page: Page, replies: ('ready' | 'busy' | 'failed')[]) {
  const sent: unknown[] = [];
  const link = `${getBaseURL()}/dl/mock.token`;
  await page.route('**/dl/*', (route) =>
    route.fulfill({ contentType: 'text/html', body: '<title>PDF</title>' })
  );
  await page.route(exportRoute, async (route) => {
    sent.push(route.request().postDataJSON());
    const reply = replies.shift() ?? 'ready';
    if (reply === 'ready') {
      await route.fulfill({
        json: { download_url: link, expires_at: '2099-01-01T00:00:00Z' }
      });
    } else if (reply === 'busy') {
      await route.fulfill({ status: 503, json: { code: 'busy', message: 'x' } });
    } else {
      await route.fulfill({ status: 500, json: { code: 'internal_error', message: 'x' } });
    }
  });
  return { sent, link };
}

function countSaves(page: Page) {
  const saves: string[] = [];
  page.on('request', (request) => {
    if (request.method() === 'POST' && request.url().endsWith('/revisions')) {
      saves.push(request.url());
    }
  });
  return saves;
}

test('Download PDF saves unsaved edits, then exports the version that save made', async ({
  page
}, testInfo) => {
  const guards = await attachBrowserGuards(page, new URL(getBaseURL()).origin, {
    allowedConsoleErrors: expectedErrors
  });
  await openCopy(page, `Export dirty ${testInfo.project.name}`);
  const editor = page.getByTestId('resume-editor');
  // The header's button exports the revision shown, so it gives way to the editor's.
  await expect(page.getByTestId('download-pdf')).toHaveCount(0);
  const { sent, link } = await mockExport(page, []);
  const saves = countSaves(page);

  await editor.getByLabel('Title', { exact: true }).fill('Exported title');
  await editor.getByRole('button', { name: 'Download PDF' }).click();
  await expect(page).toHaveURL(link);
  expect(saves).toHaveLength(1);
  expect(sent).toEqual([{ version: 2 }]);
  guards.assertClean();
});

test('Download PDF with unsaved edits exports the saved revision even if a newer head lands before export', async ({
  page
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: expectedErrors
  });
  const before = await openCopy(page, `Export race ${testInfo.project.name}`);
  const editor = page.getByTestId('resume-editor');
  const sent: unknown[] = [];

  await page.route(exportRoute, async (route) => {
    sent.push(route.request().postDataJSON());
    // Right after v2 was saved and before the export reaches the server, append a different v3.
    const v2 = await read(page, before.document.id);
    expect(v2.document.version).toBe(2);
    const v3 = await page.request.post(
      `${baseURL}/api/v1/documents/${before.document.id}/revisions`,
      {
        headers: await memberHeaders(page),
        data: {
          request_key: `race-v3-${Date.now()}-${Math.random()}`,
          base_version: 2,
          expected_version: 2,
          title: 'Later Head v3',
          content: {
            basics: { refresh_contact: false, refresh_introduction: false },
            sections: v2.revision.content.sections.slice(0, 1).map((section) => ({
              section_id: section.section_id,
              refresh_title: false,
              entries: section.entries.map((entry) => ({
                entry_id: entry.entry_id,
                refresh: false
              }))
            }))
          }
        }
      }
    );
    expect(v3.status()).toBe(200);
    await route.continue();
  });

  await editor.locator('input[name="title"]').fill('Saved v2 for export');
  const exportReply = page.waitForResponse(
    (r) =>
      r.url().endsWith(`/api/v1/documents/${before.document.id}/export`) &&
      r.request().method() === 'POST'
  );
  const served = page.waitForResponse((r) => new URL(r.url()).pathname.startsWith('/dl/'));
  await editor.getByRole('button', { name: 'Download PDF' }).click();

  const exported = await exportReply;
  expect(exported.status()).toBe(200);
  expect(sent).toEqual([{ version: 2 }]);
  const { download_url: downloadURL } = (await exported.json()) as { download_url: string };
  expect((await served).status()).toBe(200);

  // Confirm the downloaded PDF bytes match revision 2 and differ from the newer revision 3 head.
  const headers = { Origin: new URL(baseURL).origin, ...(await memberHeaders(page)) };
  const downloadedBytes = await (await page.request.get(downloadURL)).body();
  expect(downloadedBytes.subarray(0, 5).toString('latin1')).toBe('%PDF-');
  const v2Res = await page.request.post(
    `${baseURL}/api/v1/documents/${before.document.id}/export`,
    {
      headers,
      data: { version: 2 }
    }
  );
  expect(v2Res.status()).toBe(200);
  const v2Bytes = await (
    await page.request.get(((await v2Res.json()) as { download_url: string }).download_url)
  ).body();
  const v3Res = await page.request.post(
    `${baseURL}/api/v1/documents/${before.document.id}/export`,
    {
      headers,
      data: { version: 3 }
    }
  );
  expect(v3Res.status()).toBe(200);
  const v3Bytes = await (
    await page.request.get(((await v3Res.json()) as { download_url: string }).download_url)
  ).body();
  expect(Buffer.compare(downloadedBytes, v2Bytes)).toBe(0);
  expect(Buffer.compare(downloadedBytes, v3Bytes)).not.toBe(0);
  expect((await read(page, before.document.id)).document.version).toBe(3);
  guards.assertClean();
});

test('a refused save stops Download PDF before any export', async ({ page }, testInfo) => {
  const guards = await attachBrowserGuards(page, new URL(getBaseURL()).origin, {
    allowedConsoleErrors: expectedErrors
  });
  await openCopy(page, `Export refused ${testInfo.project.name}`);
  const editor = page.getByTestId('resume-editor');
  const title = editor.getByLabel('Title', { exact: true });
  const { sent } = await mockExport(page, []);
  await page.route(revisionsRoute, (route) =>
    route.fulfill({
      status: 409,
      json: {
        code: 'conflict',
        message: 'x',
        details: [{ field: 'expected_version', message: 'stale' }]
      }
    })
  );

  await title.fill('Kept title');
  await editor.getByRole('button', { name: 'Download PDF' }).click();
  await expect(page.getByTestId('save-notice')).toContainText('This resume changed elsewhere');
  await expect(title).toHaveValue('Kept title');
  await expect(editor.getByRole('button', { name: 'Download PDF' })).toBeEnabled();
  expect(sent).toEqual([]);
  guards.assertClean();
});

for (const viewport of [
  { name: 'desktop', width: 1280, height: 800 },
  { name: 'mobile', width: 390, height: 844 }
]) {
  test(`Retry Export repeats only the export (${viewport.name})`, async ({ page }, testInfo) => {
    await page.setViewportSize(viewport);
    const guards = await attachBrowserGuards(page, new URL(getBaseURL()).origin, {
      allowedConsoleErrors: expectedErrors
    });
    const before = await openCopy(page, `Export retry ${viewport.name} ${testInfo.project.name}`);
    const editor = page.getByTestId('resume-editor');
    const download = editor.getByRole('button', { name: 'Download PDF' });
    const { sent, link } = await mockExport(page, ['busy', 'failed']);
    const saves = countSaves(page);
    await expectHitArea(download);

    await editor.getByLabel('Title', { exact: true }).fill('Retried title');
    await download.click();
    const status = page.getByTestId('save-status');
    const notice = page.getByTestId('export-notice');
    await expect(status).toHaveText('Saved as revision 2.');
    await expect(notice).toContainText('The PDF builder is busy.');

    const retry = notice.getByRole('button', { name: 'Retry Export' });
    await expectHitArea(retry);
    await retry.click();
    await expect(notice).toContainText('Something went wrong on the server.');
    await expect(status).toHaveText('Saved as revision 2.');
    const overflow = await page.evaluate(
      () => document.documentElement.scrollWidth - document.documentElement.clientWidth
    );
    expect(overflow).toBeLessThanOrEqual(0);
    await testInfo.attach(`export-failed-${viewport.name}`, {
      body: await page.screenshot(),
      contentType: 'image/png'
    });

    await retry.click();
    await expect(page).toHaveURL(link);
    expect(saves).toHaveLength(1);
    expect(sent).toEqual([{ version: 2 }, { version: 2 }, { version: 2 }]);
    expect((await read(page, before.document.id)).document.version).toBe(2);
    guards.assertClean();
  });
}

test('an export refused from the editor empties the page', async ({ page }, testInfo) => {
  await openCopy(page, `Export member ${testInfo.project.name}`);
  await page.route(exportRoute, (route) =>
    route.fulfill({
      status: 409,
      json: { code: 'conflict', message: 'x', details: [{ field: 'member', message: 'x' }] }
    })
  );
  const reloaded = page.waitForRequest((request) => request.resourceType() === 'document');
  await page.getByTestId('resume-editor').getByRole('button', { name: 'Download PDF' }).click();
  await reloaded;
  await expect(page.getByTestId('resume-editor')).toHaveCount(0);
  await expect(page.getByTestId('export-notice')).toHaveCount(0);
});

// Holds the export until the test releases it, so the member can act while it is pending.
async function holdExport(page: Page) {
  const link = `${getBaseURL()}/dl/held.token`;
  let release: () => void = () => {};
  const gate = new Promise<void>((resolve) => (release = resolve));
  let arrived: () => void = () => {};
  const sent = new Promise<void>((resolve) => (arrived = resolve));
  await page.route('**/dl/*', (route) =>
    route.fulfill({
      headers: { 'Content-Disposition': 'attachment; filename="held.pdf"' },
      contentType: 'application/pdf',
      body: '%PDF-'
    })
  );
  await page.route(exportRoute, async (route) => {
    arrived();
    await gate;
    await route.fulfill({ json: { download_url: link, expires_at: '2099-01-01T00:00:00Z' } });
  });
  return { sent, release };
}

test('edits typed while the PDF is prepared keep the page', async ({ page }, testInfo) => {
  await openCopy(page, `Export typing ${testInfo.project.name}`);
  const editor = page.getByTestId('resume-editor');
  const title = editor.getByLabel('Title', { exact: true });
  const held = await holdExport(page);
  const address = page.url();

  await editor.getByRole('button', { name: 'Download PDF' }).click();
  await held.sent;
  await expect(editor.getByRole('button', { name: 'Preparing PDF…' })).toHaveAttribute(
    'aria-busy',
    'true'
  );
  await title.fill('Typed meanwhile');
  const file = page.waitForEvent('download');
  held.release();
  await file;
  await expect(title).toHaveValue('Typed meanwhile');
  expect(page.url()).toBe(address);
});

test('an export answered after Close downloads nothing', async ({ page }, testInfo) => {
  await openCopy(page, `Export closed ${testInfo.project.name}`);
  const editor = page.getByTestId('resume-editor');
  const held = await holdExport(page);
  let followed = 0;
  page.on('request', (request) => {
    if (new URL(request.url()).pathname.startsWith('/dl/')) followed += 1;
  });

  await editor.getByRole('button', { name: 'Download PDF' }).click();
  await held.sent;
  await editor.getByRole('button', { name: 'Close' }).click();
  const answered = page.waitForResponse((response) => response.url().endsWith('/export'));
  held.release();
  await (await answered).finished();
  await page.evaluate(
    () =>
      new Promise<void>((resolve) =>
        requestAnimationFrame(() => requestAnimationFrame(() => resolve()))
      )
  );
  expect(followed).toBe(0);
  await expect(page.getByTestId('download-pdf')).toBeEnabled();
});

test('pressing Save with nothing to save keeps Retry Export', async ({ page }, testInfo) => {
  await openCopy(page, `Export keep ${testInfo.project.name}`);
  const editor = page.getByTestId('resume-editor');
  await mockExport(page, ['busy']);

  await editor.getByRole('button', { name: 'Download PDF' }).click();
  const retry = page.getByTestId('export-notice').getByRole('button', { name: 'Retry Export' });
  await expect(retry).toBeVisible();
  const save = editor.getByRole('button', { name: 'Save' });
  await expect(save).toHaveAttribute('aria-disabled', 'true');
  // aria-disabled, so the press still reaches the handler.
  await save.click({ force: true });
  await expect(retry).toBeVisible();
});

function countFollowed(page: Page) {
  const followed: string[] = [];
  page.on('request', (request) => {
    if (new URL(request.url()).pathname.startsWith('/dl/')) followed.push(request.url());
  });
  return followed;
}

// Gives the page time to act on a reply before asserting that it did nothing.
async function answered(page: Page, release: () => void) {
  const response = page.waitForResponse((r) => r.url().endsWith('/export'));
  release();
  await (await response).finished();
  await page.evaluate(
    () =>
      new Promise<void>((resolve) =>
        requestAnimationFrame(() => requestAnimationFrame(() => resolve()))
      )
  );
}

test('an export answered after moving to another revision does nothing', async ({
  page
}, testInfo) => {
  const before = await openCopy(page, `Export moved ${testInfo.project.name}`);
  const editor = page.getByTestId('resume-editor');
  await editor.getByLabel('Title', { exact: true }).fill('Second revision');
  await editor.getByRole('button', { name: 'Save' }).click();
  await expect(page.getByTestId('save-status')).toHaveText('Saved as revision 2.');

  // Two addresses of this resume in the history, so that Back keeps the editor.
  const address = `${getBaseURL()}/documents/${before.document.id}`;
  await page.goto(`${address}?version=1`);
  await page.getByRole('link', { name: /^Show the latest/ }).click();
  await page.getByRole('button', { name: 'Edit Resume' }).click();
  const held = await holdExport(page);
  const followed = countFollowed(page);

  await editor.getByRole('button', { name: 'Download PDF' }).click();
  await held.sent;
  await page.goBack();
  await expect(page).toHaveURL(`${address}?version=1`);
  await expect(editor).toBeVisible();
  await answered(page, held.release);
  expect(followed).toEqual([]);
  await expect(page).toHaveURL(`${address}?version=1`);
  await expect(editor.getByRole('button', { name: 'Download PDF' })).toBeEnabled();
});

test('closing during a replayed save makes no further revision', async ({ page }, testInfo) => {
  const before = await openCopy(page, `Export replay ${testInfo.project.name}`);
  const editor = page.getByTestId('resume-editor');
  const title = editor.getByLabel('Title', { exact: true });
  const { sent } = await mockExport(page, []);
  const saves: unknown[] = [];
  let release: () => void = () => {};
  const gate = new Promise<void>((resolve) => (release = resolve));
  // The first reply is lost after the server applied it; the replay is held.
  await page.route(revisionsRoute, async (route) => {
    saves.push(route.request().postDataJSON());
    if (saves.length === 1) {
      await route.fetch();
      return route.abort();
    }
    if (saves.length === 2) await gate;
    await route.continue();
  });

  await title.fill('First title');
  await editor.getByRole('button', { name: 'Save' }).click();
  await expect(page.getByTestId('save-notice')).toContainText('Save not confirmed');
  await title.fill('Second title');
  await editor.getByRole('button', { name: 'Download PDF' }).click();
  await expect.poll(() => saves.length).toBe(2);
  await editor.getByRole('button', { name: 'Close' }).click();
  const readBack = page.waitForResponse((r) => r.url().endsWith('?version=2'));
  release();
  await (await readBack).finished();
  await page.getByRole('button', { name: 'Continue Editing' }).click();
  await expect(page.getByTestId('save-status')).toHaveText(
    'Saved as revision 2. Your newer edits are not saved yet.'
  );
  await expect(title).toHaveValue('Second title');
  expect(saves).toHaveLength(2);
  expect(sent).toEqual([]);
  expect((await read(page, before.document.id)).document.version).toBe(2);
});

for (const [who, status, details] of [
  ['another account', 409, [{ field: 'member', message: 'x' }]],
  ['an ended session', 401, []]
] as const) {
  test(`a save refused (${who}) after leaving the editor still reloads`, async ({
    page
  }, testInfo) => {
    await openCopy(page, `Late refusal ${status} ${testInfo.project.name}`);
    const editor = page.getByTestId('resume-editor');
    let release: () => void = () => {};
    const gate = new Promise<void>((resolve) => (release = resolve));
    let arrived: () => void = () => {};
    const sent = new Promise<void>((resolve) => (arrived = resolve));
    await page.route(revisionsRoute, async (route) => {
      arrived();
      await gate;
      await route.fulfill({ status, json: { code: 'x', message: 'x', details } });
    });
    page.on('dialog', (dialog) => void dialog.accept());

    await editor.getByLabel('Title', { exact: true }).fill('Unanswered');
    await editor.getByRole('button', { name: 'Save' }).click();
    await sent;
    await page.getByRole('link', { name: 'Back to Documents' }).click();
    await expect(page).toHaveURL(`${getBaseURL()}/documents`);
    const reloaded = page.waitForRequest((request) => request.resourceType() === 'document');
    release();
    await reloaded;
  });
}

test('opening the editor drops a pending export of the revision shown', async ({
  page
}, testInfo) => {
  await openCopy(page, `Export then edit ${testInfo.project.name}`);
  const editor = page.getByTestId('resume-editor');
  await editor.getByRole('button', { name: 'Close' }).click();
  const held = await holdExport(page);
  const followed = countFollowed(page);
  const address = page.url();

  await page.getByTestId('download-pdf').click();
  await held.sent;
  await page.getByRole('button', { name: 'Edit Resume' }).click();
  await expect(editor).toBeVisible();
  await answered(page, held.release);
  expect(followed).toEqual([]);
  expect(page.url()).toBe(address);
  await editor.getByRole('button', { name: 'Close' }).click();
  await expect(page.getByTestId('download-pdf')).toBeEnabled();
});

async function enrollSeparateMember(
  browser: Browser,
  baseURL: string,
  username: string,
  pw: string
) {
  const ctx = await browser.newContext();
  try {
    await enrollActiveMember(await ctx.newPage(), baseURL, username, pw);
  } finally {
    await ctx.close();
  }
}

for (const viewport of [
  { name: 'desktop', width: 1280, height: 800 },
  { name: 'mobile', width: 390, height: 844 }
]) {
  test(`J3b (${viewport.name}): empty-profile guidance, create new resume, and copy carrying frozen text`, async ({
    page
  }, testInfo) => {
    await page.setViewportSize(viewport);
    const baseURL = getBaseURL();
    const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
      allowedConsoleErrors: expectedErrors
    });
    const username = `j3b${viewport.name[0]}${testInfo.project.name.slice(0, 3)}${Date.now().toString(36)}`;
    await enrollActiveMember(page, baseURL, username, 'j3b-member-password-9');

    // Fresh user with an empty profile sees empty-profile guidance on /documents/new.
    await page.goto(`${baseURL}/documents/new`);
    const emptyNotice = page.getByTestId('empty-profile');
    await expect(emptyNotice).toBeVisible();
    await expect(emptyNotice).toContainText('Add your profile details first.');
    const openProfile = emptyNotice.getByRole('link', { name: 'Open Profile' });
    await expectHitArea(openProfile);
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)
    ).toBe(true);

    // Add profile details and create a new resume from /documents/new.
    const headers = await memberHeaders(page);
    const initialProfile = (await (
      await page.request.get(`${baseURL}/api/v1/profile`, { headers })
    ).json()) as Profile;
    const basicsRes = await page.request.put(`${baseURL}/api/v1/profile/basics`, {
      headers,
      data: {
        expected_version: initialProfile.basics.version,
        name: 'Maya Patel',
        title: 'Staff Engineer',
        email: 'maya@example.test',
        phone: '',
        location: {},
        links: [],
        summary_variants: [],
        custom: {}
      }
    });
    expect(basicsRes.status()).toBe(200);
    const work = initialProfile.sections.find((s) => s.slug === 'work')!;
    const added = await page.request.post(`${baseURL}/api/v1/profile/sections/${work.id}/entries`, {
      headers,
      data: {
        data: {
          name: 'Nimbus Labs',
          position: 'Senior Engineer',
          startDate: '2021',
          highlights: [{ text: 'Original frozen bullet' }]
        }
      }
    });
    expect(added.status()).toBe(201);
    const entry = (await added.json()) as {
      id: string;
      version: number;
      data: Record<string, unknown>;
    };

    await page.goto(`${baseURL}/documents/new`);
    const editor = page.getByTestId('resume-editor');
    await expect(editor).toBeVisible();
    await editor.locator('input[name="title"]').fill('Nimbus Application');
    await editor.locator('input[name="company"]').fill('Nimbus Labs');
    await editor.locator('input[name="role"]').fill('Staff Engineer');
    await editor.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(page).toHaveURL(/\/documents\/[0-9a-f-]{36}$/);
    const sourceId = page.url().split('/').pop()!;
    const sourceView = await read(page, sourceId);
    expect(sourceView.document).toMatchObject({
      title: 'Nimbus Application',
      company: 'Nimbus Labs',
      role: 'Staff Engineer'
    });
    const sourceWork = sourceView.revision.content.sections.find((s) => s.section_id === work.id);
    expect(sourceWork).toBeDefined();
    const sourceEntry = sourceWork!.entries.find((e) => e.entry_id === entry.id);
    expect(sourceEntry).toBeDefined();
    expect(sourceEntry!.data.name).toBe('Nimbus Labs');
    expect(sourceEntry!.data.position).toBe('Senior Engineer');
    expect(sourceEntry!.data.highlights?.map((h) => h.text)).toEqual(['Original frozen bullet']);

    // Edit the profile after saving v1, then copy the resume and verify frozen text is carried.
    const edited = await page.request.put(`${baseURL}/api/v1/profile/entries/${entry.id}`, {
      headers,
      data: {
        expected_version: entry.version,
        data: {
          ...entry.data,
          position: 'Updated Profile Role',
          highlights: [{ text: 'Newer profile bullet' }]
        }
      }
    });
    expect(edited.status()).toBe(200);

    await page.getByTestId('copy-resume').click();
    await expect(editor).toBeVisible();
    await editor.locator('input[name="title"]').fill('Nimbus Copy');
    await editor.getByRole('button', { name: 'Save', exact: true }).click();
    await expect(page).toHaveURL(/\/documents\/[0-9a-f-]{36}$/);
    const copyId = page.url().split('/').pop()!;
    expect(copyId).not.toBe(sourceId);
    const copyView = await read(page, copyId);
    expect(copyView.revision.content.sections).toEqual(sourceView.revision.content.sections);
    expect(copyView.revision.content.basics).toEqual(sourceView.revision.content.basics);
    const copyWork = copyView.revision.content.sections.find((s) => s.section_id === work.id)!;
    const copyEntry = copyWork.entries.find((e) => e.entry_id === entry.id)!;
    expect(copyEntry.data.position).toBe('Senior Engineer');
    expect(copyEntry.data.highlights?.map((h) => h.text)).toEqual(['Original frozen bullet']);
    guards.assertClean();
  });
}

for (const viewport of [
  { name: 'desktop', width: 1280, height: 800 },
  { name: 'mobile', width: 390, height: 844 }
]) {
  test(`editor renders Light and Dark themes cleanly and respects reduced motion (${viewport.name})`, async ({
    page
  }, testInfo) => {
    await page.setViewportSize(viewport);
    const guards = await attachBrowserGuards(page, new URL(getBaseURL()).origin, {
      allowedConsoleErrors: expectedErrors
    });
    await openCopy(page, `Theme ${viewport.name} ${testInfo.project.name}`);
    const editor = page.getByTestId('resume-editor');
    const html = page.locator('html');

    const chooseTheme = async (mode: 'Light' | 'Dark') => {
      await page.getByRole('button', { name: /^Color theme/ }).click();
      await page
        .getByRole('menu', { name: 'Color theme' })
        .getByRole('menuitemradio', { name: mode })
        .click();
    };

    await chooseTheme('Light');
    await expect(html).toHaveAttribute('data-theme', 'light');
    await expectBrandLogo(page, 'light');
    const lightBg = await page.evaluate(
      () => getComputedStyle(document.documentElement).backgroundColor
    );
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)
    ).toBe(true);

    const proofDir = process.env.PROOF_DIR;
    if (proofDir && testInfo.project.name === 'chromium') {
      await page.screenshot({ path: `${proofDir}/editor-light-${viewport.name}.png` });
    }

    await chooseTheme('Dark');
    await expect(html).toHaveAttribute('data-theme', 'dark');
    await expectBrandLogo(page, 'dark');
    const darkBg = await page.evaluate(
      () => getComputedStyle(document.documentElement).backgroundColor
    );
    expect(darkBg).not.toBe(lightBg);
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)
    ).toBe(true);

    if (proofDir && testInfo.project.name === 'chromium') {
      await page.screenshot({ path: `${proofDir}/editor-dark-${viewport.name}.png` });
    }

    await page.emulateMedia({ reducedMotion: 'reduce' });
    const saveButton = editor.getByRole('button', { name: 'Save', exact: true });
    const titleInput = editor.locator('input[name="title"]');
    await expect(saveButton).toHaveCSS('transition-duration', '0s');
    await expect(titleInput).toHaveCSS('transition-duration', '0s');
    guards.assertClean();
  });
}

test('two tabs keep distinct drafts, stale-save compare allows plain-text bullet selection and keeps head jd_text', async ({
  page,
  context
}, testInfo) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: expectedErrors
  });
  const username = `tabs${testInfo.project.name.slice(0, 3)}${Date.now().toString(36)}`;
  const before = await openOwnResume(page, username);
  const tab1Editor = page.getByTestId('resume-editor');

  // Open the same resume in a second real tab concurrently.
  const tab2 = await context.newPage();
  await tab2.setViewportSize({ width: 390, height: 844 });
  const tab2Guards = await attachBrowserGuards(tab2, new URL(baseURL).origin, {
    allowedConsoleErrors: expectedErrors
  });
  await tab2.goto(`${baseURL}/documents/${before.document.id}`);
  await tab2.getByRole('button', { name: 'Edit Resume' }).click();
  const tab2Editor = tab2.getByTestId('resume-editor');
  await expect(tab2Editor).toBeVisible();

  // Both tabs edit the same highlight (with markup-like text) and keep distinct localStorage keys.
  const tab1Bullet = 'Tab one <b>plain</b> bullet';
  const tab2Bullet = 'Tab two <i>draft</i> bullet';
  await tab1Editor.getByRole('textbox', { name: 'Highlight 1' }).first().fill(tab1Bullet);
  await tab1Editor.getByLabel('Job description').fill('Head JD kept on stale save');
  await tab2Editor.getByRole('textbox', { name: 'Highlight 1' }).first().fill(tab2Bullet);

  const keysAndHighlights = await page.evaluate(() =>
    Object.keys(localStorage)
      .filter((k) => k.startsWith('chitragupta.draft.'))
      .map((k) => ({ key: k, raw: localStorage.getItem(k)! }))
  );
  expect(keysAndHighlights).toHaveLength(2);
  expect(keysAndHighlights.some((d) => d.raw.includes(tab1Bullet))).toBe(true);
  expect(keysAndHighlights.some((d) => d.raw.includes(tab2Bullet))).toBe(true);

  // Tab 1 saves v2.
  await tab1Editor.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(page.getByTestId('save-status')).toHaveText('Saved as revision 2.');

  // Tab 2 saves and hits stale-save compare showing v2 beside Tab 2's draft as plain text.
  await tab2Editor.getByRole('button', { name: 'Save', exact: true }).click();
  const compare = tab2.getByTestId('stale-compare');
  await expect(compare).toBeVisible();
  const olderBullet = compare.getByTestId('compare-older').filter({ hasText: tab1Bullet }).first();
  const newerBullet = compare.getByTestId('compare-newer').filter({ hasText: tab2Bullet }).first();
  await expect(olderBullet).toBeVisible();
  await expect(newerBullet).toBeVisible();
  await expect(compare.locator('b, i')).toHaveCount(0);

  // Verify the older bullet is selectable as plain text.
  const selectedText = await olderBullet.evaluate((el) => {
    const style = getComputedStyle(el);
    if (style.userSelect === 'none') return '__UNSELECTABLE__';
    const range = document.createRange();
    range.selectNodeContents(el);
    const sel = window.getSelection();
    sel?.removeAllRanges();
    sel?.addRange(range);
    return sel?.toString() ?? '';
  });
  expect(selectedText).toContain(tab1Bullet);

  // Saving Tab 2's draft as v3 saves Tab 2's bullet and preserves Tab 1's head jd_text.
  await compare.getByRole('button', { name: 'Save Mine as v3' }).click();
  await expect(tab2.getByTestId('save-status')).toHaveText('Saved as revision 3.');
  const after = await read(tab2, before.document.id);
  expect(after.document.version).toBe(3);
  expect(after.document.jd_text).toBe('Head JD kept on stale save');
  const savedBullets = after.revision.content.sections
    .flatMap((s) => s.entries)
    .flatMap((e) => e.data.highlights ?? [])
    .map((h) => h.text);
  expect(savedBullets).toContain(tab2Bullet);
  expect(savedBullets).not.toContain(tab1Bullet);

  await tab2.close();
  tab2Guards.assertClean();
  guards.assertClean();
});

test('explicit sign-out clears drafts, session expiry keeps them, and another member sees none', async ({
  page,
  browser
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: expectedErrors
  });
  const suffix = `${testInfo.project.name.slice(0, 3)}${Date.now().toString(36)}`;
  const userB = `usrb${suffix}`;
  const passB = 'member-b-password-9';
  await enrollSeparateMember(browser, baseURL, userB, passB);

  const userA = `usra${suffix}`;
  const passA = 'editor-member-password-9';
  const before = await openOwnResume(page, userA);
  const editor = page.getByTestId('resume-editor');
  const title = editor.locator('input[name="title"]');
  const draftKeys = () =>
    page.evaluate(() =>
      Object.keys(localStorage).filter((k) => k.startsWith('chitragupta.draft.'))
    );

  // Explicit sign-out warns and clears Member A's drafts.
  await title.fill('Cleared on sign out');
  expect(await draftKeys()).toHaveLength(1);
  await page.getByTestId('user-menu-button').click();
  await page.getByRole('menuitem', { name: 'Sign Out' }).click();
  await page.getByRole('button', { name: 'Sign Out and Delete Drafts' }).click();
  await expect(page).toHaveURL(`${baseURL}/login`);
  expect(await draftKeys()).toHaveLength(0);

  // Sign back in, create both an append draft and a create draft, then expire session (401).
  await signIn(page, baseURL, userA, passA);
  await expect(page).toHaveURL(`${baseURL}/profile`);
  await page.goto(`${baseURL}/documents/new`);
  await page
    .getByTestId('resume-editor')
    .locator('input[name="title"]')
    .fill('Member A create draft');
  expect(await draftKeys()).toHaveLength(1);

  await page.goto(`${baseURL}/documents/${before.document.id}`);
  await page.getByRole('button', { name: 'Edit Resume' }).click();
  await title.fill('Kept across 401');
  expect(await draftKeys()).toHaveLength(2);

  await page.context().clearCookies();
  await editor.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(page).toHaveURL(`${baseURL}/login`);
  expect(await draftKeys()).toHaveLength(2);

  // Member B has a non-empty profile so /documents/new renders the editor and recovery picker,
  // yet is offered none of Member A's create or append drafts.
  await signIn(page, baseURL, userB, passB);
  await expect(page).toHaveURL(`${baseURL}/profile`);
  const headersB = await memberHeaders(page);
  const putB = await page.request.put(`${baseURL}/api/v1/profile/basics`, {
    headers: headersB,
    data: {
      expected_version: 0,
      name: 'Member B',
      title: 'Engineer',
      email: '',
      phone: '',
      location: {},
      links: [],
      summary_variants: [],
      custom: {}
    }
  });
  expect(putB.status()).toBe(200);
  await page.goto(`${baseURL}/documents/new`);
  await expect(page.getByTestId('resume-editor')).toBeVisible();
  await expect(page.getByTestId('draft-recovery')).toHaveCount(0);
  await expect(page.locator('body')).not.toContainText('Member A create draft');
  await expect(page.locator('body')).not.toContainText('Kept across 401');

  // Member B signs out (no drafts of B), Member A signs back in and recovers both drafts.
  await page.getByTestId('user-menu-button').click();
  await page.getByRole('menuitem', { name: 'Sign Out' }).click();
  await expect(page).toHaveURL(`${baseURL}/login`);

  await signIn(page, baseURL, userA, passA);
  await expect(page).toHaveURL(`${baseURL}/profile`);
  await page.goto(`${baseURL}/documents/new`);
  await expect(page.getByTestId('draft-recovery')).toContainText('Member A create draft');
  await page.goto(`${baseURL}/documents/${before.document.id}`);
  await expect(page.getByTestId('draft-recovery')).toContainText('Kept across 401');
  guards.assertClean();
});

test('blocked localStorage with a dropped save response retries to exactly one revision and does not survive reload', async ({
  page
}, testInfo) => {
  const guards = await attachBrowserGuards(page, new URL(getBaseURL()).origin, {
    allowedConsoleErrors: expectedErrors
  });
  const before = await openCopy(page, `QuotaRetry ${testInfo.project.name}`);
  await page.addInitScript(() => {
    const orig = Storage.prototype.setItem;
    Storage.prototype.setItem = function (key: string, value: string) {
      if (key.startsWith('chitragupta.draft.')) {
        throw new DOMException('Quota exceeded', 'QuotaExceededError');
      }
      orig.call(this, key, value);
    };
  });
  await page.reload();
  await page.getByRole('button', { name: 'Edit Resume' }).click();
  const editor = page.getByTestId('resume-editor');
  await editor.locator('input[name="title"]').fill('Single revision under quota error');
  await expect(page.getByTestId('autosave-off')).toContainText('Autosave is off');

  const sent: SaveBody[] = [];
  let firstUpstreamStatus = 0;
  await page.route(revisionsRoute, async (route) => {
    sent.push(route.request().postDataJSON() as SaveBody);
    if (sent.length === 1) {
      const upstream = await route.fetch();
      firstUpstreamStatus = upstream.status();
      await route.abort();
    } else {
      await route.continue();
    }
  });

  const save = editor.getByRole('button', { name: 'Save', exact: true });
  await save.click();
  await expect(page.getByTestId('save-notice')).toContainText('Save not confirmed');
  // Prove the first request actually committed v2 on the server before the retry runs.
  expect(firstUpstreamStatus).toBe(200);
  expect((await read(page, before.document.id)).document).toMatchObject({
    version: 2,
    title: 'Single revision under quota error'
  });

  await save.click();
  await expect(page.getByTestId('save-status')).toHaveText('Saved as revision 2.');
  expect(sent).toHaveLength(2);
  expect(sent[1]).toEqual(sent[0]);
  expect((await read(page, before.document.id)).document).toMatchObject({
    version: 2,
    title: 'Single revision under quota error'
  });
  // With storage blocked, unstored edits and pending requests exist only while the page stays open.
  const storedCount = await page.evaluate(
    () => Object.keys(localStorage).filter((k) => k.startsWith('chitragupta.draft.')).length
  );
  expect(storedCount).toBe(0);
  await page.unroute(revisionsRoute);
  await page.route(revisionsRoute, (route) => route.abort(), { times: 1 });
  await editor.locator('input[name="title"]').fill('Lost on reload when storage blocked');
  await save.click();
  await expect(page.getByTestId('save-notice')).toContainText('Save not confirmed');
  page.once('dialog', (dialog) => void dialog.accept());
  await page.reload();
  await expect(page.getByTestId('draft-recovery')).toHaveCount(0);
  await page.getByRole('button', { name: 'Edit Resume' }).click();
  await expect(page.getByTestId('resume-editor').locator('input[name="title"]')).toHaveValue(
    'Single revision under quota error'
  );
  guards.assertClean();
});

test('lost-response replay after a concurrent MCP agent append returns the original revision without duplicating it', async ({
  page
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: expectedErrors
  });
  const before = await openCopy(page, `AgentReplay ${testInfo.project.name}`);
  const editor = page.getByTestId('resume-editor');
  const title = editor.locator('input[name="title"]');
  const save = editor.getByRole('button', { name: 'Save', exact: true });
  const sent: SaveBody[] = [];
  let firstUpstreamStatus = 0;

  await page.route(revisionsRoute, async (route) => {
    sent.push(route.request().postDataJSON() as SaveBody);
    if (sent.length === 1) {
      const upstream = await route.fetch();
      firstUpstreamStatus = upstream.status();
      await route.abort();
    } else {
      await route.continue();
    }
  });

  await title.fill('Browser v2');
  await save.click();
  await expect(page.getByTestId('save-notice')).toContainText('Save not confirmed');
  expect(firstUpstreamStatus).toBe(200);

  // An MCP agent appends v3 via save_resume after the browser's v2 committed on the server.
  const headV2 = await read(page, before.document.id);
  expect(headV2.document.version).toBe(2);
  const tokenRes = await page.request.post(`${baseURL}/api/v1/tokens`, {
    headers: { Origin: new URL(baseURL).origin, ...(await memberHeaders(page)) },
    data: { name: `AgentReplay ${Date.now()}`, scopes: ['documents:write'] }
  });
  expect(tokenRes.status()).toBe(201);
  const { plaintext: agentToken } = (await tokenRes.json()) as { plaintext: string };

  const mcpRes = await page.request.post(`${baseURL}/mcp`, {
    headers: {
      Authorization: `Bearer ${agentToken}`,
      Accept: 'application/json, text/event-stream'
    },
    data: {
      jsonrpc: '2.0',
      id: 1,
      method: 'tools/call',
      params: {
        name: 'save_resume',
        arguments: {
          schema_version: 1,
          document_id: before.document.id,
          expected_version: 2,
          title: 'Agent v3',
          content: {
            sections: headV2.revision.content.sections.map((section) => ({
              section_id: section.section_id,
              entries: section.entries.map((entry) => ({ entry_id: entry.entry_id }))
            }))
          }
        }
      }
    }
  });
  expect(mcpRes.status()).toBe(200);
  const mcpBody = (await mcpRes.json()) as {
    result?: { isError?: boolean; structuredContent?: { document: { version: number } } };
  };
  expect(mcpBody.result?.isError).not.toBe(true);
  expect(mcpBody.result?.structuredContent?.document.version).toBe(3);

  // User types later edits and retries: server replays v2 without duplicating, later edits stay unsaved.
  await title.fill('Later unsaved typing');
  await save.click();
  await expect(page.getByTestId('save-status')).toHaveText(
    'Saved as revision 2. Your newer edits are not saved yet.'
  );
  expect(sent).toHaveLength(2);
  expect(sent[1]).toEqual(sent[0]);
  await expect(title).toHaveValue('Later unsaved typing');
  expect((await read(page, before.document.id)).document).toMatchObject({
    version: 3,
    title: 'Agent v3'
  });
  guards.assertClean();
});
