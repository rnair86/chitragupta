import { expect, test, type Page } from '@playwright/test';
import { attachBrowserGuards, getBaseURL } from './helpers.ts';

const adminUsername = process.env.ADMIN_USERNAME || 'e2eadmin';
const adminPassword = process.env.ADMIN_PASSWORD || 'e2e-test-password-123';
// Both browser projects share one server and database, so every run needs its own username.
const uniqueName = (projectName: string) =>
  `m${projectName.slice(0, 3)}${Date.now().toString(36)}${Math.random().toString(36).slice(2, 6)}`;
const expectedErrors = [/status of 40[019]/];

async function signIn(page: Page, baseURL: string, username: string, password: string) {
  await page.goto(`${baseURL}/login`);
  await page.getByLabel('Username').fill(username);
  await page.getByLabel('Password').fill(password);
  await page.getByRole('button', { name: 'Sign In' }).click();
}

async function signOut(page: Page) {
  await page.getByTestId('user-menu-button').click();
  await page.getByRole('menuitem', { name: 'Sign Out' }).click();
}

async function expectProfileLoaded(page: Page) {
  await expect(page.getByRole('heading', { name: 'Master Profile' })).toBeVisible();
  await expect(page.getByTestId('profile-section')).toHaveCount(10);
}

async function createMember(page: Page, username: string): Promise<string> {
  await page.getByLabel('Username').fill(username);
  await page.getByRole('button', { name: 'Create User' }).click();
  const field = page.getByLabel('Temporary password');
  await expect(field).toBeVisible();
  await expect(field).toHaveJSProperty('readOnly', true);
  const password = await field.inputValue();
  expect(password).toMatch(/^[A-Za-z0-9]{12,}$/);
  return password;
}

test('admin creates a member who must change the temporary password before using the app', async ({
  page
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: expectedErrors
  });
  const member = uniqueName(testInfo.project.name);
  const newPassword = 'a-much-better-password-9';

  await signIn(page, baseURL, adminUsername, adminPassword);
  await expect(page).toHaveURL(`${baseURL}/admin`);

  const temporaryPassword = await createMember(page, member);
  await expect(page.getByTestId('temporary-password-box')).toContainText(member);
  await expect(
    page.getByTestId('users-table').getByRole('row', { name: new RegExp(member) })
  ).toContainText('Password change pending');

  // The password is only in transient page state: a reload cannot show it again.
  await page.reload();
  await expect(page.getByTestId('temporary-password-box')).toHaveCount(0);

  // A duplicate is rejected without issuing another password.
  await page.getByLabel('Username').fill(member);
  await page.getByRole('button', { name: 'Create User' }).click();
  await expect(page.getByTestId('create-error')).toContainText('already taken');
  await expect(page.getByTestId('temporary-password-box')).toHaveCount(0);

  await signOut(page);
  await expect(page).toHaveURL(`${baseURL}/login`);

  // The member lands on the forced change page and cannot reach anything else.
  await signIn(page, baseURL, member, temporaryPassword);
  await expect(page).toHaveURL(`${baseURL}/change-password`);
  await expect(page.getByTestId('forced-change-notice')).toBeVisible();
  await page.getByTestId('user-menu-button').click();
  await expect(page.getByRole('menuitem', { name: 'Sign Out' })).toBeEnabled();
  await page.keyboard.press('Escape');
  await expect(page.getByRole('link', { name: 'Users' })).toHaveCount(0);
  await page.goto(`${baseURL}/`);
  await expect(page).toHaveURL(`${baseURL}/change-password`);

  // Rejections keep the member on the page, with a specific message each time.
  await page.getByLabel('Current Password', { exact: true }).fill('not-the-temporary-one');
  await page.getByLabel('New Password', { exact: true }).fill(newPassword);
  await page.getByLabel('Confirm New Password').fill(newPassword);
  await page.getByRole('button', { name: 'Change Password' }).click();
  await expect(page.getByTestId('change-password-error')).toContainText(
    'Current password is not correct.'
  );
  await expect(page).toHaveURL(`${baseURL}/change-password`);

  await page.getByLabel('Current Password', { exact: true }).fill(temporaryPassword);
  await page.getByLabel('Confirm New Password').fill('something-different-1');
  await page.getByRole('button', { name: 'Change Password' }).click();
  await expect(page.getByTestId('change-password-error')).toContainText('do not match');

  await page.getByLabel('Confirm New Password').fill(newPassword);
  await page.getByRole('button', { name: 'Change Password' }).click();
  await expect(page).toHaveURL(`${baseURL}/profile`);
  await expectProfileLoaded(page);
  await expect(page.getByTestId('signed-in-user')).toHaveText(member);

  // The gate is gone for this session and survives a reload.
  await page.reload();
  await expect(page).toHaveURL(`${baseURL}/profile`);
  await expectProfileLoaded(page);

  // Members never see the admin area.
  await page.goto(`${baseURL}/admin`);
  await expect(page).toHaveURL(`${baseURL}/profile`);
  await expectProfileLoaded(page);

  await signOut(page);
  await expect(page).toHaveURL(`${baseURL}/login`);

  // The temporary password no longer works; the new one does.
  await signIn(page, baseURL, member, temporaryPassword);
  await expect(page.getByTestId('login-error')).toBeVisible();
  await page.getByLabel('Password').fill(newPassword);
  await page.getByRole('button', { name: 'Sign In' }).click();
  await expect(page).toHaveURL(`${baseURL}/profile`);
  await expectProfileLoaded(page);

  guards.assertClean();
});

test('meets 44x44 CSS px touch targets on the mobile admin and change-password screens', async ({
  page
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: expectedErrors
  });
  await page.setViewportSize({ width: 390, height: 844 });
  const member = uniqueName(testInfo.project.name);

  await signIn(page, baseURL, adminUsername, adminPassword);
  await expect(page).toHaveURL(`${baseURL}/admin`);
  const temporaryPassword = await createMember(page, member);

  for (const locator of [
    page.getByLabel('Username'),
    page.getByRole('button', { name: 'Create User' }),
    page.getByRole('button', { name: 'Select Password' }),
    page.getByRole('button', { name: 'Done' }),
    page.getByLabel('Temporary password')
  ]) {
    const box = await locator.boundingBox();
    expect(box).not.toBeNull();
    expect(box!.width).toBeGreaterThanOrEqual(44);
    expect(box!.height).toBeGreaterThanOrEqual(44);
  }
  // Stacked cards replace the table on narrow screens.
  await expect(page.getByTestId('users-table')).toBeHidden();
  await expect(page.getByTestId('user-card').first()).toBeVisible();

  await signOut(page);
  await expect(page).toHaveURL(`${baseURL}/login`);
  await signIn(page, baseURL, member, temporaryPassword);
  await expect(page).toHaveURL(`${baseURL}/change-password`);
  for (const locator of [
    page.getByLabel('Current Password', { exact: true }),
    page.getByLabel('New Password', { exact: true }),
    page.getByLabel('Confirm New Password'),
    page.getByRole('button', { name: 'Change Password' }),
    page.getByTestId('user-menu-button')
  ]) {
    const box = await locator.boundingBox();
    expect(box).not.toBeNull();
    expect(box!.width).toBeGreaterThanOrEqual(44);
    expect(box!.height).toBeGreaterThanOrEqual(44);
  }

  guards.assertClean();
});
