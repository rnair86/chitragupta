import { expect, test } from '@playwright/test';
import { attachBrowserGuards, getBaseURL } from './helpers.ts';

const adminUsername = process.env.ADMIN_USERNAME || 'e2eadmin';
const adminPassword = process.env.ADMIN_PASSWORD || 'e2e-test-password-123';

test('redirects unauthenticated browser to /login, signs in admin, persists across reload, and signs out', async ({
  page
}) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: [/status of 401/]
  });

  // Unauthenticated visit to / redirects to /login.
  await page.goto(`${baseURL}/`);
  await expect(page).toHaveURL(`${baseURL}/login`);
  await expect(page.getByRole('heading', { name: 'Sign In' })).toBeVisible();
  await expect(
    page.getByText('Need an account or password reset? Ask your household admin.')
  ).toBeVisible();

  // Wrong credentials show generic inline error and issue no session cookie.
  await page.getByLabel('Username').fill(adminUsername);
  await page.getByLabel('Password').fill('wrong-password-attempt');
  await page.getByRole('button', { name: 'Sign In' }).click();

  await expect(page.getByTestId('login-error')).toContainText(
    'Username or password is not correct.'
  );
  await expect(page).toHaveURL(`${baseURL}/login`);
  const cookiesAfterFail = await page.context().cookies(baseURL);
  expect(cookiesAfterFail.find((c) => c.name === 'chitragupta_session')).toBeUndefined();

  // Valid admin credentials sign in and land at /admin.
  await page.getByLabel('Password').fill(adminPassword);
  const loginResponsePromise = page.waitForResponse(
    (res) => res.url().endsWith('/api/v1/auth/login') && res.request().method() === 'POST'
  );
  await page.getByRole('button', { name: 'Sign In' }).click();
  const loginResponse = await loginResponsePromise;
  expect(loginResponse.status()).toBe(200);
  const setCookieHeader = (await loginResponse.headerValue('set-cookie')) ?? '';
  expect(setCookieHeader).toContain('chitragupta_session=');
  expect(setCookieHeader).toContain('Path=/');
  expect(setCookieHeader).toContain('HttpOnly');
  expect(setCookieHeader).toContain('SameSite=Lax');
  expect(setCookieHeader).not.toMatch(/;\s*Secure\b/i);

  await expect(page).toHaveURL(`${baseURL}/admin`);
  await expect(page.getByRole('heading', { name: 'Users' })).toBeVisible();
  await expect(page.getByTestId('signed-in-user')).toHaveText(adminUsername);

  // Verify session cookie stored in browser context on plain-HTTP fixture (COOKIE_SECURE=false).
  const cookiesAfterLogin = await page.context().cookies(baseURL);
  const sessionCookie = cookiesAfterLogin.find((c) => c.name === 'chitragupta_session');
  expect(sessionCookie).toBeDefined();
  expect(sessionCookie!.httpOnly).toBe(true);
  expect(sessionCookie!.secure).toBe(false);
  expect(sessionCookie!.path).toBe('/');

  // Reloading keeps the admin signed in on /admin.
  await page.reload();
  await expect(page).toHaveURL(`${baseURL}/admin`);
  await expect(page.getByRole('heading', { name: 'Users' })).toBeVisible();

  // Visiting /login while signed in redirects back to /admin.
  await page.goto(`${baseURL}/login`);
  await expect(page).toHaveURL(`${baseURL}/admin`);

  // Sign out clears session and returns to /login.
  await page.getByTestId('user-menu-button').click();
  await page.getByRole('menuitem', { name: 'Sign Out' }).click();
  await expect(page).toHaveURL(`${baseURL}/login`);
  await expect(page.getByRole('heading', { name: 'Sign In' })).toBeVisible();

  // Reloading after sign-out stays on /login and protected /admin redirects to /login.
  await page.goto(`${baseURL}/admin`);
  await expect(page).toHaveURL(`${baseURL}/login`);

  guards.assertClean();
});

test('meets 44x44 CSS px touch targets on mobile login and signed-in admin shell', async ({
  page
}) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: [/status of 401/]
  });
  await page.setViewportSize({ width: 390, height: 844 });

  await page.goto(`${baseURL}/login`);
  for (const locator of [
    page.getByLabel('Username'),
    page.getByLabel('Password'),
    page.getByRole('button', { name: 'Sign In' })
  ]) {
    const box = await locator.boundingBox();
    expect(box).not.toBeNull();
    expect(box!.width).toBeGreaterThanOrEqual(44);
    expect(box!.height).toBeGreaterThanOrEqual(44);
  }

  await page.getByLabel('Username').fill(adminUsername);
  await page.getByLabel('Password').fill(adminPassword);
  await page.getByRole('button', { name: 'Sign In' }).click();
  await expect(page).toHaveURL(`${baseURL}/admin`);

  for (const locator of [
    page.getByRole('link', { name: 'Chitragupta' }),
    page.getByRole('link', { name: 'Users' }),
    page.getByTestId('user-menu-button')
  ]) {
    const box = await locator.boundingBox();
    expect(box).not.toBeNull();
    expect(box!.width).toBeGreaterThanOrEqual(44);
    expect(box!.height).toBeGreaterThanOrEqual(44);
  }
  await page.getByTestId('user-menu-button').click();
  for (const locator of [
    page.getByRole('menuitem', { name: 'Change Password' }),
    page.getByRole('menuitem', { name: 'Sign Out' })
  ]) {
    const box = await locator.boundingBox();
    expect(box).not.toBeNull();
    expect(box!.width).toBeGreaterThanOrEqual(44);
    expect(box!.height).toBeGreaterThanOrEqual(44);
  }

  guards.assertClean();
});
