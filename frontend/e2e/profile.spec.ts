import { expect, test, type Page } from '@playwright/test';
import { attachBrowserGuards, expectBrandLogo, getBaseURL, waitForTransitions } from './helpers.ts';

const adminUsername = process.env.ADMIN_USERNAME || 'e2eadmin';
const adminPassword = process.env.ADMIN_PASSWORD || 'e2e-test-password-123';
const uniqueName = (projectName: string) =>
  `p${projectName.slice(0, 3)}${Date.now().toString(36)}${Math.random().toString(36).slice(2, 6)}`;

const defaultSections = [
  { slug: 'work', title: 'Work' },
  { slug: 'education', title: 'Education' },
  { slug: 'projects', title: 'Projects' },
  { slug: 'skills', title: 'Skills' },
  { slug: 'certificates', title: 'Certificates' },
  { slug: 'awards', title: 'Awards' },
  { slug: 'publications', title: 'Publications' },
  { slug: 'volunteer', title: 'Volunteer' },
  { slug: 'languages', title: 'Languages' },
  { slug: 'interests', title: 'Interests' }
];

async function signIn(page: Page, baseURL: string, username: string, password: string) {
  await page.goto(`${baseURL}/login`);
  await page.getByLabel('Username').fill(username);
  await page.getByLabel('Password').fill(password);
  await page.getByRole('button', { name: 'Sign In' }).click();
}

async function enrollActiveMember(
  page: Page,
  baseURL: string,
  username: string,
  newPassword: string
) {
  await signIn(page, baseURL, adminUsername, adminPassword);
  await expect(page).toHaveURL(`${baseURL}/admin`);

  await page.getByLabel('Username').fill(username);
  await page.getByRole('button', { name: 'Create User' }).click();
  const field = page.getByLabel('Temporary password');
  await expect(field).toBeVisible();
  const tempPassword = await field.inputValue();

  await page.getByTestId('user-menu-button').click();
  await page.getByRole('menuitem', { name: 'Sign Out' }).click();
  await expect(page).toHaveURL(`${baseURL}/login`);

  await signIn(page, baseURL, username, tempPassword);
  await expect(page).toHaveURL(`${baseURL}/change-password`);
  await page.getByLabel('Current Password', { exact: true }).fill(tempPassword);
  await page.getByLabel('New Password', { exact: true }).fill(newPassword);
  await page.getByLabel('Confirm New Password').fill(newPassword);
  await page.getByRole('button', { name: 'Change Password' }).click();
  await expect(page).toHaveURL(`${baseURL}/profile`);
  await expectBrandLogo(page);
}

test('member opens Master Profile with Basics and ten default sections in order; admin gets 403', async ({
  page
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: [/status of 40[13]/]
  });
  const member = uniqueName(testInfo.project.name);

  await enrollActiveMember(page, baseURL, member, 'profile-member-pass-1');

  await expect(page.getByRole('link', { name: 'Profile' })).toBeVisible();
  await expect(page.getByRole('link', { name: 'Users' })).toHaveCount(0);
  await expect(page.getByTestId('profile-basics')).toBeVisible();
  await expect(page.getByTestId('basics-version')).toHaveText('v0');
  await expect(page.getByTestId('basics-empty')).toBeVisible();

  const sections = page.getByTestId('profile-section');
  await expect(sections).toHaveCount(10);
  for (let i = 0; i < defaultSections.length; i++) {
    const section = sections.nth(i);
    await expect(section).toHaveAttribute('data-section-slug', defaultSections[i].slug);
    await expect(section.getByRole('heading', { level: 2 })).toHaveText(defaultSections[i].title);
  }

  // Visiting / routes the signed-in member back to /profile.
  await page.goto(`${baseURL}/`);
  await expect(page).toHaveURL(`${baseURL}/profile`);

  // Sign out and verify admin cannot open /profile and receives 403 from GET /api/v1/profile.
  await page.getByTestId('user-menu-button').click();
  await page.getByRole('menuitem', { name: 'Sign Out' }).click();
  await expect(page).toHaveURL(`${baseURL}/login`);

  await signIn(page, baseURL, adminUsername, adminPassword);
  await expect(page).toHaveURL(`${baseURL}/admin`);
  await expect(page.getByRole('link', { name: 'Profile' })).toHaveCount(0);

  await page.goto(`${baseURL}/profile`);
  await expect(page).toHaveURL(`${baseURL}/admin`);

  const status = await page.evaluate(async () => {
    const res = await fetch('/api/v1/profile', { credentials: 'same-origin' });
    return res.status;
  });
  expect(status).toBe(403);

  guards.assertClean();
});

test('meets 44x44 CSS px touch targets on mobile Master Profile navigation', async ({
  page
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: [/status of 401/]
  });
  await page.setViewportSize({ width: 390, height: 844 });
  const member = uniqueName(testInfo.project.name);

  await enrollActiveMember(page, baseURL, member, 'mobile-member-pass-1');

  const mobileNav = page.getByRole('navigation', { name: 'Profile sections (mobile)' });
  await expect(mobileNav).toBeVisible();

  for (const locator of [
    page.getByRole('link', { name: 'Profile', exact: true }),
    mobileNav.getByRole('link', { name: 'Basics' }),
    mobileNav.getByRole('link', { name: 'Work' }),
    mobileNav.getByRole('link', { name: 'Education' })
  ]) {
    const box = await locator.boundingBox();
    expect(box).not.toBeNull();
    expect(box!.width).toBeGreaterThanOrEqual(44);
    expect(box!.height).toBeGreaterThanOrEqual(44);
  }

  guards.assertClean();
});

test('keeps the mobile top bar within 390px for a maximum-length username', async ({
  page
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: [/status of 401/]
  });
  await page.setViewportSize({ width: 390, height: 844 });
  // Usernames allow up to 32 characters; pad the unique name with wide glyphs to the limit.
  const member = uniqueName(testInfo.project.name).padEnd(32, 'w');

  await enrollActiveMember(page, baseURL, member, 'long-name-member-pass-1');

  const userButton = page.getByTestId('user-menu-button');
  const themeButton = page.getByRole('button', { name: /^Color theme/ });
  const brand = page.getByRole('link', { name: 'Chitragupta' });
  const brandBox = (await brand.boundingBox())!;
  // The wordmark must render in full rather than be squeezed and clipped by the controls.
  expect(await brand.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
  await expect(page.getByTestId('signed-in-user')).toHaveCSS('text-overflow', 'ellipsis');
  const themeBox = (await themeButton.boundingBox())!;
  const userBox = (await userButton.boundingBox())!;

  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
  expect(userBox.x + userBox.width).toBeLessThanOrEqual(390);
  expect(themeBox.x).toBeGreaterThanOrEqual(brandBox.x + brandBox.width);
  expect(userBox.x).toBeGreaterThanOrEqual(themeBox.x + themeBox.width);
  for (const box of [themeBox, userBox]) {
    expect(box.width).toBeGreaterThanOrEqual(44);
    expect(box.height).toBeGreaterThanOrEqual(44);
  }
  await expect(page.getByTestId('signed-in-user')).toHaveText(member);

  // The right-aligned theme menu stays on screen.
  await themeButton.click();
  const themeMenu = page.getByRole('menu', { name: 'Color theme' });
  await waitForTransitions(themeMenu);
  for (const item of await themeMenu.getByRole('menuitemradio').all()) {
    const box = (await item.boundingBox())!;
    expect(box.x).toBeGreaterThanOrEqual(0);
    expect(box.x + box.width).toBeLessThanOrEqual(390);
  }

  guards.assertClean();
});
