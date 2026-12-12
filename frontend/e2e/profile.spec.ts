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

test('member saves basics, sees them after reload, and an unchanged save stays at the same version', async ({
  page
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: [/status of 401/]
  });
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'basics-member-1');

  const card = page.getByTestId('profile-basics');
  await card.getByRole('button', { name: 'Edit Basics' }).click();
  await expect(page.getByLabel('Name')).toBeFocused();
  await page.getByLabel('Name').fill('Jordan Example');
  await page.getByLabel('Headline').fill('Data Engineer');
  await page.getByLabel('Email').fill('jordan@example.com');
  await page.getByLabel('City').fill('Springfield');
  await page.getByLabel('Country Code').fill('us');
  await page.getByRole('button', { name: 'Add Link' }).click();
  await page.getByLabel('Label').fill('Portfolio');
  await page.getByLabel('URL').fill('https://example.com/jordan');
  await page.getByLabel('Tagline').fill('Builds reliable pipelines');
  await page.getByLabel('Summary', { exact: true }).fill('First paragraph.\n\nSecond paragraph.');
  await page.getByLabel('Seeking').fill('Senior data roles');
  await page.getByLabel('Monogram').fill('JE');
  await page.getByRole('button', { name: 'Save Basics' }).click();

  await expect(page.getByTestId('basics-status')).toHaveText('Basics saved.');
  await expect(page.getByTestId('basics-version')).toHaveText('v1');
  await expect(card.getByRole('button', { name: 'Edit Basics' })).toBeFocused();

  await page.reload();
  await expect(page.getByTestId('basics-version')).toHaveText('v1');
  await expect(card).toContainText('Jordan Example');
  await expect(card).toContainText('Springfield, US');
  await expect(card).toContainText('https://example.com/jordan');
  await expect(card).toContainText('Builds reliable pipelines');
  await expect(card).toContainText('Senior data roles');
  // The blank line between paragraphs survives the round trip.
  expect(await page.getByTestId('basics-summary').innerText()).toBe(
    'First paragraph.\n\nSecond paragraph.'
  );

  await card.getByRole('button', { name: 'Edit Basics' }).click();
  await expect(page.getByLabel('Summary', { exact: true })).toHaveValue(
    'First paragraph.\n\nSecond paragraph.'
  );
  // While the save is in flight the fields cannot change, so nothing typed then is lost.
  let release: () => void = () => {};
  const held = new Promise<void>((resolve) => (release = resolve));
  await page.route(
    '**/api/v1/profile/basics',
    async (route) => {
      await held;
      await route.continue();
    },
    { times: 1 }
  );
  await page.getByRole('button', { name: 'Save Basics' }).click();
  await expect(page.getByLabel('Name')).toBeDisabled();
  await expect(page.getByRole('button', { name: 'Saving' })).toBeDisabled();
  release();
  await expect(page.getByTestId('basics-status')).toHaveText('Basics saved.');
  await expect(page.getByTestId('basics-version')).toHaveText('v1');

  guards.assertClean();
});

test('a stale save keeps the typed text, warns, and Reload Latest loads the saved version', async ({
  page
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: [/status of 401/, /status of 409/]
  });
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'basics-member-2');

  await page.getByRole('button', { name: 'Edit Basics' }).click();
  // Another tab saves first.
  const status = await page.evaluate(async () => {
    const res = await fetch('/api/v1/profile/basics', {
      method: 'PUT',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        expected_version: 0,
        name: 'Saved Elsewhere',
        title: '',
        email: '',
        phone: '',
        location: {},
        links: [],
        summary_variants: [],
        custom: {}
      })
    });
    return res.status;
  });
  expect(status).toBe(200);

  await page.getByLabel('Name').fill('My Unsaved Name');
  await page.getByRole('button', { name: 'Save Basics' }).click();
  const conflict = page.getByTestId('basics-conflict');
  await expect(conflict).toBeVisible();
  await expect(conflict).toHaveAttribute('role', 'alert');
  await expect(conflict).toBeFocused();
  await expect(page.getByLabel('Name')).toHaveValue('My Unsaved Name');

  await conflict.getByRole('button', { name: 'Reload Latest' }).click();
  await expect(conflict).toHaveCount(0);
  await expect(page.getByLabel('Name')).toHaveValue('Saved Elsewhere');
  await expect(page.getByLabel('Name')).toBeFocused();
  await expect(page.getByTestId('basics-version')).toHaveText('v1');

  await page.getByLabel('Name').fill('Saved Here');
  await page.getByRole('button', { name: 'Save Basics' }).click();
  await expect(page.getByTestId('basics-version')).toHaveText('v2');
  await expect(page.getByTestId('profile-basics')).toContainText('Saved Here');

  guards.assertClean();
});

