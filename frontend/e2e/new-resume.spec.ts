import { expect, test, type Page } from '@playwright/test';
import { getBaseURL, signIn } from './helpers.ts';

// Saves are permanent, so every test names its resume uniquely.
const unique = (name: string) => `${name} ${Date.now()}-${Math.floor(Math.random() * 1e6)}`;

async function signInDemo(page: Page) {
  const password = process.env.E2E_SEED_PASSWORD;
  if (!password) throw new Error('Missing seeded test credential');
  await signIn(page, getBaseURL(), 'demo', password);
  await expect(page).toHaveURL(`${getBaseURL()}/profile`);
}

const titleInput = (page: Page) => page.locator('input[name=title]');
const save = (page: Page) => page.getByRole('button', { name: 'Save', exact: true });
const documentPage = /\/documents\/[0-9a-f-]{36}$/;

async function openNew(page: Page) {
  await page.goto(`${getBaseURL()}/documents`);
  await page.getByRole('link', { name: 'New Resume' }).click();
  await expect(page.getByTestId('resume-editor')).toBeVisible();
}

async function savedCount(page: Page, title: string) {
  await page.goto(`${getBaseURL()}/documents`);
  await expect(page.getByRole('link', { name: title }).first()).toBeVisible();
  return page.getByRole('link', { name: title }).count();
}

test('hovering New Resume or Copy Resume reads nothing ahead of the click', async ({ page }) => {
  await signInDemo(page);
  await openNew(page);
  const title = unique('Preload');
  await titleInput(page).fill(title);
  await save(page).click();
  await expect(page).toHaveURL(documentPage);
  await expect(page.getByTestId('copy-resume')).toBeVisible();

  const reads: string[] = [];
  page.on('request', (request) => {
    const { pathname } = new URL(request.url());
    if (pathname.startsWith('/api/v1/')) reads.push(pathname);
  });
  await page.getByTestId('copy-resume').hover();
  await page.waitForTimeout(500);
  expect(reads).toEqual([]);

  await page.getByRole('link', { name: 'Back to Documents' }).click();
  await expect(page.getByRole('link', { name: title })).toBeVisible();
  reads.length = 0;
  await page.getByRole('link', { name: 'New Resume' }).hover();
  await page.waitForTimeout(500);
  expect(reads).toEqual([]);
});

test('an unconfirmed create is resumed after Cancel, never sent twice', async ({ page }) => {
  await signInDemo(page);
  await openNew(page);
  const title = unique('Lost create');
  await titleInput(page).fill(title);
  // The server commits, the browser never hears.
  await page.route('**/api/v1/documents', async (route) => {
    if (route.request().method() !== 'POST') return route.continue();
    await route.fetch();
    await route.abort();
  });
  await save(page).click();
  await expect(page.getByTestId('save-notice')).toContainText('Save not confirmed');
  await page.getByRole('button', { name: 'Cancel' }).click();
  await page.unroute('**/api/v1/documents');

  await openNew(page);
  await expect(titleInput(page)).toHaveValue(title);
  await expect(page.getByTestId('save-notice')).toContainText('An earlier save was not confirmed');
  await save(page).click();
  await expect(page).toHaveURL(documentPage);
  expect(await savedCount(page, title)).toBe(1);

  await openNew(page);
  await expect(titleInput(page)).toHaveValue('');
});

test('a copy cancelled in flight is resumed after a reload, never sent twice', async ({ page }) => {
  await signInDemo(page);
  await openNew(page);
  const source = unique('Copy source');
  await titleInput(page).fill(source);
  await save(page).click();
  await expect(page).toHaveURL(documentPage);

  await page.getByTestId('copy-resume').click();
  const title = unique('Copied in flight');
  await titleInput(page).fill(title);
  let committed!: () => void;
  const reached = new Promise<void>((resolve) => (committed = resolve));
  let release!: () => void;
  const held = new Promise<void>((resolve) => (release = resolve));
  let delivered!: () => void;
  const late = new Promise<void>((resolve) => (delivered = resolve));
  await page.route('**/copy', async (route) => {
    const response = await route.fetch();
    committed();
    await held;
    await route.fulfill({ response });
    delivered();
  });
  await save(page).click();
  await reached;
  await page.getByRole('button', { name: 'Cancel' }).click();
  await expect(page).toHaveURL(/\?version=1$/);
  release();
  await late;
  await page.unroute('**/copy');

  await page.reload();
  await page.getByTestId('copy-resume').click();
  await expect(titleInput(page)).toHaveValue(title);
  await save(page).click();
  await expect(page).toHaveURL(documentPage);
  expect(await savedCount(page, title)).toBe(1);
});

