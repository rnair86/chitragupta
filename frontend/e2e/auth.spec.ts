import { expect, test } from '@playwright/test';
import { attachBrowserGuards, expectBrandLogo, getBaseURL, waitForTransitions } from './helpers.ts';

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
  await expectBrandLogo(page);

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
  await page.keyboard.press('Escape');

  // Row 1 holds brand, theme trigger and user menu; row 2 holds only primary nav links.
  const themeTrigger = page.getByRole('button', { name: /^Color theme/ });
  const brandBox = await page.getByRole('link', { name: 'Chitragupta' }).boundingBox();
  const themeBox = await themeTrigger.boundingBox();
  const userBox = await page.getByTestId('user-menu-button').boundingBox();
  const navBox = await page.getByRole('navigation', { name: 'Primary' }).boundingBox();
  expect(themeBox).not.toBeNull();
  expect(themeBox!.width).toBeGreaterThanOrEqual(44);
  expect(themeBox!.height).toBeGreaterThanOrEqual(44);
  expectBesideUserMenu(themeBox!, userBox!);
  expect(Math.abs(centerY(themeBox!) - centerY(brandBox!))).toBeLessThanOrEqual(4);
  expect(navBox!.y).toBeGreaterThanOrEqual(themeBox!.y + themeBox!.height);
  await expect(
    page.getByRole('navigation', { name: 'Primary' }).locator('button, [role="menu"]')
  ).toHaveCount(0);

  await themeTrigger.click();
  const themeMenu = page.getByRole('menu', { name: 'Color theme' });
  await waitForTransitions(themeMenu);
  for (const locator of await themeMenu.getByRole('menuitemradio').all()) {
    const box = await locator.boundingBox();
    expect(box).not.toBeNull();
    expect(box!.width).toBeGreaterThanOrEqual(44);
    expect(box!.height).toBeGreaterThanOrEqual(44);
    expect(box!.x + box!.width).toBeLessThanOrEqual(390);
  }

  guards.assertClean();
});

test('places the theme menu beside the username menu and keeps only one menu open', async ({
  page
}) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: [/status of 401/]
  });
  await page.setViewportSize({ width: 1280, height: 860 });

  await page.goto(`${baseURL}/login`);
  await page.getByLabel('Username').fill(adminUsername);
  await page.getByLabel('Password').fill(adminPassword);
  await page.getByRole('button', { name: 'Sign In' }).click();
  await expect(page).toHaveURL(`${baseURL}/admin`);

  const themeTrigger = page.getByRole('button', { name: /^Color theme/ });
  const userTrigger = page.getByTestId('user-menu-button');
  const themeMenu = page.getByRole('menu', { name: 'Color theme' });
  const userMenu = page.getByTestId('user-menu-dropdown');

  await expect(themeTrigger).toHaveCount(1);
  expectBesideUserMenu((await themeTrigger.boundingBox())!, (await userTrigger.boundingBox())!);

  await userTrigger.click();
  await expect(userMenu).toBeVisible();
  await themeTrigger.click();
  await expect(themeMenu).toBeVisible();
  await expect(userMenu).toBeHidden();

  await userTrigger.click();
  await expect(userMenu).toBeVisible();
  await expect(themeMenu).toBeHidden();

  // Tab out of an open theme menu closes it.
  await page.keyboard.press('Escape');
  await themeTrigger.focus();
  await page.keyboard.press('ArrowDown');
  await expect(themeMenu.getByRole('menuitemradio', { name: 'System' })).toBeFocused();
  await page.keyboard.press('Tab');
  await expect(themeMenu).toBeHidden();

  guards.assertClean();
});

function centerY(box: { y: number; height: number }): number {
  return box.y + box.height / 2;
}

// The theme trigger sits immediately left of the username menu, on the same row.
function expectBesideUserMenu(
  theme: { x: number; y: number; width: number; height: number },
  user: { x: number; y: number; width: number; height: number }
): void {
  const gap = user.x - (theme.x + theme.width);
  expect(gap).toBeGreaterThanOrEqual(0);
  expect(gap).toBeLessThanOrEqual(16);
  expect(Math.abs(centerY(theme) - centerY(user))).toBeLessThanOrEqual(4);
}
