import { expect, test, type Locator, type Page } from '@playwright/test';
import {
  attachBrowserGuards,
  enrollActiveMember,
  getBaseURL,
  memberHeaders,
  waitForTransitions
} from './helpers.ts';

const uniqueName = (projectName: string) =>
  `s${projectName.slice(0, 3)}${Date.now().toString(36)}${Math.random().toString(36).slice(2, 6)}`;

async function openMember(page: Page, projectName: string, allowed: RegExp[] = []) {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: [/status of 401/, ...allowed]
  });
  await page.setViewportSize({ width: 390, height: 844 });
  await enrollActiveMember(page, baseURL, uniqueName(projectName), 'section-member-pass-1');
  await expect(page.getByTestId('profile-basics')).toBeVisible();
  return { baseURL, guards };
}

const card = (page: Page, slug: string) => page.locator(`[data-section-slug="${slug}"]`);

// The section's actions sit in a popover, which stays open only across reorders.
async function openMenu(section: Locator) {
  await section.getByRole('button', { name: /^Actions for section / }).click();
}

async function addSection(page: Page, title: string) {
  await page.getByRole('button', { name: 'Add Section' }).click();
  await page.getByLabel('Section title').fill(title);
  await page.getByRole('button', { name: 'Create Section' }).click();
}

async function expectTouchTarget(locator: Locator) {
  await waitForTransitions(locator);
  const box = await locator.boundingBox();
  expect(box).not.toBeNull();
  expect(box!.width).toBeGreaterThanOrEqual(44);
  expect(box!.height).toBeGreaterThanOrEqual(44);
}

async function apiAddSection(page: Page, title: string) {
  const response = await page.request.post(`${getBaseURL()}/api/v1/profile/sections`, {
    headers: await memberHeaders(page),
    data: { title }
  });
  expect(response.status()).toBe(201);
  return (await response.json()) as { id: string; slug: string; version: number };
}

async function apiRenameSection(
  page: Page,
  section: { id: string; version: number },
  title: string
) {
  const response = await page.request.put(`${getBaseURL()}/api/v1/profile/sections/${section.id}`, {
    headers: await memberHeaders(page),
    data: { expected_version: section.version, title, is_hidden: false }
  });
  expect(response.status()).toBe(200);
}

