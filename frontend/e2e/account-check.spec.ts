import { expect, test, type APIRequestContext, type Browser, type Page } from '@playwright/test';
import { attachBrowserGuards, enrollActiveMember, getBaseURL, memberHeaders } from './helpers.ts';

const NOTICE = 'The active account could not be confirmed. Reload and try again.';
const uniqueName = (prefix: string, projectName: string) =>
  `${prefix}${projectName.slice(0, 3)}${Date.now().toString(36)}${Math.random().toString(36).slice(2, 6)}`;
const allowed = { allowedConsoleErrors: [/status of 40[19]/] };

interface BasicsView {
  name: string;
  version: number;
}

async function readBasics(request: APIRequestContext, baseURL: string): Promise<BasicsView> {
  const me = await request.get(`${baseURL}/api/v1/auth/me`);
  expect(me.status()).toBe(200);
  const { id } = (await me.json()) as { id: string };
  const response = await request.get(`${baseURL}/api/v1/profile`, {
    headers: { 'X-Chitragupta-Member': id }
  });
  expect(response.status()).toBe(200);
  return ((await response.json()) as { basics: BasicsView }).basics;
}

async function saveBasics(page: Page, baseURL: string, name: string): Promise<void> {
  const response = await page.request.put(`${baseURL}/api/v1/profile/basics`, {
    headers: await memberHeaders(page),
    data: {
      expected_version: 0,
      name,
      title: '',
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

async function signInByApi(
  page: Page,
  baseURL: string,
  username: string,
  password: string
): Promise<void> {
  const response = await page.request.post(`${baseURL}/api/v1/auth/login`, {
    data: { username, password }
  });
  expect(response.status()).toBe(200);
}

// Enrolls an active member in a throwaway browser context so the caller's cookie jar is untouched.
async function enrollOtherMember(browser: Browser, baseURL: string, projectName: string) {
  const username = uniqueName('bob', projectName);
  const password = 'bob-account-pass-1';
  const context = await browser.newContext();
  try {
    await enrollActiveMember(await context.newPage(), baseURL, username, password);
  } finally {
    await context.close();
  }
  return { username, password };
}

test('a tab left on one member cannot write after another member signs in', async ({
  page,
  context,
  browser
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, allowed);
  const bob = await enrollOtherMember(browser, baseURL, testInfo.project.name);
  const maya = uniqueName('maya', testInfo.project.name);
  const mayaPassword = 'maya-account-pass-1';
  await enrollActiveMember(page, baseURL, maya, mayaPassword);
  await expect(page.getByTestId('profile-basics')).toBeVisible();

  // The second member signs in on the same browser context, replacing the shared cookie.
  const second = await context.newPage();
  await signInByApi(second, baseURL, bob.username, bob.password);
  expect(await readBasics(second.request, baseURL)).toMatchObject({ name: '', version: 0 });

  await page.getByRole('button', { name: 'Edit Basics' }).click();
  await page.getByLabel('Name', { exact: true }).fill('Maya Draft');
  await page.getByRole('button', { name: 'Save Basics' }).click();

  const refusal = page.getByTestId('basics-member-conflict');
  await expect(refusal).toContainText(NOTICE);
  await expect(page.getByTestId('basics-version')).toHaveText('v0');
  await expect(page.getByLabel('Name', { exact: true })).toHaveValue('Maya Draft');

  // The write would have succeeded against the second member's untouched v0 profile.
  expect(await readBasics(second.request, baseURL)).toMatchObject({ name: '', version: 0 });
  await signInByApi(second, baseURL, maya, mayaPassword);
  expect(await readBasics(second.request, baseURL)).toMatchObject({ name: '', version: 0 });
  guards.assertClean();
  await second.close();
});

test('a profile load held across an account switch is refused and shows nothing of the other member', async ({
  page,
  context,
  browser
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, allowed);
  const bob = await enrollOtherMember(browser, baseURL, testInfo.project.name);
  const maya = uniqueName('maya', testInfo.project.name);
  await enrollActiveMember(page, baseURL, maya, 'maya-account-pass-2');

  // Hold Maya's /auth/me response after the server answered it as Maya.
  let meAnswered = () => {};
  const answered = new Promise<void>((resolve) => (meAnswered = resolve));
  let deliverMe = () => {};
  const deliver = new Promise<void>((resolve) => (deliverMe = resolve));
  let held = false;
  await page.route('**/api/v1/auth/me', async (route) => {
    if (held) return route.continue();
    held = true;
    const response = await route.fetch();
    meAnswered();
    await deliver;
    await route.fulfill({ response });
  });

  await page.goto(`${baseURL}/profile`, { waitUntil: 'domcontentloaded' });
  await answered;

  const marker = `Marker ${uniqueName('x', testInfo.project.name)}`;
  const second = await context.newPage();
  await signInByApi(second, baseURL, bob.username, bob.password);
  await saveBasics(second, baseURL, marker);
  deliverMe();

  const errorBox = page.locator('.error-box').first();
  await expect(errorBox).toContainText(NOTICE);
  await expect(page.getByRole('button', { name: 'Reload' })).toBeVisible();
  await expect(page.getByTestId('profile-basics')).toHaveCount(0);
  await expect(page.locator('body')).not.toContainText(marker);
  expect(await page.content()).not.toContain(marker);
  guards.assertClean();
  await second.close();
});

test('the server refuses a request that does not name the signed-in member', async ({
  page
}, testInfo) => {
  const baseURL = getBaseURL();
  const maya = uniqueName('maya', testInfo.project.name);
  await enrollActiveMember(page, baseURL, maya, 'maya-account-pass-3');
  const api = `${baseURL}/api/v1`;
  const headers = await memberHeaders(page);

  for (const wrong of [undefined, '', '01960a3e-7c1b-7d2a-8f4e-3b9c5a1d2e61', 'not an id']) {
    const response = await page.request.get(`${api}/profile`, {
      headers: wrong === undefined ? {} : { 'X-Chitragupta-Member': wrong }
    });
    expect(response.status()).toBe(409);
    const body = (await response.json()) as { code: string; details: { field: string }[] };
    expect(body.code).toBe('conflict');
    expect(body.details[0].field).toBe('member');
  }

  const write = await page.request.put(`${api}/profile/basics`, {
    data: {
      expected_version: 0,
      name: 'Unchecked',
      title: '',
      email: '',
      phone: '',
      location: {},
      links: [],
      summary_variants: [],
      custom: {}
    }
  });
  expect(write.status()).toBe(409);
  expect((await page.request.get(`${api}/profile`, { headers })).status()).toBe(200);
  expect(await readBasics(page.request, baseURL)).toMatchObject({ name: '', version: 0 });

  // The exempt routes work without the header.
  expect((await page.request.get(`${api}/auth/me`)).status()).toBe(200);
});
