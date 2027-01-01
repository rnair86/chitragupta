import { expect, test, type Locator, type Page } from '@playwright/test';
import {
  attachBrowserGuards,
  enrollActiveMember,
  getBaseURL,
  memberHeaders,
  useDemoSession
} from './helpers.ts';
import type { SeededResume } from './seed-resume.ts';

// One at a time: the tests share a member, who has two preview slots.
test.describe.configure({ mode: 'default' });

const previewRoute = '**/api/v1/documents/preview';

const pageImage = (page: Page) => page.getByRole('img', { name: /^Page 1 of \d+$/ });
const titleInput = (page: Page) => page.locator('input[name=title]');
const headline = (page: Page) => page.locator('textarea[name=introduction-headline]');
const tab = (page: Page, name: 'Edit' | 'Preview') =>
  page.getByRole('group', { name: 'Editor view' }).getByRole('button', { name, exact: true });

function countPreviews(page: Page) {
  const sent: string[] = [];
  page.on('request', (request) => {
    if (new URL(request.url()).pathname === '/api/v1/documents/preview') sent.push(request.url());
  });
  return sent;
}

async function signInDemo(page: Page) {
  await useDemoSession(page);
}

// Nothing is saved, so the seeded resume stays as it was.
async function openSeeded(page: Page) {
  const seeded = JSON.parse(process.env.E2E_RESUME!) as SeededResume;
  await page.goto(`${getBaseURL()}/documents/${seeded.id}`);
  await page.getByTestId('edit-resume').click();
  await expect(page.getByTestId('resume-editor')).toBeVisible();
}

// Waits for the image to have been decoded, and returns where it came from.
async function renderedSource(page: Page, previous?: string) {
  const image = pageImage(page);
  // A real compile, which queues behind others when the whole suite runs.
  await expect(image).toBeVisible({ timeout: 15_000 });
  if (previous) await expect(image).not.toHaveAttribute('src', previous);
  await expect.poll(() => image.evaluate((el: HTMLImageElement) => el.naturalWidth)).toBeTruthy();
  const source = await image.getAttribute('src');
  expect(source).toMatch(/^blob:/);
  return source!;
}

const contentWidth = async (page: Page) =>
  (await page.locator('main.content').boundingBox())!.width;

async function proof(page: Page, name: string) {
  const dir = process.env.PROOF_DIR;
  if (dir && test.info().project.name === 'chromium') {
    await page.screenshot({ path: `${dir}/${name}.png` });
  }
}

test('the split editor previews edits through img and widens only while open', async ({ page }) => {
  await page.setViewportSize({ width: 1600, height: 900 });
  await signInDemo(page);
  const guards = await attachBrowserGuards(page, new URL(getBaseURL()).origin);
  const sent = countPreviews(page);

  await openSeeded(page);
  let source = await renderedSource(page);
  expect(sent).toHaveLength(1);
  expect(await contentWidth(page)).toBe(1440);
  await expect(tab(page, 'Preview')).toBeHidden();
  await expect(page.getByTestId('preview-count')).toContainText(/page/);
  // The SVG is never part of the page itself.
  await expect(page.locator('.paper svg, .paper object, .paper iframe')).toHaveCount(0);

  await page.getByRole('textbox', { name: 'Highlight 1' }).first().pressSequentially(' and more', {
    delay: 20
  });
  source = await renderedSource(page, source);
  expect(sent).toHaveLength(2);

  await page
    .getByRole('button', { name: /^Move .+ down$/ })
    .first()
    .click();
  source = await renderedSource(page, source);
  expect(sent).toHaveLength(3);
  await proof(page, 'split-light');

  await page.emulateMedia({ colorScheme: 'dark' });
  // Lets the theme's colour transition finish before the screenshot.
  await page.waitForTimeout(300);
  await expect(page.locator('.paper').first()).toHaveCSS('background-color', 'rgb(255, 255, 255)');
  await proof(page, 'split-dark');

  await page.getByRole('button', { name: 'Close', exact: true }).click();
  await expect(page.getByTestId('resume-editor')).toBeHidden();
  expect(await contentWidth(page)).toBe(1040);
  await page.getByTestId('edit-resume').click();
  await expect(pageImage(page)).toHaveAttribute('src', source);
  expect(await contentWidth(page)).toBe(1440);
  await page.waitForTimeout(600);
  expect(sent).toHaveLength(3);
  guards.assertClean();
});

