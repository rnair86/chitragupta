import { type Locator, type Page } from '@playwright/test';
import { expect, test } from './fixtures.ts';
import { attachBrowserGuards, getBaseURL, memberHeaders } from './helpers.ts';
import { seededJobText, type SeededResume } from './seed-resume.ts';

const adminUsername = process.env.ADMIN_USERNAME || 'e2eadmin';
const adminPassword = process.env.ADMIN_PASSWORD || 'e2e-test-password-123';
const expectedErrors = [/status of 401/, /status of 403/, /status of 404/];

function seededResume(): SeededResume {
  const raw = process.env.E2E_RESUME;
  if (!raw) throw new Error('E2E_RESUME was not set by globalSetup');
  return JSON.parse(raw) as SeededResume;
}

async function signIn(page: Page, baseURL: string, username: string, password: string) {
  await page.goto(`${baseURL}/login`);
  await page.getByLabel('Username').fill(username);
  await page.getByLabel('Password').fill(password);
  await page.getByRole('button', { name: 'Sign In' }).click();
  await expect(page).not.toHaveURL(`${baseURL}/login`);
}

async function expectHitArea(target: Locator) {
  const box = await target.boundingBox();
  expect(box).not.toBeNull();
  expect(box!.width).toBeGreaterThanOrEqual(44);
  expect(box!.height).toBeGreaterThanOrEqual(44);
}

async function expectNoSidewaysScroll(page: Page) {
  const overflow = await page.evaluate(
    () => document.documentElement.scrollWidth - document.documentElement.clientWidth
  );
  expect(overflow).toBeLessThanOrEqual(0);
}

for (const viewport of [
  { name: 'desktop', width: 1280, height: 800 },
  { name: 'mobile', width: 390, height: 844 }
]) {
  test(`seeded member finds a saved resume and reads its revisions (${viewport.name})`, async ({
    page
  }) => {
    const password = process.env.E2E_SEED_PASSWORD;
    if (!password) throw new Error('Missing seeded test credential');
    const baseURL = getBaseURL();
    const resume = seededResume();
    await page.setViewportSize(viewport);
    const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
      allowedConsoleErrors: expectedErrors
    });
    await signIn(page, baseURL, 'demo', password);

    const nav = page.getByRole('link', { name: 'Documents', exact: true });
    await expectHitArea(nav);
    await nav.click();
    await expect(page).toHaveURL(`${baseURL}/documents`);
    const newResume = page.getByRole('link', { name: 'New Resume' });
    await expect(newResume).toBeVisible();
    await expectHitArea(newResume);
    const row = page.getByRole('link', { name: new RegExp(resume.latestTitle) });
    await expect(row).toContainText('Revision 2');
    await expectHitArea(row);
    await expectNoSidewaysScroll(page);
    await row.click();

    await expect(page).toHaveURL(`${baseURL}/documents/${resume.id}`);
    await expect(page.getByRole('heading', { level: 1 })).toHaveText(resume.latestTitle);
    const sheet = page.getByRole('article', { name: 'Saved resume content' });
    for (const heading of ['Work', 'Skills', 'Education']) {
      await expect(sheet.getByRole('heading', { name: heading, level: 3 })).toBeVisible();
    }
    await expect(page.getByTestId('document-provenance')).toContainText('Saved by E2E Tailoring');
    await expect(page.getByTestId('document-provenance')).toContainText('Template: Classic v1');
    await expectHitArea(page.getByRole('link', { name: 'Back to Documents' }));

    // Job description text is printed, never parsed as markup.
    const summary = page.getByText('Job description', { exact: true });
    await expectHitArea(summary);
    // list-item keeps the native disclosure marker.
    await expect(summary).toHaveCSS('display', 'list-item');
    await summary.click();
    await expect(page.getByText('<b>not bold</b>')).toBeVisible();
    await expect(page.locator('img[src="x"]')).toHaveCount(0);
    expect(await page.evaluate(() => '__jobTextRan' in window)).toBe(false);
    expect(seededJobText).toContain('<b>not bold</b>');
    await expectNoSidewaysScroll(page);

    const older = page.getByRole('link', { name: /^Revision 1\b/ });
    await expectHitArea(older);
    await older.click();
    await expect(page).toHaveURL(`${baseURL}/documents/${resume.id}?version=1`);
    await expect(page.getByRole('heading', { level: 1 })).toHaveText(resume.firstTitle);
    await expect(older).toHaveAttribute('aria-current', 'true');
    // Revision 1 was saved without the education section.
    await expect(sheet.getByRole('heading', { name: 'Work', level: 3 })).toBeVisible();
    await expect(sheet.getByRole('heading', { name: 'Education', level: 3 })).toHaveCount(0);
    await page.getByRole('link', { name: 'Show the latest, revision 2' }).click();
    await expect(page.getByRole('heading', { level: 1 })).toHaveText(resume.latestTitle);
    await expect(page.getByTestId('older-revision')).toHaveCount(0);
    await expect(sheet.getByRole('heading', { name: 'Education', level: 3 })).toBeVisible();

    guards.assertClean();
  });
}

test('another member and the admin cannot read the saved resume', async ({ page }, testInfo) => {
  const baseURL = getBaseURL();
  const resume = seededResume();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: expectedErrors
  });
  const member = `d${testInfo.project.name.slice(0, 3)}${Date.now().toString(36)}`;
  const password = 'documents-member-password-9';

  await signIn(page, baseURL, adminUsername, adminPassword);
  await expect(page.getByRole('link', { name: 'Documents' })).toHaveCount(0);
  for (const path of ['/api/v1/documents', `/api/v1/documents/${resume.id}`]) {
    const response = await page.request.get(`${baseURL}${path}`, {
      headers: await memberHeaders(page)
    });
    expect(response.status()).toBe(403);
    expect(await response.text()).not.toContain('Acme');
  }
  await page.goto(`${baseURL}/documents/${resume.id}`);
  await expect(page).toHaveURL(`${baseURL}/admin`);

  await page.getByLabel('Username').fill(member);
  await page.getByRole('button', { name: 'Create User' }).click();
  const temporary = await page.getByLabel('Temporary password').inputValue();
  await page.getByTestId('user-menu-button').click();
  await page.getByRole('menuitem', { name: 'Sign Out' }).click();
  await expect(page).toHaveURL(`${baseURL}/login`);
  await signIn(page, baseURL, member, temporary);
  await page.getByLabel('Current Password', { exact: true }).fill(temporary);
  await page.getByLabel('New Password', { exact: true }).fill(password);
  await page.getByLabel('Confirm New Password').fill(password);
  await page.getByRole('button', { name: 'Change Password' }).click();
  await expect(page).toHaveURL(`${baseURL}/profile`);

  await page.getByRole('link', { name: 'Documents', exact: true }).click();
  await expect(page.getByTestId('documents-empty')).toContainText('No saved resumes yet.');
  for (const name of ['New Resume', 'Open API Tokens']) {
    await expectHitArea(page.getByTestId('documents-empty').getByRole('link', { name }));
  }

  const response = await page.request.get(`${baseURL}/api/v1/documents/${resume.id}`, {
    headers: await memberHeaders(page)
  });
  expect(response.status()).toBe(404);
  expect(await response.text()).not.toContain('Acme');
  await page.goto(`${baseURL}/documents/${resume.id}`);
  await expect(page.getByTestId('document-not-found')).toBeVisible();
  await expect(page.getByText('Acme')).toHaveCount(0);

  guards.assertClean();
});