test('discarding an unconfirmed save starts a blank resume', async ({ page }) => {
  await signInDemo(page);
  await openNew(page);
  await titleInput(page).fill(unique('Discarded'));
  await page.route('**/api/v1/documents', (route) =>
    route.request().method() === 'POST' ? route.abort() : route.continue()
  );
  await save(page).click();
  await expect(page.getByTestId('save-notice')).toContainText('Save not confirmed');
  await page.getByRole('button', { name: 'Cancel' }).click();

  await openNew(page);
  await page.getByRole('button', { name: 'Discard' }).click();
  await expect(titleInput(page)).toHaveValue('');
  await openNew(page);
  await expect(titleInput(page)).toHaveValue('');
});

test('nothing can be typed or sent while the saved resume is loading', async ({ page }) => {
  await signInDemo(page);
  await openNew(page);
  const title = unique('Single create');
  await titleInput(page).fill(title);
  let posts = 0;
  page.on('request', (request) => {
    if (request.method() === 'POST' && request.url().endsWith('/api/v1/documents')) posts += 1;
  });
  let release!: () => void;
  const held = new Promise<void>((resolve) => (release = resolve));
  await page.route(/\/api\/v1\/documents\/[0-9a-f-]{36}$/, async (route) => {
    await held;
    await route.continue();
  });
  const reply = page.waitForResponse((response) => response.status() === 201);
  await save(page).click();
  await reply;
  await expect(page.getByTestId('resume-editor')).toHaveAttribute('inert', '');
  await titleInput(page).focus();
  await page.keyboard.type(' typed late');
  await expect(titleInput(page)).toHaveValue(title);
  await save(page).click({ force: true });
  release();
  await expect(page).toHaveURL(documentPage);
  expect(posts).toBe(1);
});

test('a reply arriving while Cancel is loading does not pull the member back', async ({ page }) => {
  await signInDemo(page);
  await openNew(page);
  const title = unique('Late reply');
  await titleInput(page).fill(title);
  let sent!: () => void;
  const reached = new Promise<void>((resolve) => (sent = resolve));
  let answer!: () => void;
  const answered = new Promise<void>((resolve) => (answer = resolve));
  await page.route('**/api/v1/documents', async (route) => {
    if (route.request().method() === 'POST') {
      const response = await route.fetch();
      sent();
      await answered;
      return route.fulfill({ response });
    }
    // The list Cancel leads to, held until the reply above has landed.
    const reply = page.waitForResponse((response) => response.status() === 201);
    answer();
    await reply;
    await page.waitForTimeout(300);
    return route.continue();
  });
  await save(page).click();
  await reached;
  await page.getByRole('button', { name: 'Cancel' }).click();
  await expect(page.getByRole('link', { name: title })).toBeVisible();
  await expect(page).toHaveURL(`${getBaseURL()}/documents`);
});

test('Discard stays offered while a resumed save goes unanswered again', async ({ page }) => {
  await signInDemo(page);
  await openNew(page);
  await titleInput(page).fill(unique('Lost twice'));
  let answer: 'lost' | 'server' | 'member' = 'lost';
  await page.route('**/api/v1/documents', (route) => {
    if (route.request().method() !== 'POST') return route.continue();
    if (answer === 'lost') return route.abort();
    const member = answer === 'member';
    return route.fulfill({
      status: member ? 409 : 503,
      json: member
        ? {
            code: 'conflict',
            message: 'mismatch',
            details: [{ field: 'member', message: 'mismatch' }]
          }
        : { code: 'unavailable', message: 'unavailable' }
    });
  });
  const notice = page.getByTestId('save-notice');
  const discard = notice.getByRole('button', { name: 'Discard', exact: true });
  await save(page).click();
  await expect(notice).toContainText('Save not confirmed');
  await expect(discard).toBeVisible();
  await page.getByRole('button', { name: 'Cancel' }).click();

  await openNew(page);
  await expect(notice).toContainText('An earlier save was not confirmed');
  await save(page).click();
  await expect(notice).toContainText('Could not reach the server');
  await expect(discard).toBeVisible();

  answer = 'server';
  await save(page).click();
  await expect(notice).toContainText('The server could not finish the save');
  await expect(discard).toBeVisible();

  answer = 'member';
  await save(page).click();
  // The refused account takes the resume off the screen; Discard stays on the notice that replaces it.
  const locked = page.getByTestId('document-refused');
  await expect(locked).toContainText('The active account could not be confirmed');
  await expect(locked.getByRole('button', { name: 'Reload' })).toBeVisible();
  await locked.getByRole('button', { name: 'Discard', exact: true }).click();
  await expect(titleInput(page)).toHaveValue('');
  await openNew(page);
  await expect(titleInput(page)).toHaveValue('');
});
