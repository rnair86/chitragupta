import { expect, test, type Page } from '@playwright/test';
import {
  attachBrowserGuards,
  getBaseURL,
  memberHeaders,
  useDemoSession,
  waitForTransitions
} from './helpers.ts';
import type { SeededResume } from './seed-resume.ts';

// One at a time: the tests share a member, who has two preview slots.
test.describe.configure({ mode: 'default' });

const previewRoute = '**/api/v1/documents/preview';
const signInDemo = (page: Page) => useDemoSession(page);
const titleInput = (page: Page) => page.locator('input[name=title]');
const panel = (page: Page) => page.getByTestId('theme-panel');
const control = (page: Page, id: string) => page.locator(`#theme-${id}`);
const resetButton = (page: Page, name: string) =>
  panel(page).getByRole('button', { name: `Reset ${name}`, exact: true });
const openTheme = (page: Page) => panel(page).locator('summary').click();

async function renderedSource(page: Page, previous?: string) {
  const image = page.getByRole('img', { name: /^Page 1 of \d+$/ });
  await expect(image).toBeVisible({ timeout: 15_000 });
  if (previous) await expect(image).not.toHaveAttribute('src', previous);
  await expect.poll(() => image.evaluate((el: HTMLImageElement) => el.naturalWidth)).toBeTruthy();
  const source = await image.getAttribute('src');
  expect(source).toMatch(/^blob:/);
  return source!;
}

async function proof(page: Page, name: string) {
  const dir = process.env.PROOF_DIR;
  if (dir && test.info().project.name === 'chromium') {
    await page.screenshot({ path: `${dir}/${name}.png` });
  }
}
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

