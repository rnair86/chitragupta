import { expect, test, type Locator, type Page } from '@playwright/test';
import {
  attachBrowserGuards,
  enrollActiveMember,
  getBaseURL,
  memberHeaders,
  useDemoSession,
  waitForTransitions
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

type PreviewCall = {
  draft_id: string;
  document_id?: string;
  base_version?: number;
  template_version?: number;
  title?: string;
  company?: string;
  role?: string;
  theme_overrides?: Record<string, unknown>;
  content: {
    basics: {
      refresh_contact: boolean;
      refresh_introduction: boolean;
      summary_variant_id?: string;
      headline_override?: string;
      summary_override?: string;
    };
    sections: {
      section_id: string;
      refresh_title: boolean;
      title_override?: string;
      entries: {
        entry_id: string;
        refresh: boolean;
        display_style?: string;
        is_featured?: boolean;
        field_overrides?: Record<string, string>;
        highlight_overrides?: { id: string; text: string }[];
      }[];
    }[];
  };
};

const previewTheme = (accent: string) => ({
  theme_version: 1,
  page: { paper: 'us-letter', margins_mm: { top: 15, right: 16, bottom: 15, left: 16 } },
  fonts: { body: 'Source Sans 3', heading: 'Source Sans 3', size_pt: 10.5 },
  colors: { text: '#1a1a1a', accent },
  layout: { company_grouping: false }
});

function previewAnswer(version: number, label: string, accent = '#1f4e79') {
  const svg = (text: string) =>
    `<svg xmlns="http://www.w3.org/2000/svg" width="612" height="792" viewBox="0 0 612 792">` +
    `<rect width="612" height="792" fill="#ffffff"/>` +
    `<rect x="48" y="48" width="516" height="80" fill="${accent}"/>` +
    `<text x="72" y="102" font-family="sans-serif" font-size="28" fill="#ffffff">${text}</text>` +
    `</svg>`;
  return {
    pages: [svg(`${label} page 1`), svg(`${label} page 2`)],
    page_count: 2,
    theme: previewTheme(accent),
    template: { id: 'template-1', builtin_key: 'resume-classic', name: 'Classic', version }
  };
}

// Copies the seeded resume for one test so saves never move the shared seeded document.
async function copySeeded(page: Page, label: string) {
  const baseURL = getBaseURL();
  const seeded = JSON.parse(process.env.E2E_RESUME!) as SeededResume;
  await useDemoSession(page, baseURL);
  const headers = await memberHeaders(page);
  const sourceResponse = await page.request.get(`${baseURL}/api/v1/documents/${seeded.id}`, {
    headers
  });
  expect(sourceResponse.status()).toBe(200);
  const source = (await sourceResponse.json()) as {
    document: { version: number };
    revision: {
      content: {
        sections: { section_id: string; entries: { entry_id: string }[] }[];
      };
    };
  };
  const title = `${label} ${Date.now()}-${Math.floor(Math.random() * 1e6)}`;
  const copied = await page.request.post(`${baseURL}/api/v1/documents/${seeded.id}/copy`, {
    headers: { Origin: new URL(baseURL).origin, ...headers },
    data: {
      request_key: `preview-${Date.now()}-${Math.random()}`,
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
  expect(copied.status()).toBe(201);
  const { document } = (await copied.json()) as {
    document: { id: string; version: number; title: string };
  };
  return document;
}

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

// The backend ships one built-in template version, so this simulates a newer version on reads.
async function simulateTemplateUpdate(page: Page, documentId: string) {
  let upgraded = false;
  const pattern = new RegExp(`/api/v1/documents/${documentId}(\\?.*)?$`);
  await page.route(pattern, async (route) => {
    if (route.request().method() !== 'GET') return route.fallback();
    const response = await route.fetch();
    if (response.status() !== 200) return route.fulfill({ response });
    const view = (await response.json()) as {
      document: { version: number; template: { version: number; latest_version: number } };
      revision: { version: number; template: { version: number } };
    };
    view.document.template.latest_version = 2;
    if (upgraded) {
      view.document.template.version = 2;
      if (view.revision.version === view.document.version) view.revision.template.version = 2;
    }
    await route.fulfill({ response, json: view });
  });
  return {
    markUpgraded() {
      upgraded = true;
    }
  };
}

function savedResumeRoute(page: Page, documentId: string, markUpgraded: () => void) {
  const pattern = new RegExp(`/api/v1/documents/${documentId}/revisions$`);
  const calls: Record<string, unknown>[] = [];
  return page
    .route(pattern, async (route) => {
      const body = route.request().postDataJSON() as Record<string, unknown>;
      calls.push(body);
      const rest = { ...body };
      delete rest.template_version;
      const response = await route.fetch({ postData: JSON.stringify(rest) });
      if (response.ok()) markUpgraded();
      await route.fulfill({ response });
    })
    .then(() => calls);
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

test('template update compares sequentially on one ephemeral draft id and opts in on save', async ({
  page
}) => {
  test.setTimeout(60_000);
  await page.setViewportSize({ width: 1600, height: 900 });
  const doc = await copySeeded(page, 'Template compare');
  const update = await simulateTemplateUpdate(page, doc.id);
  const guards = await attachBrowserGuards(page, new URL(getBaseURL()).origin, {
    // Loading each revoked blob URL is how the test confirms it was revoked.
    allowedConsoleErrors: [/Failed to load resource/]
  });
  const calls = await savedResumeRoute(page, doc.id, update.markUpgraded);

  const sent: PreviewCall[] = [];
  let releaseFirst!: () => void;
  const firstGate = new Promise<void>((resolve) => (releaseFirst = resolve));
  let firstArrived!: () => void;
  const firstReached = new Promise<void>((resolve) => (firstArrived = resolve));
  let firstDone = false;
  let secondBeforeFirstDone = false;
  await page.route(previewRoute, async (route) => {
    const body = route.request().postDataJSON() as PreviewCall;
    sent.push(body);
    if (body.template_version === 2) {
      if (!firstDone) secondBeforeFirstDone = true;
      await route.fulfill({ json: previewAnswer(2, 'Updated', '#8b0000') });
    } else {
      firstArrived();
      await firstGate;
      await route.fulfill({ json: previewAnswer(1, 'Current') });
      firstDone = true;
    }
  });

  await page.goto(`${getBaseURL()}/documents/${doc.id}`);
  const banner = page.getByTestId('template-update-banner');
  await expect(banner).toBeVisible();
  await expect(banner).toContainText('Update available');
  await expect(banner).toContainText('v2');
  await expect(page.getByTestId('compare-template-update')).toHaveText('Compare Update');
  await proof(page, 'template-update-banner');

  // Count every storage write from now on: an unedited read-only comparison must write nothing.
  await page.evaluate(() => {
    const holder = window as unknown as { __previewStorageWrites?: number };
    holder.__previewStorageWrites = 0;
    const original = Storage.prototype.setItem;
    Storage.prototype.setItem = function (this: Storage, key: string, value: string) {
      holder.__previewStorageWrites = (holder.__previewStorageWrites ?? 0) + 1;
      return original.call(this, key, value);
    };
  });

  await page.getByTestId('compare-template-update').click();
  await firstReached;
  const dialog = page.getByTestId('template-update-dialog');
  await expect(dialog).toBeVisible();
  await expect(page.getByTestId('use-template-update')).toBeDisabled();
  await page.waitForTimeout(150);
  expect(sent).toHaveLength(1);
  expect(sent[0].draft_id).toMatch(/^[0-9a-f]{32}$/);
  expect(sent[0].document_id).toBe(doc.id);
  expect(sent[0].base_version).toBe(1);
  expect(sent[0].template_version).toBeUndefined();
  releaseFirst();

  const currentImages = page.locator('[data-testid=template-current] .paper img');
  const updatedImages = page.locator('[data-testid=template-updated] .paper img');
  await expect(currentImages).toHaveCount(2);
  await expect(updatedImages).toHaveCount(2);
  for (const image of await currentImages.all()) {
    await expect.poll(() => image.evaluate((el: HTMLImageElement) => el.naturalWidth)).toBeTruthy();
    await expect(image).toHaveAttribute('src', /^blob:/);
  }
  for (const image of await updatedImages.all()) {
    await expect.poll(() => image.evaluate((el: HTMLImageElement) => el.naturalWidth)).toBeTruthy();
    await expect(image).toHaveAttribute('src', /^blob:/);
  }
  await expect(page.getByTestId('use-template-update')).toBeEnabled();
  await expect(dialog.locator('.paper svg, .paper object, .paper iframe')).toHaveCount(0);
  expect(secondBeforeFirstDone).toBe(false);
  expect(sent).toHaveLength(2);
  expect(sent[1].draft_id).toBe(sent[0].draft_id);
  expect(sent[1].template_version).toBe(2);
  expect(sent[1].content).toEqual(sent[0].content);

  await page.emulateMedia({ colorScheme: 'dark' });
  await expect(page.locator('[data-testid=template-current] .paper').first()).toHaveCSS(
    'background-color',
    'rgb(255, 255, 255)'
  );
  await page.waitForTimeout(250);
  await proof(page, 'template-compare');
  await page.emulateMedia({ colorScheme: 'light' });

  expect(
    await page.evaluate(
      () => (window as unknown as { __previewStorageWrites?: number }).__previewStorageWrites
    )
  ).toBe(0);
  expect(await page.evaluate(() => Object.keys(localStorage))).toEqual([]);

  const dialogBlobs = await dialog
    .locator('.paper img')
    .evaluateAll((images) => images.map((image) => image.getAttribute('src')!));
  expect(dialogBlobs).toHaveLength(4);
  await page.getByTestId('use-template-update').click();
  await expect(dialog).toHaveCount(0);
  await expect(page.getByTestId('resume-editor')).toBeVisible();
  await expect(page.getByTestId('template-update-selected')).toContainText('Template v2');
  await expect(page.getByTestId('template-update-banner')).toHaveCount(0);
  for (const url of dialogBlobs) {
    expect(
      await page.evaluate(
        (blobUrl) =>
          new Promise<boolean>((resolve) => {
            const image = new Image();
            image.onload = () => resolve(true);
            image.onerror = () => resolve(false);
            image.src = blobUrl;
          }),
        url
      )
    ).toBe(false);
  }

  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(page.getByTestId('save-status')).toContainText('revision 2');
  expect(calls).toHaveLength(1);
  expect(calls[0].template_version).toBe(2);

  await expect(page.getByTestId('template-update-selected')).toHaveCount(0);
  await page.getByRole('button', { name: 'Close', exact: true }).click();
  await expect(page.getByTestId('resume-editor')).toBeHidden();
  await expect(page.getByTestId('template-update-banner')).toHaveCount(0);

  await page.goto(`${getBaseURL()}/documents/${doc.id}?version=1`);
  await expect(page.getByTestId('older-revision')).toBeVisible();
  await expect(page.getByTestId('template-update-banner')).toHaveCount(0);
  guards.assertClean();
});

test('editor comparison pauses live preview, keeps unsaved edits and updates the default theme', async ({
  page
}) => {
  test.setTimeout(60_000);
  await page.setViewportSize({ width: 1600, height: 900 });
  const doc = await copySeeded(page, 'Template editor compare');
  const update = await simulateTemplateUpdate(page, doc.id);
  const guards = await attachBrowserGuards(page, new URL(getBaseURL()).origin);
  const calls = await savedResumeRoute(page, doc.id, update.markUpgraded);

  const sent: PreviewCall[] = [];
  page.on('request', (request) => {
    if (new URL(request.url()).pathname === '/api/v1/documents/preview') {
      sent.push(request.postDataJSON() as PreviewCall);
    }
  });

  await page.goto(`${getBaseURL()}/documents/${doc.id}`);
  await page.getByTestId('edit-resume').click();
  const editor = page.getByTestId('resume-editor');
  await expect(editor).toBeVisible();
  await renderedSource(page);
  const editorDraftId = sent.at(-1)!.draft_id;

  const highlight = page.getByRole('textbox', { name: 'Highlight 1' }).first();
  const beforeEdit = await renderedSource(page);
  await highlight.fill('Delivered a migration on a deadline.');
  await renderedSource(page, beforeEdit);

  // Replace preview responses for the dialog and the resumed editor preview after opt-in.
  const dialogCalls: PreviewCall[] = [];
  let dialogId: string | null = null;
  await page.route(previewRoute, async (route) => {
    const body = route.request().postDataJSON() as PreviewCall;
    if (body.draft_id === editorDraftId) {
      if (body.template_version === undefined) return route.continue();
      return route.fulfill({ json: previewAnswer(2, 'Updated editor', '#8b0000') });
    }
    dialogId ??= body.draft_id;
    expect(body.draft_id).toBe(dialogId);
    dialogCalls.push(body);
    if (body.template_version === 2) {
      return route.fulfill({ json: previewAnswer(2, 'Updated', '#8b0000') });
    }
    return route.fulfill({ json: previewAnswer(1, 'Current') });
  });

  const banner = page.getByTestId('template-update-banner');
  await expect(banner).toBeVisible();
  const beforeOpen = sent.length;
  // Type and open in one task so the pending 300 ms preview is reliably queued before pausing.
  await page.evaluate(() => {
    const input = document.querySelector('input[name=title]') as HTMLInputElement;
    input.value = 'Preserved draft title';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    (document.querySelector('[data-testid=compare-template-update]') as HTMLButtonElement).click();
  });
  const dialog = page.getByTestId('template-update-dialog');
  await expect(dialog).toBeVisible();
  await expect(page.locator('[data-testid=template-current] .paper img')).toHaveCount(2);
  await expect(page.locator('[data-testid=template-updated] .paper img')).toHaveCount(2);
  // Wait past the preview debounce: the canceled editor preview must not run while paused.
  await page.waitForTimeout(600);
  const during = sent.slice(beforeOpen);
  expect(during.filter((call) => call.draft_id === editorDraftId)).toEqual([]);
  const dialogDuring = during.filter((call) => call.draft_id !== editorDraftId);
  expect(dialogDuring).toHaveLength(2);
  expect(dialogId).not.toBe(editorDraftId);
  expect(dialogDuring.map((call) => call.draft_id)).toEqual([dialogId, dialogId]);
  expect(dialogDuring[0].template_version).toBeUndefined();
  expect(dialogDuring[1].template_version).toBe(2);
  for (const call of dialogDuring) {
    expect(call.title).toBe('Preserved draft title');
    expect(JSON.stringify(call.content)).toContain('Delivered a migration on a deadline.');
  }

  await dialog.getByRole('button', { name: 'Cancel' }).click();
  await expect(dialog).toHaveCount(0);
  await expect(titleInput(page)).toHaveValue('Preserved draft title');
  await expect(highlight).toHaveValue('Delivered a migration on a deadline.');
  await expect(banner).toBeVisible();

  dialogId = null;
  dialogCalls.length = 0;
  await page.getByTestId('compare-template-update').click();
  await expect(dialog).toBeVisible();
  await expect(page.getByTestId('use-template-update')).toBeEnabled();
  await page.getByTestId('use-template-update').click();
  await expect(dialog).toHaveCount(0);
  await expect(page.getByTestId('template-update-selected')).toContainText('Template v2');
  await expect(banner).toHaveCount(0);
  await expect(titleInput(page)).toHaveValue('Preserved draft title');
  await expect(highlight).toHaveValue('Delivered a migration on a deadline.');
  await expect
    .poll(() => sent.some((call) => call.draft_id === editorDraftId && call.template_version === 2))
    .toBe(true);
  await openTheme(page);
  await expect(control(page, 'colors-accent')).toHaveValue('#8b0000');

  await page.getByRole('button', { name: 'Save', exact: true }).click();
  await expect(page.getByTestId('save-status')).toContainText('revision 2');
  expect(calls).toHaveLength(1);
  expect(calls[0].template_version).toBe(2);
  expect(JSON.stringify(calls[0].content)).toContain('Delivered a migration on a deadline.');
  expect(calls[0]).not.toHaveProperty('theme_overrides');
  await expect(banner).toHaveCount(0);
  guards.assertClean();
});

for (const [status, code, message] of [
  [503, 'busy', 'The preview is busy. Retry shortly.'],
  [500, 'render_failed', 'The document could not be rendered']
] as const) {
  test(`a ${code} second template preview shows a retry notice and retries only that preview`, async ({
    page
  }) => {
    test.setTimeout(60_000);
    await page.setViewportSize({ width: 1600, height: 900 });
    const doc = await copySeeded(page, `Template retry ${code}`);
    await simulateTemplateUpdate(page, doc.id);
    const guards = await attachBrowserGuards(page, new URL(getBaseURL()).origin, {
      allowedConsoleErrors: [new RegExp(`status of ${status}`)]
    });
    let updatedCalls = 0;
    await page.route(previewRoute, async (route) => {
      const body = route.request().postDataJSON() as PreviewCall;
      if (body.template_version !== 2) return route.fulfill({ json: previewAnswer(1, 'Current') });
      updatedCalls += 1;
      if (updatedCalls === 1) {
        return route.fulfill({
          status,
          json: {
            code,
            message: 'The document could not be rendered',
            details: status === 503 ? [{ retry_after_s: 5 }] : [{ category: 'timeout' }]
          }
        });
      }
      return route.fulfill({ json: previewAnswer(2, 'Updated', '#8b0000') });
    });
    const saves: string[] = [];
    page.on('request', (request) => {
      if (request.url().endsWith('/revisions')) saves.push(request.url());
    });

    await page.goto(`${getBaseURL()}/documents/${doc.id}`);
    await page.getByTestId('compare-template-update').click();
    const currentImages = page.locator('[data-testid=template-current] .paper img');
    await expect(currentImages).toHaveCount(2);
    const currentImage = currentImages.first();
    await expect
      .poll(() => currentImage.evaluate((el: HTMLImageElement) => el.naturalWidth))
      .toBeTruthy();
    await expect(currentImage).toHaveAttribute('src', /^blob:/);
    const currentSource = await currentImage.getAttribute('src');

    const notice = page.getByTestId('template-update-notice');
    await expect(notice).toBeVisible();
    await expect(notice).toContainText('Updated preview unavailable');
    await expect(notice).toContainText(message);
    await expect(page.getByTestId('use-template-update')).toBeDisabled();
    await expect(page.locator('[data-testid=template-updated] .paper img')).toHaveCount(0);
    await expect(page.getByTestId('resume-editor')).toHaveCount(0);
    expect(saves).toEqual([]);
    expect(await page.evaluate(() => Object.keys(localStorage))).toEqual([]);
    await proof(page, `template-retry-${code}`);

    await notice.getByRole('button', { name: 'Retry' }).click();
    const updatedImages = page.locator('[data-testid=template-updated] .paper img');
    await expect(updatedImages).toHaveCount(2);
    for (const image of await updatedImages.all()) {
      await expect
        .poll(() => image.evaluate((el: HTMLImageElement) => el.naturalWidth))
        .toBeTruthy();
      await expect(image).toHaveAttribute('src', /^blob:/);
    }
    await expect(notice).toBeHidden();
    await expect(page.getByTestId('use-template-update')).toBeEnabled();
    await expect(currentImage).toHaveAttribute('src', currentSource!);
    expect(updatedCalls).toBe(2);
    guards.assertClean();
  });
}

test('the template comparison is a stacked full-screen sheet on a phone', async ({ page }) => {
  test.setTimeout(60_000);
  await page.setViewportSize({ width: 390, height: 844 });
  const doc = await copySeeded(page, 'Template compare mobile');
  await simulateTemplateUpdate(page, doc.id);
  const guards = await attachBrowserGuards(page, new URL(getBaseURL()).origin, {
    // Loading each revoked blob URL is how the test confirms it was revoked.
    allowedConsoleErrors: [/Failed to load resource/]
  });
  await page.route(previewRoute, (route) => {
    const body = route.request().postDataJSON() as PreviewCall;
    return route.fulfill({
      json:
        body.template_version === 2
          ? previewAnswer(2, 'Updated', '#8b0000')
          : previewAnswer(1, 'Current')
    });
  });
  await page.goto(`${getBaseURL()}/documents/${doc.id}`);
  await page.getByTestId('compare-template-update').click();
  const dialog = page.getByTestId('template-update-dialog');
  await expect(dialog).toBeVisible();
  await expect(page.locator('[data-testid=template-current] .paper img')).toHaveCount(2);
  await expect(page.locator('[data-testid=template-updated] .paper img')).toHaveCount(2);
  await expect(page.getByTestId('use-template-update')).toBeEnabled();
  await waitForTransitions(dialog);
  const box = (await dialog.boundingBox())!;
  expect(box.width).toBeGreaterThanOrEqual(380);
  expect(box.height).toBeGreaterThanOrEqual(820);
  const current = (await page.getByTestId('template-current').boundingBox())!;
  const updated = (await page.getByTestId('template-updated').boundingBox())!;
  expect(updated.y).toBeGreaterThanOrEqual(current.y + current.height - 1);
  for (const name of ['Cancel', 'Use Template v2']) {
    const target = dialog.getByRole('button', { name, exact: true });
    const targetBox = (await target.boundingBox())!;
    expect(targetBox.width).toBeGreaterThanOrEqual(300);
    expect(targetBox.height).toBeGreaterThanOrEqual(44);
  }
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
  await proof(page, 'template-compare-mobile');
  const dialogBlobs = await dialog
    .locator('.paper img')
    .evaluateAll((images) => images.map((image) => image.getAttribute('src')!));
  await page.keyboard.press('Escape');
  await expect(dialog).toHaveCount(0);
  await expect(page.getByTestId('template-update-banner')).toBeVisible();
  expect(await page.evaluate(() => Object.keys(localStorage))).toEqual([]);
  for (const url of dialogBlobs) {
    expect(
      await page.evaluate(
        (blobUrl) =>
          new Promise<boolean>((resolve) => {
            const image = new Image();
            image.onload = () => resolve(true);
            image.onerror = () => resolve(false);
            image.src = blobUrl;
          }),
        url
      )
    ).toBe(false);
  }
  guards.assertClean();
});

test('an older revision never shows the update banner', async ({ page }) => {
  const seeded = JSON.parse(process.env.E2E_RESUME!) as SeededResume;
  await signInDemo(page);
  await simulateTemplateUpdate(page, seeded.id);
  await page.goto(`${getBaseURL()}/documents/${seeded.id}?version=1`);
  await expect(page.getByTestId('older-revision')).toBeVisible();
  await expect(page.getByTestId('template-update-banner')).toHaveCount(0);
  await page.goto(`${getBaseURL()}/documents/${seeded.id}`);
  await expect(page.getByTestId('template-update-banner')).toBeVisible();
});

test('the comparison stays readable without a profile and explains why opt-in is off', async ({
  page
}) => {
  test.setTimeout(60_000);
  await page.setViewportSize({ width: 1600, height: 900 });
  const doc = await copySeeded(page, 'Template profile unavailable');
  await simulateTemplateUpdate(page, doc.id);
  const guards = await attachBrowserGuards(page, new URL(getBaseURL()).origin, {
    allowedConsoleErrors: [/status of 500/]
  });
  await page.route('**/api/v1/profile', (route) =>
    route.fulfill({ status: 500, json: { code: 'internal_error', message: 'unavailable' } })
  );
  await page.route(previewRoute, (route) => {
    const body = route.request().postDataJSON() as PreviewCall;
    return route.fulfill({
      json:
        body.template_version === 2
          ? previewAnswer(2, 'Updated', '#8b0000')
          : previewAnswer(1, 'Current')
    });
  });

  await page.goto(`${getBaseURL()}/documents/${doc.id}`);
  await expect(page.getByTestId('template-update-banner')).toBeVisible();
  await expect(
    page.getByText('Editing is unavailable because your profile could not be loaded.')
  ).toBeVisible();
  await page.getByTestId('compare-template-update').click();
  const dialog = page.getByTestId('template-update-dialog');
  await expect(dialog).toBeVisible();
  await expect(page.locator('[data-testid=template-current] .paper img')).toHaveCount(2);
  await expect(page.locator('[data-testid=template-updated] .paper img')).toHaveCount(2);
  await expect(page.getByTestId('template-update-unavailable')).toContainText(
    'Your profile could not be loaded, so this update cannot be saved yet.'
  );
  await expect(page.getByTestId('use-template-update')).toBeDisabled();
  await dialog.getByRole('button', { name: 'Cancel' }).click();
  await expect(dialog).toHaveCount(0);
  guards.assertClean();
});

test('detail comparison shows the saved revision while a closed editor keeps its draft', async ({
  page
}) => {
  test.setTimeout(60_000);
  await page.setViewportSize({ width: 1600, height: 900 });
  const doc = await copySeeded(page, 'Template closed draft');
  await simulateTemplateUpdate(page, doc.id);
  const guards = await attachBrowserGuards(page, new URL(getBaseURL()).origin);
  const sent: PreviewCall[] = [];
  await page.route(previewRoute, async (route) => {
    const body = route.request().postDataJSON() as PreviewCall;
    sent.push(body);
    await route.fulfill({
      json:
        body.template_version === 2
          ? previewAnswer(2, 'Updated', '#8b0000')
          : previewAnswer(1, 'Current')
    });
  });

  await page.goto(`${getBaseURL()}/documents/${doc.id}`);
  await page.getByTestId('edit-resume').click();
  await expect(page.getByTestId('resume-editor')).toBeVisible();
  await renderedSource(page);
  const editorDraftId = sent.at(-1)!.draft_id;
  const savedTitle = await titleInput(page).inputValue();
  await titleInput(page).fill('Kept draft title');
  await page.getByRole('button', { name: 'Close', exact: true }).click();
  await expect(page.getByTestId('resume-editor')).toBeHidden();
  await expect(page.getByTestId('template-update-banner')).toBeVisible();

  const before = sent.length;
  await page.getByTestId('compare-template-update').click();
  const dialog = page.getByTestId('template-update-dialog');
  await expect(dialog).toBeVisible();
  await expect(page.locator('[data-testid=template-current] .paper img')).toHaveCount(2);
  await expect(page.locator('[data-testid=template-updated] .paper img')).toHaveCount(2);
  const dialogCalls = sent.slice(before).filter((call) => call.draft_id !== editorDraftId);
  expect(dialogCalls).toHaveLength(2);
  expect(dialogCalls[0].draft_id).toBe(dialogCalls[1].draft_id);
  expect(dialogCalls[0].title).toBe(savedTitle);
  expect(dialogCalls[0].template_version).toBeUndefined();
  expect(dialogCalls[1].title).toBe(savedTitle);
  expect(dialogCalls[1].template_version).toBe(2);

  await dialog.getByRole('button', { name: 'Cancel' }).click();
  await page.getByTestId('edit-resume').click();
  await expect(titleInput(page)).toHaveValue('Kept draft title');
  guards.assertClean();
});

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