test('a member manages a custom section and its entries on a phone over plain HTTP', async ({
  page
}, testInfo) => {
  const { guards } = await openMember(page, testInfo.project.name);
  const talks = card(page, 'conference-talks');

  const addButton = page.getByRole('button', { name: 'Add Section' });
  await expectTouchTarget(addButton);
  await addSection(page, 'Conference Talks');
  await expect(talks.getByRole('heading', { level: 2 })).toHaveText('Conference Talks');
  await expect(talks.getByTestId('section-status')).toHaveText('Section added.');
  await expect(talks.getByRole('button', { name: 'Add Conference Talks entry' })).toBeFocused();

  await expectTouchTarget(
    talks.getByRole('button', { name: 'Actions for section Conference Talks' })
  );
  await openMenu(talks);
  for (const name of ['Rename', 'Hide', 'Delete']) {
    await expectTouchTarget(
      talks.getByRole('button', { name: `${name} section Conference Talks` })
    );
  }
  await page.keyboard.press('Escape');

  // Add, edit and delete an entry, reloading after each write.
  await talks.getByRole('button', { name: 'Add Conference Talks entry' }).click();
  await talks.getByRole('textbox', { name: 'Title', exact: true }).fill('Pipelines on a Budget');
  await talks.getByRole('button', { name: 'Add Entry', exact: true }).click();
  await expect(talks.getByTestId('entry-row')).toContainText('Pipelines on a Budget');
  await page.reload();
  await expect(talks.getByTestId('entry-row')).toContainText('Pipelines on a Budget');

  await talks.getByRole('button', { name: 'Edit Pipelines on a Budget' }).click();
  await talks
    .getByRole('textbox', { name: 'Title', exact: true })
    .fill('Pipelines on a Shoestring');
  await talks.getByRole('button', { name: 'Save Entry' }).click();
  await expect(talks.getByTestId('entry-row')).toContainText('Pipelines on a Shoestring');
  await page.reload();
  await expect(talks.getByTestId('entry-row')).toContainText('Pipelines on a Shoestring');

  // A section with entries explains why it cannot be deleted yet.
  const dialog = page.getByTestId('section-delete-dialog');
  await openMenu(talks);
  await talks.getByRole('button', { name: 'Delete section Conference Talks' }).click();
  await expect(dialog).toContainText('Remove the 1 entry in Conference Talks first');
  await expect(dialog.getByRole('button', { name: 'Delete Section' })).toHaveCount(0);
  await dialog.getByRole('button', { name: 'Close' }).click();
  await expect(dialog).toHaveCount(0);

  // A hidden section is labelled and still editable.
  await openMenu(talks);
  await talks.getByRole('button', { name: 'Hide section Conference Talks' }).click();
  await expect(talks.getByTestId('section-hidden')).toHaveText('Hidden');
  // The title keeps one line beside the menu button.
  const titleLines = await talks
    .getByRole('heading', { level: 2 })
    .evaluate(
      (el) => el.getBoundingClientRect().height / parseFloat(getComputedStyle(el).lineHeight)
    );
  expect(Math.round(titleLines)).toBe(1);
  await page.reload();
  await expect(talks.getByTestId('section-hidden')).toHaveText('Hidden');
  await talks.getByRole('button', { name: 'Delete Pipelines on a Shoestring' }).click();
  await page.getByRole('button', { name: 'Delete Entry' }).click();
  await expect(talks.getByTestId('entry-row')).toHaveCount(0);
  await page.reload();
  await expect(talks.getByTestId('entry-row')).toHaveCount(0);
  await openMenu(talks);
  await talks.getByRole('button', { name: 'Show section Conference Talks' }).click();
  await expect(talks.getByTestId('section-status')).toHaveText('Section shown.');
  await expect(talks.getByTestId('section-hidden')).toHaveCount(0);

  // Rename, then delete the empty section. The title is printed as text.
  await openMenu(talks);
  await talks.getByRole('button', { name: 'Rename section Conference Talks' }).click();
  await expect(talks.getByLabel('Section title')).toBeFocused();
  await expect(talks.getByLabel('Section title')).toHaveValue('Conference Talks');
  await talks.getByLabel('Section title').fill('<b>Talks</b>');
  await talks.getByRole('button', { name: 'Save Title' }).click();
  await expect(talks.getByRole('heading', { level: 2 })).toHaveText('<b>Talks</b>');
  await expect(talks.getByTestId('section-status')).toHaveText('Section renamed.');
  await page.reload();
  await expect(talks.getByRole('heading', { level: 2 })).toHaveText('<b>Talks</b>');

  await openMenu(talks);
  await talks.getByRole('button', { name: 'Delete section <b>Talks</b>' }).click();
  await expect(dialog.getByRole('button', { name: 'Keep Section' })).toBeFocused();
  await expectTouchTarget(dialog.getByRole('button', { name: 'Delete Section' }));
  await dialog.getByRole('button', { name: 'Delete Section' }).click();
  await expect(talks).toHaveCount(0);
  await expect(page.getByTestId('section-list-status')).toHaveText('Section deleted.');
  await expect(addButton).toBeFocused();
  await page.reload();
  await expect(page.getByTestId('profile-section')).toHaveCount(10);
  await expect(talks).toHaveCount(0);

  // Standard sections offer rename and hide, never delete.
  const work = card(page, 'work');
  await openMenu(work);
  await expect(work.getByRole('button', { name: 'Hide section Work' })).toBeVisible();
  await expect(page.getByRole('button', { name: /^Delete section / })).toHaveCount(0);

  const overflow = await page.evaluate(
    () => document.documentElement.scrollWidth - window.innerWidth
  );
  expect(overflow).toBeLessThanOrEqual(0);
  guards.assertClean();
});