function previewAnswer(version: number, label: string, accent = '#1f4e79', defaultAccent = accent) {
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
    template_default_theme: previewTheme(defaultAccent),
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

test('pending template defaults follow overrides and survive draft recovery', async ({ page }) => {
  test.setTimeout(60_000);
  await page.setViewportSize({ width: 1600, height: 900 });
  const doc = await copySeeded(page, 'Template defaults');
  await simulateTemplateUpdate(page, doc.id);
  const guards = await attachBrowserGuards(page, new URL(getBaseURL()).origin);
  const sent: PreviewCall[] = [];
  await page.route(previewRoute, async (route) => {
    const body = route.request().postDataJSON() as PreviewCall;
    sent.push(body);
    await route.fulfill({
      json:
        body.template_version === 2
          ? previewAnswer(2, 'Updated', '#8b0000', '#0b5fff')
          : previewAnswer(1, 'Current')
    });
  });

  await page.goto(`${getBaseURL()}/documents/${doc.id}`);
  await page.getByTestId('edit-resume').click();
  const editor = page.getByTestId('resume-editor');
  await expect(editor).toBeVisible();
  await renderedSource(page);
  await openTheme(page);
  await control(page, 'colors-accent').fill('#8b0000');
  await expect(resetButton(page, 'accent color')).toBeVisible();

  await page.getByTestId('compare-template-update').click();
  const dialog = page.getByTestId('template-update-dialog');
  await expect(dialog).toBeVisible();
  await expect(page.getByTestId('use-template-update')).toBeEnabled();
  await page.getByTestId('use-template-update').click();
  await expect(page.getByTestId('template-update-selected')).toContainText('Template v2');
  await expect(control(page, 'colors-accent')).toHaveValue('#8b0000');
  // The override stays, while Reset reveals the updated version's actual default, not the
  // resolved preview theme that still carried the override.
  await resetButton(page, 'accent color').click();
  await expect(control(page, 'colors-accent')).toHaveValue('#0b5fff');

  await page.reload();
  await expect(page.getByTestId('draft-recovery')).toBeVisible();
  await page
    .getByTestId('draft-recovery')
    .getByRole('button', { name: /^Open / })
    .click();
  await expect(editor).toBeVisible();
  await renderedSource(page);
  await openTheme(page);
  await expect(control(page, 'colors-accent')).toHaveValue('#0b5fff');
  expect(sent.some((call) => call.template_version === 2)).toBe(true);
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

test('recovered draft can pick a font while updated defaults are unavailable', async ({ page }) => {
  test.setTimeout(90_000);
  await page.setViewportSize({ width: 1600, height: 900 });
  const doc = await copySeeded(page, 'Template missing font pending');
  await simulateTemplateUpdate(page, doc.id);
  const guards = await attachBrowserGuards(page, new URL(getBaseURL()).origin, {
    allowedConsoleErrors: [/status of 400/]
  });
  let missingFont = false;
  let fontOverride: unknown;
  await page.route(previewRoute, async (route) => {
    const body = route.request().postDataJSON() as PreviewCall;
    if (body.template_version === 2) {
      fontOverride = body.theme_overrides?.fonts;
      if (missingFont && !fontOverride) {
        return route.fulfill({
          status: 400,
          json: {
            code: 'invalid_input',
            message: 'Some fields are not valid',
            details: [
              {
                field: 'theme.fonts.body',
                message: 'font family "Missing Sans" is not available'
              }
            ]
          }
        });
      }
      return route.fulfill({ json: previewAnswer(2, 'Updated', '#8b0000', '#0b5fff') });
    }
    return route.fulfill({ json: previewAnswer(1, 'Current') });
  });

  await page.goto(`${getBaseURL()}/documents/${doc.id}`);
  await page.getByTestId('edit-resume').click();
  await expect(page.getByTestId('resume-editor')).toBeVisible();
  await renderedSource(page);
  await page.getByTestId('compare-template-update').click();
  const dialog = page.getByTestId('template-update-dialog');
  await expect(dialog).toBeVisible();
  await expect(page.getByTestId('use-template-update')).toBeEnabled();
  await page.getByTestId('use-template-update').click();
  await expect(page.getByTestId('template-update-selected')).toContainText('Template v2');

  missingFont = true;
  await page.reload();
  await expect(page.getByTestId('draft-recovery')).toBeVisible();
  await page
    .getByTestId('draft-recovery')
    .getByRole('button', { name: /^Open / })
    .click();
  await expect(page.getByTestId('resume-editor')).toBeVisible();
  await expect(page.getByTestId('preview-notice')).toContainText('theme.fonts.body');
  await openTheme(page);
  await expect(page.getByTestId('theme-defaults-pending')).toBeVisible();
  await expect(control(page, 'fonts-body')).toBeEnabled();
  await control(page, 'fonts-body').selectOption('Lato');
  await expect(control(page, 'fonts-body')).toHaveValue('Lato');
  await expect.poll(() => (fontOverride as { body?: string } | undefined)?.body).toBe('Lato');
  await expect(page.getByTestId('theme-defaults-pending')).toHaveCount(0);
  await expect(control(page, 'colors-accent')).toBeEnabled();
  await expect(control(page, 'colors-accent')).toHaveValue('#0b5fff');
  guards.assertClean();
});

test('recovered draft holds inherited theme controls until a preview returns defaults', async ({
  page
}) => {
  test.setTimeout(90_000);
  await page.setViewportSize({ width: 1600, height: 900 });
  const doc = await copySeeded(page, 'Template defaults pending');
  await simulateTemplateUpdate(page, doc.id);
  const guards = await attachBrowserGuards(page, new URL(getBaseURL()).origin, {
    allowedConsoleErrors: [/status of 503/]
  });
  let failNext = false;
  await page.route(previewRoute, async (route) => {
    const body = route.request().postDataJSON() as PreviewCall;
    if (body.template_version === 2) {
      if (failNext) {
        failNext = false;
        return route.fulfill({
          status: 503,
          headers: { 'Retry-After': '5' },
          json: { code: 'busy', message: 'The preview is busy', details: [{ retry_after_s: 5 }] }
        });
      }
      return route.fulfill({ json: previewAnswer(2, 'Updated', '#8b0000', '#0b5fff') });
    }
    return route.fulfill({ json: previewAnswer(1, 'Current') });
  });

  await page.goto(`${getBaseURL()}/documents/${doc.id}`);
  await page.getByTestId('edit-resume').click();
  await expect(page.getByTestId('resume-editor')).toBeVisible();
  await renderedSource(page);
  await openTheme(page);
  await page.getByTestId('compare-template-update').click();
  const dialog = page.getByTestId('template-update-dialog');
  await expect(dialog).toBeVisible();
  await expect(page.getByTestId('use-template-update')).toBeEnabled();
  await page.getByTestId('use-template-update').click();
  await expect(page.getByTestId('template-update-selected')).toContainText('Template v2');
  await expect(control(page, 'colors-accent')).toHaveValue('#0b5fff');

  failNext = true;
  await page.reload();
  await expect(page.getByTestId('draft-recovery')).toBeVisible();
  await page
    .getByTestId('draft-recovery')
    .getByRole('button', { name: /^Open / })
    .click();
  await expect(page.getByTestId('resume-editor')).toBeVisible();
  const notice = page.getByTestId('preview-notice');
  await expect(notice).toContainText('Preview unavailable');
  await openTheme(page);
  await expect(page.getByTestId('theme-defaults-pending')).toBeVisible();
  await expect(control(page, 'colors-accent')).toBeDisabled();
  await expect(control(page, 'page-paper')).toBeDisabled();
  await expect(
    page.getByTestId('theme-panel').getByText('Loading template default…').first()
  ).toBeVisible();

  await notice.getByRole('button', { name: 'Retry Preview' }).click();
  await renderedSource(page);
  await expect(control(page, 'colors-accent')).toBeEnabled();
  await expect(control(page, 'colors-accent')).toHaveValue('#0b5fff');
  await expect(page.getByTestId('theme-defaults-pending')).toHaveCount(0);
  guards.assertClean();
});