test('a replaced page URL is revoked', async ({ page }) => {
  await signInDemo(page);
  await openSeeded(page);
  const first = await renderedSource(page);
  await headline(page).fill('Another headline');
  await renderedSource(page, first);
  expect(
    await page.evaluate(
      async (url) =>
        fetch(url).then(
          () => true,
          () => false
        ),
      first
    )
  ).toBe(false);
});

test('New Resume asks for a title before it previews', async ({ page }) => {
  await signInDemo(page);
  const sent = countPreviews(page);
  await page.goto(`${getBaseURL()}/documents/new`);
  await expect(page.getByText('Enter a title to preview.')).toBeVisible();
  await page.waitForTimeout(600);
  expect(sent).toHaveLength(0);

  await titleInput(page).fill('Preview me');
  await renderedSource(page);
  await expect(page.getByText('Enter a title to preview.')).toBeHidden();
  expect(sent).toHaveLength(1);
});

test.describe('narrow screens', () => {
  test.use({ viewport: { width: 390, height: 844 } });

  test('Edit and Preview tabs keep the edits', async ({ page }) => {
    await signInDemo(page);
    const guards = await attachBrowserGuards(page, new URL(getBaseURL()).origin);
    await openSeeded(page);
    await expect(headline(page)).toBeVisible();
    await expect(pageImage(page)).toBeHidden();
    for (const name of ['Edit', 'Preview'] as const) {
      const box = (await tab(page, name).boundingBox())!;
      expect(box.width).toBeGreaterThanOrEqual(44);
      expect(box.height).toBeGreaterThanOrEqual(44);
    }

    // The pane is hidden, so this waits on the image's source alone.
    await expect(pageImage(page)).toHaveCount(0);
    const image = page.locator('.paper img').first();
    await expect(image).toHaveAttribute('src', /^blob:/);
    const before = (await image.getAttribute('src'))!;
    await headline(page).fill('Edited on a phone');
    await expect(image).not.toHaveAttribute('src', before);
    await proof(page, 'mobile-edit');

    await tab(page, 'Preview').click();
    await expect(headline(page)).toBeHidden();
    await renderedSource(page, before);
    await expect(page.getByTestId('preview-count')).not.toContainText('Updating');
    await proof(page, 'mobile-preview');
    // The tabs stay under the top bar however far the page is scrolled.
    await page.mouse.wheel(0, 600);
    const bar = (await page.locator('.topbar').boundingBox())!;
    const tabs = (await page.getByRole('group', { name: 'Editor view' }).boundingBox())!;
    expect(tabs.y).toBeGreaterThanOrEqual(bar.y + bar.height - 1);

    await tab(page, 'Edit').click();
    await expect(headline(page)).toHaveValue('Edited on a phone');
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
      390
    );
    guards.assertClean();
  });
});

for (const [status, code] of [
  [503, 'busy'],
  [500, 'render_failed']
] as const) {
  test(`a ${code} preview keeps the last pages until Retry`, async ({ page }) => {
    await signInDemo(page);
    await openSeeded(page);
    const good = await renderedSource(page);

    await page.route(previewRoute, (route) =>
      route.fulfill({ status, json: { code, message: 'The document could not be rendered' } })
    );
    await headline(page).fill('Kept while failing');
    const notice = page.getByTestId('preview-notice');
    await expect(notice).toContainText('Preview is out of date');
    await expect(pageImage(page)).toHaveAttribute('src', good);
    await proof(page, `error-${code}`);

    await page.unroute(previewRoute);
    await notice.getByRole('button', { name: 'Retry Preview' }).click();
    await renderedSource(page, good);
    await expect(notice).toBeHidden();
    await expect(headline(page)).toHaveValue('Kept while failing');
  });
}

