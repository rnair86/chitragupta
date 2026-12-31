// The editor's profile change review: taking changes, deleted highlights and sources, and a save
// refused because the profile moved.
import { type Page } from '@playwright/test';
import { expect, test } from './fixtures.ts';
import { attachBrowserGuards, enrollActiveMember, getBaseURL, memberHeaders } from './helpers.ts';

interface Entry {
  id: string;
  version: number;
  display_style: string;
  is_featured: boolean;
  data: Record<string, unknown> & { highlights: { id: string; text: string }[] };
}

// `held` entries share every word, so they share a heading too.
async function setUp(page: Page, username: string, held = 1) {
  const baseURL = getBaseURL();
  await enrollActiveMember(page, baseURL, username, 'review-member-password-9', {
    navigate: false
  });
  const headers = await memberHeaders(page);
  const get = async () =>
    (await (await page.request.get(`${baseURL}/api/v1/profile`, { headers })).json()) as {
      basics: Record<string, unknown> & { title: string };
      sections: { id: string; slug: string; title: string; entries: Entry[] }[];
    };
  const work = (await get()).sections.find((s) => s.slug === 'work')!;
  const add = async () => {
    const added = await page.request.post(`${baseURL}/api/v1/profile/sections/${work.id}/entries`, {
      headers,
      data: {
        data: {
          name: 'Northwind Labs',
          position: 'Engineer',
          startDate: '2020',
          highlights: [{ text: 'Shipped the pipeline' }, { text: 'Mentored two people' }]
        }
      }
    });
    expect(added.status()).toBe(201);
    return (await added.json()) as Entry;
  };
  const entries: Entry[] = [];
  while (entries.length < held) entries.push(await add());
  const [entry] = entries;

  const { basics } = await get();
  const { name, title, email, phone, location, links, custom } = basics;
  const created = await page.request.post(`${baseURL}/api/v1/documents`, {
    headers,
    data: {
      request_key: `e2e-${Date.now()}-${Math.random()}`,
      title: `Review ${username}`,
      content: {
        basics: {
          refresh_contact: true,
          expected_contact: { name, email, phone, location, links, custom },
          refresh_introduction: true,
          expected_introduction: { headline: title }
        },
        sections: [
          {
            section_id: work.id,
            refresh_title: true,
            expected_section_title: work.title,
            entries: entries.map((e) => ({
              entry_id: e.id,
              refresh: true,
              expected_entry: {
                display_style: e.display_style,
                is_featured: e.is_featured,
                data: e.data
              },
              highlight_ids: e.data.highlights.map((h) => h.id)
            }))
          }
        ]
      }
    }
  });
  expect(created.status()).toBe(201);
  const { document } = (await created.json()) as { document: { id: string } };

  let version = entry.version;
  const put = async (target: Entry, expected: number, data: Partial<Entry['data']>) => {
    const response = await page.request.put(`${baseURL}/api/v1/profile/entries/${target.id}`, {
      headers,
      data: { expected_version: expected, data: { ...target.data, ...data } }
    });
    expect(response.status()).toBe(200);
    return ((await response.json()) as Entry).version;
  };
  return {
    entry,
    async change(data: Partial<Entry['data']>) {
      version = await put(entry, version, data);
    },
    async changeEach(data: Partial<Entry['data']>) {
      for (const target of entries) target.version = await put(target, target.version, data);
    },
    async remove() {
      const response = await page.request.delete(
        `${baseURL}/api/v1/profile/entries/${entry.id}?expected_version=${version}`,
        { headers }
      );
      expect(response.status()).toBe(204);
    },
    async edit() {
      await page.goto(`${baseURL}/documents/${document.id}`);
      await page.getByRole('button', { name: 'Edit Resume' }).click();
      await expect(page.getByTestId('resume-editor')).toBeVisible();
    }
  };
}

async function guard(page: Page) {
  return attachBrowserGuards(page, new URL(getBaseURL()).origin, {
    allowedConsoleErrors: [/status of 401/, /status of 409/]
  });
}

const name = (project: string, tag: string) =>
  `r${tag}${project.slice(0, 3)}${Date.now().toString(36)}`;