test('a stale section write keeps the typed title and offers a reload', async ({
  page
}, testInfo) => {
  const { guards } = await openMember(page, testInfo.project.name, [/status of (404|409)/]);
  const section = await apiAddSection(page, 'Talks');
  await page.reload();
  const talks = card(page, 'talks');

  await openMenu(talks);
  await talks.getByRole('button', { name: 'Rename section Talks' }).click();
  await talks.getByLabel('Section title').fill('My typed title');
  await apiRenameSection(page, section, 'Renamed elsewhere');
  await talks.getByRole('button', { name: 'Save Title' }).click();
  await expect(talks.getByTestId('section-problem')).toContainText(
    'This section changed elsewhere. Reload to continue.'
  );
  await expect(talks.getByLabel('Section title')).toHaveValue('My typed title');
  await talks.getByRole('button', { name: 'Reload Latest' }).click();
  await expect(talks.getByLabel('Section title')).toHaveValue('Renamed elsewhere');
  await expect(talks.getByTestId('section-problem')).toHaveCount(0);
  await talks.getByRole('button', { name: 'Cancel' }).click();

  // Hide and delete refuse a stale copy too.
  await apiRenameSection(page, { id: section.id, version: section.version + 1 }, 'Again');
  await openMenu(talks);
  await talks.getByRole('button', { name: 'Hide section Renamed elsewhere' }).click();
  await expect(talks.getByTestId('section-problem')).toContainText('changed elsewhere');
  await talks.getByRole('button', { name: 'Reload Latest' }).click();
  await expect(talks.getByRole('heading', { level: 2 })).toHaveText('Again');

  const dialog = page.getByTestId('section-delete-dialog');
  await apiRenameSection(page, { id: section.id, version: section.version + 2 }, 'Third');
  await openMenu(talks);
  await talks.getByRole('button', { name: 'Delete section Again' }).click();
  await dialog.getByRole('button', { name: 'Delete Section' }).click();
  await expect(dialog.getByRole('alert')).toContainText('changed elsewhere');
  await expect(dialog.getByRole('button', { name: 'Delete Section' })).toBeDisabled();
  await dialog.getByRole('button', { name: 'Reload Latest' }).click();
  await expect(dialog).toHaveCount(0);
  await expect(talks.getByRole('heading', { level: 2 })).toHaveText('Third');

  // Deleted elsewhere while a new entry is open: the page recovers instead of staying locked.
  await openMenu(talks);
  await talks.getByRole('button', { name: 'Rename section Third' }).click();
  await card(page, 'work').getByRole('button', { name: 'Add Work entry' }).click();
  const gone = await page.request.delete(
    `${getBaseURL()}/api/v1/profile/sections/${section.id}?expected_version=${section.version + 3}`,
    { headers: await memberHeaders(page) }
  );
  expect(gone.status()).toBe(204);
  await talks.getByRole('button', { name: 'Save Title' }).click();
  await talks.getByRole('button', { name: 'Reload Latest' }).click();
  await expect(talks).toHaveCount(0);
  await expect(page.getByTestId('section-list-status')).toHaveText('Third was deleted elsewhere.');
  await expect(page.getByTestId('entry-form')).toBeVisible();
  guards.assertClean();
});

test('a refused new section keeps the typed title', async ({ page }, testInfo) => {
  const { guards } = await openMember(page, testInfo.project.name, [/status of (400|409)/]);

  await page.getByRole('button', { name: 'Add Section' }).click();
  await page.getByRole('button', { name: 'Create Section' }).click();
  await expect(page.getByLabel('Section title')).toHaveAttribute('aria-invalid', 'true');
  await page.getByRole('button', { name: 'Cancel' }).click();
  await expect(page.getByRole('button', { name: 'Add Section' })).toBeFocused();

  // Ten standard sections already count towards the cap of 50.
  for (let i = 1; i <= 40; i++) await apiAddSection(page, `Extra ${i}`);
  await page.reload();
  await addSection(page, 'One too many');
  await expect(page.getByTestId('section-form')).toContainText(
    'A profile holds at most 50 sections.'
  );
  await expect(page.getByLabel('Section title')).toHaveValue('One too many');

  await page.route('**/api/v1/profile/sections', (route) =>
    route.fulfill({
      status: 409,
      json: { code: 'conflict', message: 'x', details: [{ field: 'member', message: 'x' }] }
    })
  );
  await page.getByRole('button', { name: 'Create Section' }).click();
  await expect(page.getByTestId('section-problem')).toContainText(
    'The active account could not be confirmed.'
  );
  await expect(page.getByLabel('Section title')).toHaveValue('One too many');
  guards.assertClean();
});