test('a member refusal on preview reloads the page', async ({ page }) => {
  await signInDemo(page);
  await openSeeded(page);
  await renderedSource(page);
  await page.route(
    previewRoute,
    (route) =>
      route.fulfill({
        status: 409,
        json: { code: 'conflict', message: 'account', details: [{ field: 'member' }] }
      }),
    { times: 1 }
  );
  const reloaded = page.waitForEvent('load');
  await headline(page).fill('Refused');
  await reloaded;
  await expect(page.getByTestId('edit-resume')).toBeVisible();
  await expect(page.getByTestId('resume-editor')).toHaveCount(0);
});

test('a stored PDF from an older toolchain is noted and still offered', async ({ page }) => {
  await signInDemo(page);
  const seeded = JSON.parse(process.env.E2E_RESUME!) as SeededResume;
  await page.route(`**/api/v1/documents/${seeded.id}`, async (route) => {
    const response = await route.fetch();
    const view = (await response.json()) as { revision: { toolchain_stale: boolean } };
    view.revision.toolchain_stale = true;
    await route.fulfill({ response, json: view });
  });
  await page.goto(`${getBaseURL()}/documents/${seeded.id}`);

  await expect(page.getByTestId('toolchain-stale')).toContainText('older renderer or fonts');
  await expect(page.getByTestId('download-pdf')).toBeEnabled();
  await proof(page, 'toolchain-stale');
});

// A member of its own, so the profile it changes is nobody else's.
test('a profile change under the draft keeps the pages, and Retry previews it', async ({
  page
}) => {
  const username = `preview${Date.now() % 1e9}`;
  await enrollActiveMember(page, getBaseURL(), username, 'preview-test-password-1');
  const saveBasics = async (expected_version: number, name: string) => {
    const response = await page.request.put(`${getBaseURL()}/api/v1/profile/basics`, {
      headers: await memberHeaders(page),
      data: {
        expected_version,
        name,
        title: 'Engineer',
        email: '',
        phone: '',
        location: {},
        links: [],
        summary_variants: [],
        custom: {}
      }
    });
    expect(response.status()).toBe(200);
  };
  await saveBasics(0, 'First Name');

  await page.goto(`${getBaseURL()}/documents/new`);
  await titleInput(page).fill('Conflicted');
  const good = await renderedSource(page);

  await saveBasics(1, 'Second Name');
  await page.locator('input[name=company]').fill('Acme');
  const notice = page.getByTestId('preview-notice');
  await expect(notice).toContainText('Your profile changed');
  await expect(notice).toContainText('Contact details');
  await expect(pageImage(page)).toHaveAttribute('src', good);
  await expect(page.getByText('Nothing was saved')).toHaveCount(0);
  await proof(page, 'source-conflict');

  await notice.getByRole('button', { name: 'Retry Preview' }).click();
  await renderedSource(page, good);
  await expect(notice).toBeHidden();
  await expect(page.locator('input[name=company]')).toHaveValue('Acme');
});

const panel = (page: Page) => page.getByTestId('theme-panel');
const control = (page: Page, id: string) => page.locator(`#theme-${id}`);
const resetButton = (page: Page, name: string) =>
  panel(page).getByRole('button', { name: `Reset ${name}`, exact: true });
const openTheme = (page: Page) => panel(page).locator('summary').click();

// A number or color box takes what was typed once the member leaves it.
async function enter(page: Page, id: string, value: string) {
  await control(page, id).fill(value);
  await control(page, id).blur();
}

type Revision = { revision: { version: number; theme_overrides: unknown } };

async function latestRevision(page: Page, documentId: string) {
  const response = await page.request.get(`${getBaseURL()}/api/v1/documents/${documentId}`, {
    headers: await memberHeaders(page)
  });
  expect(response.status()).toBe(200);
  return ((await response.json()) as Revision).revision;
}

async function saveRevision(page: Page, version: number) {
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(page.getByTestId('save-status')).toContainText(`revision ${version}`);
}