for (const viewport of [
  { name: 'desktop', width: 1280, height: 800 },
  { name: 'mobile', width: 390, height: 844 }
]) {
  test(`takes a change, keeps its own wording and warns before a drop (${viewport.name})`, async ({
    page
  }, testInfo) => {
    await page.setViewportSize(viewport);
    const guards = await guard(page);
    const member = await setUp(page, name(testInfo.project.name, viewport.name[0]));
    await member.change({
      position: 'Principal Engineer',
      highlights: [member.entry.data.highlights[1]]
    });
    await member.edit();

    const editor = page.getByTestId('resume-editor');
    await editor.getByRole('textbox', { name: 'Highlight 1' }).fill('My own pipeline line');
    const panel = editor.getByTestId('profile-changes');
    await expect(panel.getByTestId('profile-change')).toContainText('Principal Engineer');

    const take = panel.getByRole('button', { name: /^Take change/ });
    const box = (await take.boundingBox())!;
    expect(box.height).toBeGreaterThanOrEqual(44);
    await take.click();
    const dialog = page.getByTestId('drop-highlights-dialog');
    await expect(dialog).toContainText('My own pipeline line (your wording)');
    await expect(dialog.getByRole('button', { name: 'Cancel' })).toBeFocused();
    await dialog.getByRole('button', { name: 'Cancel' }).click();
    await expect(take).toBeFocused();
    await expect(editor.getByRole('textbox', { name: 'Highlight 1' })).toHaveValue(
      'My own pipeline line'
    );

    await take.click();
    await dialog.getByRole('button', { name: 'Drop And Take' }).click();
    await expect(panel).toContainText('Nothing left to take');
    await expect(panel.locator('summary')).toBeFocused();
    await expect(editor.getByText('My own pipeline line')).toHaveCount(0);
    await expect(editor.getByTestId('editor-entry')).toContainText('Principal Engineer');

    await editor.getByRole('button', { name: 'Save' }).click();
    await expect(editor.getByTestId('save-status')).toContainText('Saved as revision 2.');
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)
    ).toBe(true);
    guards.assertClean();
  });
}

test('a deleted entry is marked, stays saveable and cannot be reset', async ({
  page
}, testInfo) => {
  const guards = await guard(page);
  const member = await setUp(page, name(testInfo.project.name, 'x'));
  await member.remove();
  await member.edit();

  const editor = page.getByTestId('resume-editor');
  const entry = editor.getByTestId('editor-entry');
  await expect(entry).toContainText('Removed from profile');
  await expect(editor.getByTestId('profile-changes')).toContainText('Removed from profile');
  await expect(editor.getByRole('button', { name: /^Take / })).toHaveCount(0);
  await entry.getByText('Edit wording').click();
  await entry.getByLabel('Position').fill('My own title');
  await editor.getByRole('button', { name: 'Save' }).click();
  await expect(editor.getByTestId('save-status')).toContainText('Saved as revision 2.');
  // Once saved, clearing it would need the deleted source.
  await expect(entry.getByRole('button', { name: 'Reset Position' })).toHaveAttribute(
    'aria-disabled',
    'true'
  );
  guards.assertClean();
});

test('a save refused for a changed profile lists it, keeps the draft and saves again', async ({
  page
}, testInfo) => {
  const guards = await guard(page);
  const member = await setUp(page, name(testInfo.project.name, 'c'));
  await member.change({ position: 'Principal Engineer' });
  await member.edit();

  const editor = page.getByTestId('resume-editor');
  await editor.getByLabel('Title', { exact: true }).fill('Kept title');
  await editor.getByRole('button', { name: /^Take change/ }).click();
  await member.change({ position: 'Distinguished Engineer' });
  await editor.getByRole('button', { name: 'Save' }).click();

  const notice = editor.getByTestId('save-notice');
  await expect(notice).toContainText('Your profile changed');
  await expect(notice.getByRole('listitem')).toHaveText(
    'Work: Principal Engineer · Northwind Labs'
  );
  const conflicts = editor.getByTestId('profile-conflicts');
  await expect(conflicts).toContainText('Principal Engineer');
  await expect(conflicts).toContainText('Distinguished Engineer');
  await expect(editor.getByTestId('editor-entry')).toContainText('Changed on your profile');
  await expect(editor.getByLabel('Title', { exact: true })).toHaveValue('Kept title');
  const stored = await page.evaluate(() => Object.values({ ...localStorage }).join());
  expect(stored).toContain('"pending_request":null');

  await editor.getByRole('button', { name: 'Save' }).click();
  await expect(editor.getByTestId('save-status')).toContainText('Saved as revision 2.');
  await expect(conflicts).toHaveCount(0);
  guards.assertClean();
});

// Headings are not unique: the same position can be held twice.
test('lists two refused entries that share a heading', async ({ page }, testInfo) => {
  const guards = await guard(page);
  const member = await setUp(page, name(testInfo.project.name, 't'), 2);
  await member.changeEach({ summary: 'Moved on.' });
  await member.edit();

  const editor = page.getByTestId('resume-editor');
  await editor.getByRole('button', { name: 'Take All Changes' }).click();
  await member.changeEach({ summary: 'Moved on again.' });
  await editor.getByRole('button', { name: 'Save' }).click();

  await expect(editor.getByTestId('save-notice').getByRole('listitem')).toHaveCount(2);
  guards.assertClean();
});