test('a saved section stays on screen when the refresh after it fails', async ({
  page
}, testInfo) => {
  const { guards } = await openMember(page, testInfo.project.name, [/status of 500/]);
  await page.route('**/api/v1/profile', (route) => route.fulfill({ status: 500, json: {} }));

  await addSection(page, 'Talks');
  await expect(page.getByTestId('profile-refresh-error')).toBeVisible();
  await expect(card(page, 'talks')).toHaveCount(1);
  guards.assertClean();
});

test('a long unbroken section title stays inside a phone screen', async ({ page }, testInfo) => {
  const { guards } = await openMember(page, testInfo.project.name);
  const title = 'A'.repeat(200);
  const section = await apiAddSection(page, title);
  await page.reload();
  const long = card(page, section.slug);
  const overflow = () =>
    page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
  await expect(long).toBeVisible();
  expect(await overflow()).toBeLessThanOrEqual(0);

  await long.getByRole('button', { name: `Add ${title} entry` }).click();
  await expect(long.getByTestId('entry-form')).toBeVisible();
  expect(await overflow()).toBeLessThanOrEqual(0);
  await long.getByRole('button', { name: 'Cancel' }).click();

  await openMenu(long);
  await long.getByRole('button', { name: `Delete section ${title}` }).click();
  const dialog = page.getByTestId('section-delete-dialog');
  await expect(dialog).toBeVisible();
  expect(await dialog.evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(0);
  await page.keyboard.press('Escape');

  // On the narrowest phones the long title must not squeeze the menu button.
  await page.setViewportSize({ width: 320, height: 844 });
  expect(await overflow()).toBeLessThanOrEqual(0);
  const trigger = long.getByRole('button', { name: `Actions for section ${title}` });
  await expectTouchTarget(trigger);
  expect((await trigger.locator('svg').boundingBox())!.width).toBeGreaterThanOrEqual(18);
  const [cardBox, headingBox] = [
    (await long.boundingBox())!,
    (await long.getByRole('heading', { level: 2 }).boundingBox())!
  ];
  expect(headingBox.x + headingBox.width).toBeLessThanOrEqual(cardBox.x + cardBox.width);
  guards.assertClean();
});

test('deleting a section that changed in another tab says what happened', async ({
  page
}, testInfo) => {
  const { guards } = await openMember(page, testInfo.project.name, [/status of (404|409)/]);
  const filled = await apiAddSection(page, 'Filled');
  const removed = await apiAddSection(page, 'Removed');
  await page.reload();
  const dialog = page.getByTestId('section-delete-dialog');

  // An open entry editor would be lost with its section.
  const talks = card(page, 'filled');
  await talks.getByRole('button', { name: 'Add Filled entry' }).click();
  await openMenu(talks);
  await expect(talks.getByRole('button', { name: 'Delete section Filled' })).toBeDisabled();
  await talks.getByRole('button', { name: 'Cancel' }).click();

  const entry = await page.request.post(
    `${getBaseURL()}/api/v1/profile/sections/${filled.id}/entries`,
    { headers: await memberHeaders(page), data: { data: { title: 'Added elsewhere' } } }
  );
  expect(entry.status()).toBe(201);
  await openMenu(talks);
  await talks.getByRole('button', { name: 'Delete section Filled' }).click();
  await dialog.getByRole('button', { name: 'Delete Section' }).click();
  await expect(dialog.getByRole('alert')).toContainText('This section still has entries.');
  await dialog.getByRole('button', { name: 'Reload Latest' }).click();
  await expect(dialog).toHaveCount(0);
  await expect(talks.getByTestId('entry-row')).toContainText('Added elsewhere');

  const gone = await page.request.delete(
    `${getBaseURL()}/api/v1/profile/sections/${removed.id}?expected_version=${removed.version}`,
    { headers: await memberHeaders(page) }
  );
  expect(gone.status()).toBe(204);
  await openMenu(card(page, 'removed'));
  await card(page, 'removed').getByRole('button', { name: 'Delete section Removed' }).click();
  await dialog.getByRole('button', { name: 'Delete Section' }).click();
  await expect(card(page, 'removed')).toHaveCount(0);
  await expect(page.getByTestId('section-list-status')).toHaveText(
    'That section was already deleted.'
  );
  guards.assertClean();
});

async function apiAddEntry(
  page: Page,
  sectionId: string,
  data: Record<string, unknown>,
  flags: Record<string, unknown> = {}
) {
  const response = await page.request.post(
    `${getBaseURL()}/api/v1/profile/sections/${sectionId}/entries`,
    { headers: await memberHeaders(page), data: { data, ...flags } }
  );
  expect(response.status()).toBe(201);
  return (await response.json()) as { id: string; version: number };
}

async function slugs(page: Page) {
  const cards = page.getByTestId('profile-section');
  // evaluateAll does not wait, so wait for the profile to render first.
  await expect(cards.first()).toBeVisible();
  return cards.evaluateAll((all) => all.map((c) => c.getAttribute('data-section-slug')));
}

test('a member reorders sections and entries with the keyboard on a phone', async ({
  page
}, testInfo) => {
  const { guards } = await openMember(page, testInfo.project.name);
  const section = await apiAddSection(page, 'Talks');
  const ids: string[] = [];
  for (const title of ['One', 'Two', 'Three', 'Four']) {
    ids.push((await apiAddEntry(page, section.id, { title })).id);
  }
  // Deleting the second entry leaves stored values 0, 2, 3, so a swap also renumbers rows.
  const gone = await page.request.delete(
    `${getBaseURL()}/api/v1/profile/entries/${ids[1]}?expected_version=1`,
    { headers: await memberHeaders(page) }
  );
  expect(gone.status()).toBe(204);
  await page.reload();

  const talks = card(page, 'talks');
  const names = talks.locator('.entry-name');
  const status = page.getByTestId('reorder-status');
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  await expect(names).toHaveText(['One', 'Three', 'Four']);
  await expect(button('Move One up')).toBeDisabled();
  await expect(button('Move Four down')).toBeDisabled();
  await expectTouchTarget(button('Move Three up'));
  await expectTouchTarget(button('Move Three down'));
  await openMenu(talks);
  await expectTouchTarget(button('Move section Talks up'));
  await expectTouchTarget(button('Move section Talks down'));
  await page.keyboard.press('Escape');

  // Reaching the top disables the pressed button, so focus moves to the row's other one.
  await button('Move Three up').focus();
  await page.keyboard.press('Enter');
  await expect(names).toHaveText(['Three', 'One', 'Four']);
  await expect(status).toHaveText('Three moved up, now 1 of 3.');
  await expect(button('Move Three down')).toBeFocused();
  await expect(button('Move Three up')).toBeDisabled();
  await page.keyboard.press('Enter');
  await expect(names).toHaveText(['One', 'Three', 'Four']);
  await expect(button('Move Three down')).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(names).toHaveText(['One', 'Four', 'Three']);
  await expect(button('Move Three up')).toBeFocused();
  await page.reload();
  await expect(names).toHaveText(['One', 'Four', 'Three']);

  const before = await slugs(page);
  expect(before.at(-1)).toBe('talks');
  await openMenu(card(page, 'work'));
  await expect(button(`Move section Work up`)).toBeDisabled();
  await page.keyboard.press('Escape');
  await openMenu(talks);
  await expect(button('Move section Talks down')).toBeDisabled();
  await button('Move section Talks up').focus();
  await page.keyboard.press('Enter');
  await expect(status).toHaveText('Talks section moved up, now 10 of 11.');
  await expect(button('Move section Talks up')).toBeFocused();
  const moved = [...before.slice(0, -2), 'talks', before.at(-2)];
  expect(await slugs(page)).toEqual(moved);
  await page.reload();
  expect(await slugs(page)).toEqual(moved);

  // An open editor holds a version that a move would make stale.
  await talks.getByRole('button', { name: 'Edit Four' }).click();
  await expect(button('Move One down')).toBeDisabled();
  await talks.getByRole('button', { name: 'Cancel' }).click();

  const overflow = await page.evaluate(
    () => document.documentElement.scrollWidth - window.innerWidth
  );
  expect(overflow).toBeLessThanOrEqual(0);
  guards.assertClean();
});

test('skill groups move among the groups shown beside them', async ({ page }, testInfo) => {
  const { guards } = await openMember(page, testInfo.project.name);
  const profile = await page.request.get(`${getBaseURL()}/api/v1/profile`, {
    headers: await memberHeaders(page)
  });
  const { sections } = (await profile.json()) as { sections: { id: string; slug: string }[] };
  const id = sections.find((s) => s.slug === 'skills')!.id;
  await apiAddEntry(page, id, { name: 'Alpha' });
  await apiAddEntry(page, id, { name: 'Star' }, { is_featured: true });
  await apiAddEntry(page, id, { name: 'Beta' });
  await page.reload();

  const names = card(page, 'skills').locator('.entry-name');
  const button = (name: string) => page.getByRole('button', { name, exact: true });
  await expect(names).toHaveText(['Star', 'Alpha', 'Beta']);
  await expect(button('Move Star down')).toBeDisabled();
  await expect(button('Move Alpha up')).toBeDisabled();
  await button('Move Beta up').click();
  await expect(names).toHaveText(['Star', 'Beta', 'Alpha']);
  await page.reload();
  await expect(names).toHaveText(['Star', 'Beta', 'Alpha']);
  guards.assertClean();
});

test('a reorder over a change made elsewhere moves nothing and offers a reload', async ({
  page
}, testInfo) => {
  const { guards } = await openMember(page, testInfo.project.name, [/status of 409/]);
  const section = await apiAddSection(page, 'Talks');
  await page.reload();
  const before = await slugs(page);
  const up = page.getByRole('button', { name: 'Move section Talks up', exact: true });

  await apiRenameSection(page, section, 'Renamed elsewhere');
  await openMenu(card(page, 'talks'));
  await up.click();
  const problem = page.getByTestId('reorder-problem');
  await expect(problem).toContainText('nothing moved. Reload to continue.');
  await expect(problem).toBeFocused();
  await expect(up).toBeHidden();
  expect(await slugs(page)).toEqual(before);
  await problem.getByRole('button', { name: 'Reload Latest' }).click();
  await expect(problem).toHaveCount(0);
  await expect(
    page.getByRole('button', { name: 'Move section Renamed elsewhere up', exact: true })
  ).toBeFocused();
  expect(await slugs(page)).toEqual(before);

  await page.route('**/api/v1/profile/section-order', (route) =>
    route.fulfill({
      status: 409,
      json: { code: 'conflict', message: 'x', details: [{ field: 'member', message: 'x' }] }
    })
  );
  await page.keyboard.press('Escape');
  await openMenu(card(page, 'talks'));
  await page
    .getByRole('button', { name: 'Move section Renamed elsewhere up', exact: true })
    .click();
  await expect(problem).toContainText('The active account could not be confirmed.');
  await expect(problem.getByRole('button', { name: 'Reload', exact: true })).toBeVisible();
  guards.assertClean();
});

test('a section can be renamed after moving it with the rename form open', async ({
  page
}, testInfo) => {
  const { guards } = await openMember(page, testInfo.project.name);
  await apiAddSection(page, 'Talks');
  await page.reload();
  const talks = card(page, 'talks');

  await openMenu(talks);
  await talks.getByRole('button', { name: 'Rename section Talks' }).click();
  await talks.getByLabel('Section title').fill('Conference Talks');
  await openMenu(talks);
  await page.getByRole('button', { name: 'Move section Talks up', exact: true }).click();
  await expect(page.getByTestId('reorder-status')).toContainText('moved up');
  await talks.getByRole('button', { name: 'Save Title' }).click();
  await expect(talks.getByTestId('section-status')).toHaveText('Section renamed.');
  guards.assertClean();
});

test('reloading after the moved entry was deleted elsewhere keeps focus in its section', async ({
  page
}, testInfo) => {
  const { guards } = await openMember(page, testInfo.project.name, [/status of (404|409)/]);
  const section = await apiAddSection(page, 'Talks');
  await apiAddEntry(page, section.id, { title: 'One' });
  const two = await apiAddEntry(page, section.id, { title: 'Two' });
  await page.reload();
  const talks = card(page, 'talks');
  await expect(talks.getByTestId('entry-row')).toHaveCount(2);
  const gone = await page.request.delete(
    `${getBaseURL()}/api/v1/profile/entries/${two.id}?expected_version=${two.version}`,
    { headers: await memberHeaders(page) }
  );
  expect(gone.status()).toBe(204);

  await page.getByRole('button', { name: 'Move Two up', exact: true }).click();
  await page.getByTestId('reorder-problem').getByRole('button', { name: 'Reload Latest' }).click();
  await expect(talks.getByTestId('section-status')).toHaveText('That entry was deleted elsewhere.');
  await expect(talks.getByRole('button', { name: 'Add Talks entry' })).toBeFocused();
  guards.assertClean();
});

test('section actions sit in a menu beside the title, apart from entry actions', async ({
  page
}, testInfo) => {
  const { guards } = await openMember(page, testInfo.project.name);
  const section = await apiAddSection(page, 'Talks');
  await apiAddEntry(page, section.id, { title: 'One' });
  await page.reload();
  const talks = card(page, 'talks');
  await expect(talks.getByTestId('entry-row')).toHaveCount(1);
  const trigger = talks.getByRole('button', { name: 'Actions for section Talks' });
  const add = talks.getByRole('button', { name: 'Add Talks entry' });
  const heading = talks.getByRole('heading', { level: 2 });
  const box = async (locator: Locator) => {
    await waitForTransitions(locator);
    return (await locator.boundingBox())!;
  };
  const focusOrder = () =>
    talks.getByRole('button').evaluateAll((all) => all.map((b) => b.getAttribute('aria-label')));
  const entryButtons = ['Move One up', 'Move One down', 'Edit One', 'Delete One'];

  await expectTouchTarget(trigger);
  await expectTouchTarget(add);
  await expect(talks.getByRole('button', { name: 'Rename section Talks' })).toBeHidden();
  await expect(talks.getByTestId('entry-row').getByRole('button', { name: /section/ })).toHaveCount(
    0
  );

  // Phone: the menu button shares the title's row and Add Entry takes the line below.
  await expect
    .poll(focusOrder)
    .toEqual(['Actions for section Talks', 'Add Talks entry', ...entryButtons]);
  expect((await box(trigger)).x).toBeGreaterThan((await box(heading)).x);
  expect((await box(add)).y).toBeGreaterThanOrEqual(
    (await box(trigger)).y + (await box(trigger)).height
  );
  expect((await box(add)).width).toBeGreaterThan((await box(talks)).width / 2);

  // The rename form sits under the title, above Add Entry.
  await openMenu(talks);
  await talks.getByRole('button', { name: 'Rename section Talks' }).click();
  expect((await box(talks.getByLabel('Section title'))).y).toBeLessThan((await box(add)).y);
  await talks.getByRole('button', { name: 'Cancel' }).click();
  await expect(trigger).toBeFocused();

  // Desktop: Add Entry then the menu button, on one row.
  await page.setViewportSize({ width: 1280, height: 844 });
  await expect
    .poll(focusOrder)
    .toEqual(['Add Talks entry', 'Actions for section Talks', ...entryButtons]);
  const [addBox, triggerBox] = [await box(add), await box(trigger)];
  expect(addBox.x + addBox.width).toBeLessThanOrEqual(triggerBox.x);
  expect(Math.abs(addBox.y - triggerBox.y)).toBeLessThan(4);

  // Keyboard: open, Tab through the actions in order, Escape returns to the button.
  await trigger.focus();
  await page.keyboard.press('Enter');
  for (const name of [
    'Rename section Talks',
    'Hide section Talks',
    'Move section Talks up',
    'Delete section Talks'
  ]) {
    await page.keyboard.press('Tab');
    // Move down is disabled on the last section, so Tab skips it.
    await expect(talks.getByRole('button', { name })).toBeFocused();
  }
  await page.keyboard.press('Escape');
  await expect(talks.getByRole('button', { name: 'Delete section Talks' })).toBeHidden();
  await expect(trigger).toBeFocused();

  // Clicking elsewhere closes the menu and returns focus to the button.
  await openMenu(talks);
  await page.locator('#profile-heading').click();
  await expect(talks.getByRole('button', { name: 'Delete section Talks' })).toBeHidden();
  await expect(trigger).toBeFocused();

  // Repeated moves keep the menu open.
  await openMenu(talks);
  const up = talks.getByRole('button', { name: 'Move section Talks up' });
  await up.click();
  await expect(page.getByTestId('reorder-status')).toHaveText(
    'Talks section moved up, now 10 of 11.'
  );
  await expect(up).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(page.getByTestId('reorder-status')).toHaveText(
    'Talks section moved up, now 9 of 11.'
  );
  await expect(up).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(up).toBeHidden();
  await expect(trigger).toBeFocused();

  // A click on another control closes the menu and leaves focus where the person put it.
  const projects = page.locator('[data-section-slug="projects"]');
  await openMenu(projects);
  await projects.getByRole('button', { name: 'Rename section Projects' }).click();
  const field = projects.getByLabel('Section title');
  await openMenu(talks);
  await field.click();
  await expect(talks.getByRole('button', { name: 'Rename section Talks' })).toBeHidden();
  await expect(field).toBeFocused();
  await projects.getByRole('button', { name: 'Cancel' }).click();

  // Shift+Tab from the first action back to the menu button leaves the menu open.
  await trigger.focus();
  await page.keyboard.press('Enter');
  await page.keyboard.press('Tab');
  await page.keyboard.press('Shift+Tab');
  await expect(trigger).toBeFocused();
  await expect(talks.getByRole('button', { name: 'Rename section Talks' })).toBeVisible();
  await page.keyboard.press('Escape');

  // Tabbing past the last action, or back past the menu button, closes the menu.
  const remove = talks.getByRole('button', { name: 'Delete section Talks' });
  await openMenu(talks);
  await remove.focus();
  await page.keyboard.press('Tab');
  await expect(remove).toBeHidden();
  await trigger.focus();
  await page.keyboard.press('Enter');
  await page.keyboard.press('Shift+Tab');
  await expect(remove).toBeHidden();

  const down = talks.getByRole('button', { name: 'Move section Talks down' });
  const moveWhileSaving = async (move: Locator, during: () => Promise<void>, moved: string) => {
    let release = () => {};
    const held = new Promise<void>((resolve) => (release = resolve));
    await page.route('**/api/v1/profile/section-order', async (route) => {
      await held;
      await route.continue();
    });
    await openMenu(talks);
    await move.click();
    await during();
    release();
    await expect(page.getByTestId('reorder-status')).toHaveText(
      `Talks section moved ${moved} of 11.`
    );
    await page.unroute('**/api/v1/profile/section-order');
  };

  // A menu dismissed while its move is saving stays closed, however it was dismissed.
  const dismissals = [
    () => page.keyboard.press('Escape'),
    () => page.locator('#profile-heading').click(),
    () => trigger.click()
  ];
  for (const [index, dismiss] of dismissals.entries()) {
    const dismissAndCheck = async () => {
      await dismiss();
      await expect(up).toBeHidden();
    };
    await moveWhileSaving(up, dismissAndCheck, `up, now ${8 - index}`);
    await expect(up).toBeHidden();
    await expect(trigger).toBeFocused();
  }

  // Moving down relocates the card itself, which takes focus off whatever is inside it.
  await moveWhileSaving(down, () => page.keyboard.press('Escape'), 'down, now 7');
  await expect(down).toBeHidden();
  await expect(trigger).toBeFocused();

  // Opening the menu again during the same save keeps it open.
  const reopen = async () => {
    await page.keyboard.press('Escape');
    await openMenu(talks);
  };
  await moveWhileSaving(down, reopen, 'down, now 8');
  await expect(down).toBeVisible();
  await expect(down).toBeFocused();
  await page.keyboard.press('Escape');

  // Narrowest phones: the menu stays on screen and nothing is squeezed.
  await page.setViewportSize({ width: 320, height: 844 });
  await openMenu(talks);
  const menu = await box(talks.locator('.section-menu'));
  expect(menu.x).toBeGreaterThanOrEqual(0);
  expect(menu.x + menu.width).toBeLessThanOrEqual(320);
  const overflow = await page.evaluate(
    () => document.documentElement.scrollWidth - window.innerWidth
  );
  expect(overflow).toBeLessThanOrEqual(0);
  // The entry actions wrap on the narrowest phones instead of squeezing their icons away.
  for (const name of ['Edit One', 'Delete One']) {
    const icon = talks.getByRole('button', { name }).locator('svg');
    expect((await icon.boundingBox())!.width).toBeGreaterThanOrEqual(16);
  }
  guards.assertClean();
});