test('basics form explains client and server validation next to the field', async ({
  page
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: [/status of 401/, /status of 400/]
  });
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'basics-member-3');

  await page.getByRole('button', { name: 'Edit Basics' }).click();
  await page.getByLabel('Tagline').fill('Pitch without a summary');
  await page.getByRole('button', { name: 'Save Basics' }).click();
  const summary = page.getByLabel('Summary', { exact: true });
  await expect(summary).toBeFocused();
  await expect(summary).toHaveAttribute('aria-invalid', 'true');
  await expect(summary).toHaveAccessibleDescription(/Add a summary to keep this tagline\./);
  await summary.fill('Now there is a summary.');
  await expect(summary).toHaveAttribute('aria-invalid', 'false');

  // ftp: passes the browser's URL check; the server's http/https rule answers.
  await page.getByRole('button', { name: 'Add Link' }).click();
  await page.getByLabel('Label').fill('Files');
  await page.getByLabel('URL').fill('ftp://files.example.com');
  await page.getByRole('button', { name: 'Save Basics' }).click();
  const url = page.getByLabel('URL');
  await expect(url).toBeFocused();
  await expect(url).toHaveAccessibleDescription('URL must be an absolute http or https URL.');
  await expect(page.getByTestId('basics-version')).toHaveText('v0');

  // A blank row above the bad link must not shift the server's index onto the wrong row.
  await page.getByRole('button', { name: /^Remove link 1/ }).click();
  await page.getByRole('button', { name: 'Add Link' }).click();
  await page.getByRole('button', { name: 'Add Link' }).click();
  await page.getByLabel('Label').nth(1).fill('Files');
  await page.getByLabel('URL').nth(1).fill('ftp://files.example.com');
  await page.getByRole('button', { name: 'Save Basics' }).click();
  await expect(page.getByLabel('URL')).toHaveCount(1);
  await expect(page.getByLabel('URL')).toHaveValue('ftp://files.example.com');
  await expect(page.getByLabel('URL')).toBeFocused();
  await expect(page.getByLabel('URL')).toHaveAccessibleDescription(
    'URL must be an absolute http or https URL.'
  );

  // Browser constraint failures show inline, not as a native popup.
  await page.getByLabel('URL').fill('https://example.com/files');
  await page.getByLabel('Country Code').fill('12');
  await page.getByRole('button', { name: 'Save Basics' }).click();
  const country = page.getByLabel('Country Code');
  await expect(country).toBeFocused();
  await expect(country).toHaveAttribute('aria-invalid', 'true');
  await expect(country).toHaveAccessibleDescription(
    /Country Code must be two letters, such as US\./
  );
  await expect(page.getByLabel('Label')).toHaveAttribute('maxlength', '100');

  guards.assertClean();
});

test('meets 44x44 CSS px touch targets in the mobile basics editor', async ({ page }, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: [/status of 401/]
  });
  await page.setViewportSize({ width: 390, height: 844 });
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'basics-mobile-1');

  const edit = page.getByRole('button', { name: 'Edit Basics' });
  const editBox = (await edit.boundingBox())!;
  expect(editBox.width).toBeGreaterThanOrEqual(44);
  expect(editBox.height).toBeGreaterThanOrEqual(44);
  await edit.click();
  await page.getByRole('button', { name: 'Add Link' }).click();

  for (const locator of [
    page.getByLabel('Name'),
    page.getByLabel('Country Code'),
    page.getByLabel('URL'),
    page.getByRole('button', { name: /^Remove link 1/ }),
    page.getByRole('button', { name: 'Add Link' }),
    page.getByRole('button', { name: 'Save Basics' }),
    page.getByRole('button', { name: 'Cancel' })
  ]) {
    await locator.scrollIntoViewIfNeeded();
    const box = (await locator.boundingBox())!;
    expect(box.width).toBeGreaterThanOrEqual(44);
    expect(box.height).toBeGreaterThanOrEqual(44);
  }
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);

  guards.assertClean();
});