// A member of its own, so what it saves is nobody else's.
async function newThemeMember(page: Page) {
  const username = `theme${test.info().project.name.slice(0, 1)}${Date.now() % 1e9}`;
  await enrollActiveMember(page, getBaseURL(), username, 'theme-test-password-1');
  const response = await page.request.put(`${getBaseURL()}/api/v1/profile/basics`, {
    headers: await memberHeaders(page),
    data: {
      expected_version: 0,
      name: 'Theme Member',
      title: 'Engineer',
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

test('theme controls preview, save, reset, and flag a removed font', async ({ page }) => {
  await page.setViewportSize({ width: 1600, height: 900 });
  await newThemeMember(page);
  const guards = await attachBrowserGuards(page, new URL(getBaseURL()).origin);

  await page.goto(`${getBaseURL()}/documents/new`);
  await titleInput(page).fill('Themed');
  let source = await renderedSource(page);
  await openTheme(page);
  await expect(control(page, 'colors-accent')).toHaveValue('#1f4e79');
  await expect(resetButton(page, 'accent color')).toHaveCount(0);

  const changes: [string, () => Promise<unknown>][] = [
    ['accent color', () => control(page, 'colors-accent').fill('#8B0000')],
    ['text color', () => panel(page).getByLabel('Text color picker').fill('#222244')],
    ['body font', () => control(page, 'fonts-body').selectOption('Lato')],
    ['heading font', () => control(page, 'fonts-heading').selectOption('Inter')],
    ['text size', () => enter(page, 'fonts-size_pt', '12')],
    ['top margin', () => enter(page, 'page-margins_mm-top', '30')],
    ['paper size', () => control(page, 'page-paper').selectOption('a4')]
  ];
  for (const [name, change] of changes) {
    await change();
    await expect(resetButton(page, name)).toBeVisible();
    source = await renderedSource(page, source);
  }
  // Nothing in this resume has a company to group, so the pages stay as they are.
  const grouped = page.waitForRequest(
    (request) =>
      request.url().endsWith('/api/v1/documents/preview') &&
      request.postDataJSON().theme_overrides.layout?.company_grouping === true
  );
  await control(page, 'layout-company_grouping').check();
  await grouped;
  await expect(control(page, 'colors-accent')).toHaveValue('#8b0000');

  // Out of range is held to the limit, and text that is no color is flagged and left out.
  await enter(page, 'page-margins_mm-left', '99');
  await expect(control(page, 'page-margins_mm-left')).toHaveValue('40');
  const colorError = panel(page).getByText('The last valid color is kept.');
  await enter(page, 'colors-accent', 'red');
  await expect(colorError).toBeVisible();
  // Reset replaces the text, so the error goes with it.
  await resetButton(page, 'accent color').click();
  await expect(control(page, 'colors-accent')).toHaveValue('#1f4e79');
  await expect(colorError).toHaveCount(0);
  await control(page, 'colors-accent').fill('#8b0000');
  await proof(page, 'theme-overridden');

  const chosen = {
    page: { paper: 'a4', margins_mm: { top: 30, left: 40 } },
    fonts: { body: 'Lato', heading: 'Inter', size_pt: 12 },
    colors: { text: '#222244', accent: '#8b0000' },
    layout: { company_grouping: true }
  };
  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await page.waitForURL(/\/documents\/[0-9a-f-]{36}$/);
  const documentId = new URL(page.url()).pathname.split('/').pop()!;
  expect((await latestRevision(page, documentId)).theme_overrides).toEqual(chosen);

  await page.reload();
  await page.getByTestId('edit-resume').click();
  await openTheme(page);
  await expect(control(page, 'fonts-body')).toHaveValue('Lato');
  await expect(control(page, 'page-margins_mm-top')).toHaveValue('30');
  await expect(control(page, 'layout-company_grouping')).toBeChecked();
  source = await renderedSource(page);

  await resetButton(page, 'accent color').click();
  await expect(control(page, 'colors-accent')).toHaveValue('#1f4e79');
  await expect(control(page, 'colors-accent')).toBeFocused();
  await renderedSource(page, source);
  await page.getByRole('button', { name: 'Undo', exact: true }).click();
  await expect(control(page, 'colors-accent')).toHaveValue('#8b0000');
  await page.getByRole('button', { name: 'Redo', exact: true }).click();
  await saveRevision(page, 2);
  const { accent, ...colors } = chosen.colors;
  expect(accent).toBeTruthy();
  expect((await latestRevision(page, documentId)).theme_overrides).toEqual({ ...chosen, colors });

  source = await renderedSource(page);
  await panel(page).getByRole('button', { name: 'Reset All Theme Overrides' }).click();
  await expect(control(page, 'fonts-body')).toHaveValue('Source Sans 3');
  await expect(control(page, 'page-paper')).toHaveValue('us-letter');
  await expect(control(page, 'layout-company_grouping')).not.toBeChecked();
  await renderedSource(page, source);
  const saved = page.waitForRequest((request) => request.url().endsWith('/revisions'));
  await saveRevision(page, 3);
  expect((await saved).postDataJSON().theme_overrides).toEqual({});
  expect((await latestRevision(page, documentId)).theme_overrides).toEqual({});
  await proof(page, 'theme-reset');

  await control(page, 'fonts-body').selectOption('Lato');
  await saveRevision(page, 4);
  await page.route('**/api/v1/fonts', async (route) => {
    const response = await route.fetch();
    const body = (await response.json()) as { fonts: { family: string }[] };
    await route.fulfill({
      response,
      json: { fonts: body.fonts.filter((font) => font.family !== 'Lato') }
    });
  });
  await page.reload();
  await page.getByTestId('edit-resume').click();
  // Flagged without the member opening anything.
  await expect(control(page, 'fonts-body')).toBeVisible();
  await expect(panel(page).getByText('Font unavailable')).toBeVisible();
  await expect(control(page, 'fonts-body')).toHaveAttribute('aria-invalid', 'true');
  await expect(control(page, 'fonts-body').locator('option:checked')).toHaveText(
    'Lato (unavailable)'
  );
  await titleInput(page).fill('Themed again');
  await control(page, 'fonts-body').scrollIntoViewIfNeeded();
  await proof(page, 'theme-unavailable-font');
  await control(page, 'fonts-body').selectOption('Inter');
  await expect(panel(page).getByText('Font unavailable')).toHaveCount(0);
  await expect(titleInput(page)).toHaveValue('Themed again');
  guards.assertClean();
});

test('theme controls fit a phone with 44px targets', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await signInDemo(page);
  await openSeeded(page);
  await openTheme(page);
  await control(page, 'colors-accent').fill('#8b0000');
  const targets = panel(page).locator(
    'summary, select, input:not([type=checkbox]), button, label.group-label'
  );
  const boxes = await targets.evaluateAll((elements) =>
    elements.map((element) => {
      const { width, height } = element.getBoundingClientRect();
      return { name: element.outerHTML.slice(0, 80), width, height };
    })
  );
  expect(boxes.length).toBeGreaterThan(14);
  expect(boxes.filter(({ width, height }) => width < 44 || height < 44)).toEqual([]);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
  await panel(page).scrollIntoViewIfNeeded();
  await proof(page, 'theme-mobile');
});

// A fresh member with two work entries and a saved resume, so the journey can reorder an entry
// without touching the shared demo profile or seeded resume.
async function freshMemberResume(page: Page, label: string) {
  const baseURL = getBaseURL();
  const username = `journey${label.slice(-1)}${Date.now() % 1e9}`.toLowerCase();
  await enrollActiveMember(page, baseURL, username, 'journey-test-password-1');
  const headers = await memberHeaders(page);
  const profileResponse = await page.request.get(`${baseURL}/api/v1/profile`, { headers });
  expect(profileResponse.status()).toBe(200);
  const profile = (await profileResponse.json()) as {
    basics: { version: number };
    sections: { id: string; slug: string }[];
  };
  const basics = await page.request.put(`${baseURL}/api/v1/profile/basics`, {
    headers,
    data: {
      expected_version: profile.basics.version,
      name: 'Journey Member',
      title: 'Staff Engineer',
      email: 'journey@example.test',
      phone: '',
      location: {},
      links: [],
      summary_variants: [],
      custom: {}
    }
  });
  expect(basics.status()).toBe(200);
  const work = profile.sections.find((section) => section.slug === 'work');
  expect(work).toBeDefined();
  for (const entry of [
    {
      name: 'Northstar Labs',
      position: 'Staff Engineer',
      startDate: '2021',
      highlights: [{ text: 'Built reliable data tools.' }]
    },
    {
      name: 'Acme Corp',
      position: 'Senior Engineer',
      startDate: '2018',
      endDate: '2021',
      highlights: [{ text: 'Led platform migrations.' }]
    }
  ]) {
    const added = await page.request.post(
      `${baseURL}/api/v1/profile/sections/${work!.id}/entries`,
      { headers, data: { data: entry } }
    );
    expect(added.status()).toBe(201);
  }
  const title = `${label} resume ${Date.now()}`;
  await page.goto(`${baseURL}/documents/new`);
  const editor = page.getByTestId('resume-editor');
  await expect(editor).toBeVisible();
  await editor.locator('input[name=title]').fill(title);
  await editor.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(page).toHaveURL(/\/documents\/[0-9a-f-]{36}$/);
  await expect(editor).toBeHidden();
  await expect(page.getByTestId('edit-resume')).toBeVisible();
  return { id: new URL(page.url()).pathname.split('/').pop()!, title };
}

async function expectEditorHitTargets(scope: Locator) {
  const boxes = await scope
    .locator(
      'button, a, summary, select, textarea, input:not([type=checkbox]), .check-row, .pick, label.group-label'
    )
    .evaluateAll((elements) =>
      elements
        .filter((element) => element.getClientRects().length > 0)
        .map((element) => {
          const { width, height } = element.getBoundingClientRect();
          return { name: element.outerHTML.slice(0, 100), width, height };
        })
    );
  expect(boxes.length).toBeGreaterThan(20);
  expect(boxes.filter(({ width, height }) => width < 44 || height < 44)).toEqual([]);
}

for (const viewport of [
  { name: 'desktop', width: 1600, height: 900 },
  { name: 'mobile', width: 390, height: 844 }
] as const) {
  test(`the full tailoring journey works with preview (${viewport.name})`, async ({ page }) => {
    test.setTimeout(90_000);
    await page.setViewportSize({ width: viewport.width, height: viewport.height });
    const doc = await freshMemberResume(page, `Journey ${viewport.name}`);
    const guards = await attachBrowserGuards(page, new URL(getBaseURL()).origin);
    await page.getByTestId('edit-resume').click();
    const editor = page.getByTestId('resume-editor');
    await expect(editor).toBeVisible();
    const previewImage = page.locator('.preview .paper img').first();
    await expect(previewImage).toHaveAttribute('src', /^blob:/);
    await expect
      .poll(() => previewImage.evaluate((el: HTMLImageElement) => el.naturalWidth))
      .toBeTruthy();
    let source = (await previewImage.getAttribute('src'))!;

    const originalTitle = await titleInput(page).inputValue();
    const highlight = page.getByRole('textbox', { name: 'Highlight 1' }).first();
    const originalHighlight = await highlight.inputValue();
    const editedHighlight = `${originalHighlight} Led the migration.`;
    const highlightId = await highlight.getAttribute('id');
    expect(highlightId).toBeTruthy();
    const editedField = page.locator(`#${highlightId}`);
    await highlight.fill(editedHighlight);
    await expect(previewImage).not.toHaveAttribute('src', source);
    await expect
      .poll(() => previewImage.evaluate((el: HTMLImageElement) => el.naturalWidth))
      .toBeTruthy();
    source = (await previewImage.getAttribute('src'))!;

    const entries = page.getByTestId('editor-entry');
    const labelsBefore = await entries.locator('.check-row.name').allInnerTexts();
    const moveDown = entries
      .locator('button[aria-label$=" down"]:not([aria-disabled="true"])')
      .first();
    await expect(moveDown).toBeVisible();
    await moveDown.click();
    await expect(previewImage).not.toHaveAttribute('src', source);
    await expect
      .poll(() => previewImage.evaluate((el: HTMLImageElement) => el.naturalWidth))
      .toBeTruthy();
    source = (await previewImage.getAttribute('src'))!;
    const labelsAfter = await entries.locator('.check-row.name').allInnerTexts();
    expect(labelsAfter).not.toEqual(labelsBefore);

    if (viewport.name === 'mobile') {
      await expect(pageImage(page)).toBeHidden();
      await tab(page, 'Preview').click();
      await expect(highlight).toBeHidden();
      await renderedSource(page);
      await expect(pageImage(page)).toBeVisible();
      await tab(page, 'Edit').click();
      await expect(editedField).toHaveValue(editedHighlight);
      await expect(titleInput(page)).toHaveValue(originalTitle);
    } else {
      await expect(tab(page, 'Preview')).toBeHidden();
      await expect(highlight).toBeVisible();
    }

    await openTheme(page);
    await control(page, 'colors-accent').fill('#8b0000');
    await expect(previewImage).not.toHaveAttribute('src', source);
    await expect
      .poll(() => previewImage.evaluate((el: HTMLImageElement) => el.naturalWidth))
      .toBeTruthy();
    await expect(resetButton(page, 'accent color')).toBeVisible();
    await expectEditorHitTargets(editor);

    if (viewport.name === 'mobile') {
      await tab(page, 'Preview').click();
      await expect(pageImage(page)).toBeVisible();
    }
    await page.emulateMedia({ colorScheme: 'light' });
    await page.waitForTimeout(250);
    await expect(page.locator('html')).not.toHaveAttribute('data-theme');
    await expect(page.locator('.preview .paper').first()).toHaveCSS(
      'background-color',
      'rgb(255, 255, 255)'
    );
    const lightChrome = await page
      .locator('.topbar')
      .evaluate((el) => getComputedStyle(el).backgroundColor);
    await proof(page, `journey-${viewport.name}-light`);
    await page.emulateMedia({ colorScheme: 'dark' });
    await page.waitForTimeout(300);
    await expect(page.locator('html')).not.toHaveAttribute('data-theme');
    await expect(page.locator('.preview .paper').first()).toHaveCSS(
      'background-color',
      'rgb(255, 255, 255)'
    );
    const darkChrome = await page
      .locator('.topbar')
      .evaluate((el) => getComputedStyle(el).backgroundColor);
    expect(darkChrome).not.toBe(lightChrome);
    await proof(page, `journey-${viewport.name}-dark`);
    await page.emulateMedia({ colorScheme: 'light' });
    await page.waitForTimeout(250);

    if (viewport.name === 'mobile') {
      await tab(page, 'Edit').click();
      await expect(editedField).toHaveValue(editedHighlight);
    }
    const scrollWidth = await page.evaluate(() => document.documentElement.scrollWidth);
    expect(scrollWidth).toBeLessThanOrEqual(viewport.width);

    const save = page.getByRole('button', { name: 'Save', exact: true });
    await expect(save).toBeEnabled();
    await save.click();
    await expect(page.getByTestId('save-status')).toContainText('revision 2');
    const savedResponse = await page.request.get(`${getBaseURL()}/api/v1/documents/${doc.id}`, {
      headers: await memberHeaders(page)
    });
    expect(savedResponse.status()).toBe(200);
    const savedView = (await savedResponse.json()) as {
      revision: { version: number; content: unknown; theme_overrides: unknown };
    };
    expect(savedView.revision.version).toBe(2);
    expect(JSON.stringify(savedView.revision.content)).toContain('Led the migration.');
    expect(savedView.revision.theme_overrides).toEqual({ colors: { accent: '#8b0000' } });

    const exportURL = `/api/v1/documents/${doc.id}/export`;
    const exported = page.waitForResponse(
      (r) => r.url().endsWith(exportURL) && r.request().method() === 'POST'
    );
    const download = page.waitForRequest(
      (r) => new URL(r.url()).pathname.startsWith('/dl/') && r.isNavigationRequest()
    );
    const served = page.waitForResponse((r) => new URL(r.url()).pathname.startsWith('/dl/'));
    await editor.getByRole('button', { name: 'Download PDF', exact: true }).click();
    const exportedResponse = await exported;
    expect(exportedResponse.status(), await exportedResponse.text()).toBe(200);
    expect(exportedResponse.request().postDataJSON()).toEqual({ version: 2 });
    const link = (await exportedResponse.json()) as { download_url: string };
    const request = await download;
    expect(request.url()).toBe(link.download_url);
    const pdf = await served;
    expect(pdf.status()).toBe(200);
    expect(pdf.headers()['content-type']).toBe('application/pdf');
    const fetched = await page.request.get(link.download_url);
    expect(fetched.status()).toBe(200);
    const bytes = await fetched.body();
    expect(bytes.subarray(0, 5).toString('latin1')).toBe('%PDF-');
    guards.assertClean();
  });
}