// The profile loses a highlight after the editor took the entry and before the save lands.
test('a highlight deleted under a save is not dropped until the member says so', async ({
  page
}, testInfo) => {
  const guards = await guard(page);
  const member = await setUp(page, name(testInfo.project.name, 'd'));
  await member.change({ position: 'Principal Engineer' });
  await member.edit();

  const editor = page.getByTestId('resume-editor');
  await editor.getByRole('button', { name: /^Take change/ }).click();
  await editor.getByRole('textbox', { name: 'Highlight 1' }).fill('My own pipeline line');
  await member.change({
    position: 'Principal Engineer',
    highlights: [member.entry.data.highlights[1]]
  });
  const save = editor.getByRole('button', { name: 'Save' });
  await save.click();
  await expect(editor.getByTestId('save-notice')).toContainText('Your profile changed');

  const drops = editor.getByTestId('profile-drops');
  await expect(drops).toContainText('My own pipeline line');
  await expect(save).toHaveAttribute('aria-disabled', 'true');
  await expect(editor.getByTestId('save-status')).toContainText('deleted highlights');

  await drops.getByRole('button', { name: 'Drop Highlights' }).click();
  await expect(drops).toHaveCount(0);
  // Dropping is an edit like any other, so undoing it blocks the save again.
  await editor.getByRole('button', { name: 'Undo' }).click();
  await expect(save).toHaveAttribute('aria-disabled', 'true');
  await editor.getByRole('button', { name: 'Redo' }).click();
  await save.click();
  await expect(editor.getByTestId('save-status')).toContainText('Saved as revision 2.');
  guards.assertClean();
});

test('a renamed role with a deleted highlight names the new role in the warning', async ({
  page
}, testInfo) => {
  const guards = await guard(page);
  const member = await setUp(page, name(testInfo.project.name, 'r'));
  await member.change({ position: 'Principal Engineer' });
  await member.edit();

  const editor = page.getByTestId('resume-editor');
  await editor.getByRole('button', { name: /^Take change/ }).click();
  await editor.getByRole('textbox', { name: 'Highlight 1' }).fill('My own pipeline line');
  await member.change({
    position: 'Distinguished Engineer',
    highlights: [member.entry.data.highlights[1]]
  });
  await editor.getByRole('button', { name: 'Save' }).click();
  await expect(editor.getByTestId('save-notice')).toContainText('Your profile changed');
  await expect(editor.getByTestId('profile-drops')).toContainText('Distinguished Engineer');
  await expect(editor.getByTestId('profile-drops')).not.toContainText('Principal Engineer');
  guards.assertClean();
});

test('Download PDF exports nothing after a refused or held save', async ({ page }, testInfo) => {
  const guards = await guard(page);
  const member = await setUp(page, name(testInfo.project.name, 'x'));
  await member.change({ position: 'Principal Engineer' });
  await member.edit();
  const sent: unknown[] = [];
  await page.route('**/api/v1/documents/*/export', (route) => {
    sent.push(route.request().postDataJSON());
    return route.fulfill({
      json: { download_url: `${getBaseURL()}/dl/x.token`, expires_at: '2099-01-01T00:00:00Z' }
    });
  });
  await page.route('**/dl/*', (route) =>
    route.fulfill({ contentType: 'text/html', body: '<title>PDF</title>' })
  );

  const editor = page.getByTestId('resume-editor');
  await editor.getByRole('button', { name: /^Take change/ }).click();
  await editor.getByRole('textbox', { name: 'Highlight 1' }).fill('My own pipeline line');
  await member.change({
    position: 'Principal Engineer',
    highlights: [member.entry.data.highlights[1]]
  });
  const download = editor.getByRole('button', { name: 'Download PDF' });
  await download.click();
  await expect(editor.getByTestId('save-notice')).toContainText('Your profile changed');
  expect(sent).toEqual([]);

  await expect(editor.getByTestId('profile-drops')).toBeVisible();
  await expect(download).toHaveAttribute('aria-disabled', 'true');
  // aria-disabled, so the press still reaches the handler.
  await download.click({ force: true });
  await expect(editor.getByTestId('save-status')).toContainText('deleted highlights');
  expect(sent).toEqual([]);

  await editor.getByRole('button', { name: 'Drop Highlights' }).click();
  await download.click();
  await expect(page).toHaveURL(`${getBaseURL()}/dl/x.token`);
  expect(sent).toEqual([{ version: 2 }]);
  guards.assertClean();
});
