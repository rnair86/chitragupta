import { expect, test, type Page } from '@playwright/test';
import {
  adminPassword,
  adminUsername,
  attachBrowserGuards,
  enrollActiveMember,
  getBaseURL,
  signIn,
  waitForTransitions,
  memberHeaders
} from './helpers.ts';

const uniqueName = (projectName: string) =>
  `p${projectName.slice(0, 3)}${Date.now().toString(36)}${Math.random().toString(36).slice(2, 6)}`;

test('seeded member preserves a stale draft until reload in two tabs', async ({
  page,
  context
}, testInfo) => {
  test.skip(
    testInfo.project.name !== 'chromium',
    'One shared seeded account is used across browser projects'
  );
  const password = process.env.E2E_SEED_PASSWORD;
  if (!password) throw new Error('Missing seeded test credential');
  const baseURL = getBaseURL();
  const savedName = `Alex Saved ${testInfo.retry}`;
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: [/status of 401/, /status of 409/]
  });
  await signIn(page, baseURL, 'demo', password);
  await expect(page.getByTestId('profile-basics')).toBeVisible();
  const other = await context.newPage();
  const otherGuards = await attachBrowserGuards(other, new URL(baseURL).origin, {
    allowedConsoleErrors: [/status of 401/, /status of 409/]
  });
  await other.goto(`${baseURL}/profile`);
  await page.getByRole('button', { name: 'Edit Basics' }).click();
  await other.getByRole('button', { name: 'Edit Basics' }).click();
  await page.getByLabel('Name', { exact: true }).fill(savedName);
  await page.getByRole('button', { name: 'Save Basics' }).click();
  await expect(page.getByTestId('profile-basics')).toContainText(savedName);
  await other.getByLabel('Name', { exact: true }).fill('Alex Draft');
  await other.getByRole('button', { name: 'Save Basics' }).click();
  const conflict = other.getByTestId('basics-conflict');
  await expect(conflict).toContainText('discard');
  await expect(other.getByLabel('Name', { exact: true })).toHaveValue('Alex Draft');
  await conflict.getByRole('button', { name: 'Reload Latest' }).click();
  await expect(other.getByLabel('Name', { exact: true })).toHaveValue(savedName);
  guards.assertClean();
  otherGuards.assertClean();
  await other.close();
});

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
  await expect(page.getByTestId('entry-row')).toHaveCount(0);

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

  const status = await page.evaluate(
    async (member) => {
      const res = await fetch('/api/v1/profile', { credentials: 'same-origin', headers: member });
      return res.status;
    },
    await memberHeaders(page)
  );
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
  await expect(page.getByLabel('Name', { exact: true })).toBeFocused();
  await page.getByLabel('Name', { exact: true }).fill('Jordan Example');
  await page.getByLabel('Headline').fill('Data Engineer');
  await page.getByLabel('Email').fill('jordan@example.com');
  await page.getByLabel('City').fill('Springfield');
  await page.getByLabel('Country Code').fill('us');
  await page.getByRole('button', { name: 'Add Link' }).click();
  await page.getByLabel('Label').fill('Portfolio');
  await page.getByLabel('URL').fill('https://example.com/jordan');
  await page.getByRole('button', { name: 'Add Introduction' }).click();
  await expect(page.getByLabel('Introduction Name')).toBeFocused();
  await page.getByLabel('Introduction Name').fill('Default');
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
  await expect(page.getByLabel('Name', { exact: true })).toBeDisabled();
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
  const status = await page.evaluate(
    async (member) => {
      const res = await fetch('/api/v1/profile/basics', {
        method: 'PUT',
        credentials: 'same-origin',
        headers: { ...member, 'Content-Type': 'application/json' },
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
    },
    await memberHeaders(page)
  );
  expect(status).toBe(200);

  await page.getByLabel('Name', { exact: true }).fill('My Unsaved Name');
  await page.getByRole('button', { name: 'Save Basics' }).click();
  const conflict = page.getByTestId('basics-conflict');
  await expect(conflict).toBeVisible();
  await expect(conflict).toHaveAttribute('role', 'alert');
  await expect(conflict).toBeFocused();
  await expect(page.getByLabel('Name', { exact: true })).toHaveValue('My Unsaved Name');

  await conflict.getByRole('button', { name: 'Reload Latest' }).click();
  await expect(conflict).toHaveCount(0);
  await expect(page.getByLabel('Name', { exact: true })).toHaveValue('Saved Elsewhere');
  await expect(page.getByLabel('Name', { exact: true })).toBeFocused();
  await expect(page.getByTestId('basics-version')).toHaveText('v1');

  await page.getByLabel('Name', { exact: true }).fill('Saved Here');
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
  await page.getByRole('button', { name: 'Add Introduction' }).click();
  await page.getByLabel('Introduction Name').fill('Default');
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
  await page.getByRole('button', { name: 'Add Introduction' }).click();
  await page.getByRole('button', { name: 'Add Introduction' }).click();
  await page.getByRole('button', { name: 'Remove introduction 2' }).click();

  for (const locator of [
    page.getByRole('button', { name: 'Remove introduction 1' }),
    page.getByRole('button', { name: 'Undo removing Introduction 2' }),
    page.getByRole('button', { name: 'Add Introduction' }),
    page.getByLabel('Introduction Name'),
    page.getByLabel('Tagline'),
    page.getByLabel('Name', { exact: true }),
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

type Variant = { id: string; name: string; headline?: string; summary: string };

async function savedVariants(page: Page): Promise<Variant[]> {
  const response = await page.request.get(`${getBaseURL()}/api/v1/profile`, {
    headers: await memberHeaders(page)
  });
  expect(response.status()).toBe(200);
  const { basics } = (await response.json()) as { basics: { summary_variants: Variant[] } };
  return basics.summary_variants;
}

async function addIntroduction(page: Page, name: string, summary: string, tagline = '') {
  await page.getByRole('button', { name: 'Add Introduction' }).click();
  const card = page.getByRole('group', { name: /^Introduction \d+$/ }).last();
  await card.getByLabel('Introduction Name').fill(name);
  await card.getByLabel('Tagline').fill(tagline);
  await card.getByLabel('Summary').fill(summary);
}

// Two tests rather than one: each journey is many clicks, and together they fill WebKit's whole
// test timeout on a CI runner.
async function openIntroductions(page: Page, projectName: string) {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: [/status of 401/, /status of 400/]
  });
  await enrollActiveMember(page, baseURL, uniqueName(projectName), 'intro-member-1');

  const card = page.getByTestId('profile-basics');
  const edit = card.getByRole('button', { name: 'Edit Basics' });
  const save = page.getByRole('button', { name: 'Save Basics' });
  const intro = (n: number) => page.getByRole('group', { name: `Introduction ${n}`, exact: true });
  return { guards, card, edit, save, intro };
}

test('introductions show errors on their card', async ({ page }, testInfo) => {
  const { guards, edit, save, intro } = await openIntroductions(page, testInfo.project.name);

  await edit.click();
  await addIntroduction(page, 'Backend', 'Builds services.');
  await addIntroduction(page, '', '', 'Typed tagline');
  await save.click();
  const name = intro(2).getByLabel('Introduction Name');
  await expect(name).toBeFocused();
  await expect(name).toHaveAccessibleDescription('Add a name for this introduction.');
  await expect(intro(2).getByLabel('Summary')).toHaveAccessibleDescription(
    /Add a summary to keep this tagline\./
  );
  await expect(intro(2).getByLabel('Tagline')).toHaveValue('Typed tagline');
  await expect(intro(1).getByLabel('Introduction Name')).toHaveAttribute('aria-invalid', 'false');
  await expect(page.getByTestId('basics-version')).toHaveText('v0');

  // The server counts only the rows it was sent, so its index 1 is the third card here.
  await name.fill('Data');
  await intro(2).getByLabel('Summary').fill('Builds pipelines.');
  await addIntroduction(page, 'Lead', 'Leads teams.');
  await page.getByRole('button', { name: 'Remove introduction 1, Backend' }).click();
  await page.route(
    '**/api/v1/profile/basics',
    (route) =>
      route.fulfill({
        status: 400,
        json: {
          code: 'invalid_input',
          message: 'Some fields are not valid',
          details: [{ field: 'summary_variants.name', index: 1, message: 'is not allowed' }]
        }
      }),
    { times: 1 }
  );
  await save.click();
  const refused = intro(3).getByLabel('Introduction Name');
  await expect(refused).toBeFocused();
  await expect(refused).toHaveAccessibleDescription('Introduction Name is not allowed.');
  await expect(refused).toHaveValue('Lead');

  // Another card can go without losing this mark; removing the marked card clears the alert.
  const alert = page.getByTestId('basics-form-error');
  await page.getByRole('button', { name: 'Remove introduction 2, Data' }).click();
  await expect(refused).toHaveAccessibleDescription('Introduction Name is not allowed.');
  await expect(alert).toBeVisible();
  await refused.fill('  Lead  ');
  await refused.fill('Lead');
  await addIntroduction(page, '  Padded  ', '');
  await save.click();
  await expect(alert).toBeVisible();
  await page.getByRole('button', { name: 'Remove introduction 4, Padded', exact: true }).click();
  await expect(alert).toHaveCount(0);
  guards.assertClean();
});

test('introductions are added, edited and removed keeping IDs', async ({ page }, testInfo) => {
  const { guards, card, edit, save, intro } = await openIntroductions(page, testInfo.project.name);

  await edit.click();
  await addIntroduction(page, 'Backend', 'Builds services.', 'Services that stay up');
  await addIntroduction(page, 'Data', 'Builds pipelines.');
  await save.click();
  await expect(page.getByTestId('basics-status')).toHaveText('Basics saved.');
  const first = await savedVariants(page);
  expect(first.map((v) => v.name)).toEqual(['Backend', 'Data']);
  const listed = card.getByTestId('basics-introduction');
  await expect(listed).toHaveCount(2);
  await expect(listed.nth(0)).toContainText('Backend');
  await expect(listed.nth(0)).toContainText('Services that stay up');
  await expect(listed.nth(0)).toContainText('Builds services.');
  await expect(listed.nth(1)).toContainText('Data');
  await expect(listed.nth(1)).toContainText('Builds pipelines.');

  await page.reload();
  await edit.click();
  await intro(2).getByLabel('Summary').fill('Builds reliable pipelines.');
  await save.click();
  await expect(page.getByTestId('basics-version')).toHaveText('v2');
  expect(await savedVariants(page)).toEqual([
    first[0],
    { ...first[1], summary: 'Builds reliable pipelines.' }
  ]);

  // A removed introduction can be taken back before Save, and Cancel keeps it.
  await edit.click();
  await page.getByRole('button', { name: 'Remove introduction 1, Backend' }).click();
  const undo = page.getByRole('button', { name: 'Undo removing Backend' });
  await expect(undo).toBeFocused();
  await undo.click();
  await expect(intro(1).getByLabel('Introduction Name')).toBeFocused();
  await expect(intro(1).getByLabel('Summary')).toHaveValue('Builds services.');
  await page.getByRole('button', { name: 'Remove introduction 1, Backend' }).click();
  await page.getByRole('button', { name: 'Cancel' }).click();
  await page.reload();
  expect((await savedVariants(page)).map((v) => v.name)).toEqual(['Backend', 'Data']);

  await edit.click();
  await addIntroduction(page, 'Lead', 'Leads teams.');
  await page.getByRole('button', { name: 'Remove introduction 1, Backend' }).click();
  await save.click();
  await expect(page.getByTestId('basics-version')).toHaveText('v3');
  await page.reload();
  const last = await savedVariants(page);
  expect(last.map((v) => v.name)).toEqual(['Data', 'Lead']);
  expect(last[0].id).toBe(first[1].id);
  await edit.click();
  await expect(intro(2).getByLabel('Introduction Name')).toHaveValue('Lead');
  await expect(page.getByRole('group', { name: /^Introduction \d+$/ })).toHaveCount(2);

  guards.assertClean();
});

test('twenty introductions are listed within a phone width and no more are offered', async ({
  page
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: [/status of 401/]
  });
  await page.setViewportSize({ width: 390, height: 844 });
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'intro-member-3');

  const headers = await memberHeaders(page);
  const response = await page.request.put(`${baseURL}/api/v1/profile/basics`, {
    headers: { ...headers, Origin: new URL(baseURL).origin },
    data: {
      expected_version: 0,
      name: '',
      title: '',
      email: '',
      phone: '',
      location: {},
      links: [],
      summary_variants: [
        {
          name: 'N'.repeat(100),
          headline: 'T'.repeat(200),
          summary: 'First.\n\nSecond paragraph.'
        },
        ...Array.from({ length: 19 }, (_, i) => ({ name: `Role ${i + 2}`, summary: 'Summary.' }))
      ],
      custom: {}
    }
  });
  expect(response.status()).toBe(200);
  await page.reload();
  const listed = page.getByTestId('basics-introduction');
  await expect(listed).toHaveCount(20);
  expect(await listed.first().getByTestId('basics-summary').innerText()).toBe(
    'First.\n\nSecond paragraph.'
  );
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
  await page.getByRole('button', { name: 'Edit Basics' }).click();

  const add = page.getByRole('button', { name: 'Add Introduction' });
  await expect(page.getByRole('group', { name: /^Introduction \d+$/ })).toHaveCount(20);
  await expect(add).toHaveCount(0);
  await page.getByRole('button', { name: 'Remove introduction 20, Role 20' }).click();
  await add.click();
  await expect(add).toHaveCount(0);
  // Taking the removed one back would make twenty-one.
  await expect(page.getByRole('button', { name: 'Undo removing Role 20' })).toBeDisabled();

  guards.assertClean();
});

async function workSection(page: Page) {
  const work = page.locator('[data-section-slug="work"]');
  await work.scrollIntoViewIfNeeded();
  return work;
}

async function addWorkEntry(page: Page) {
  const work = await workSection(page);
  await work.getByRole('button', { name: 'Add Work entry' }).click();
  const form = work.getByTestId('entry-form');
  await expect(form.getByLabel('Company')).toBeFocused();
  await form.getByLabel('Company').fill('Example Robotics');
  await form.getByLabel('Position').fill('Data Engineer');
  await form.getByLabel('Employment Type').selectOption({ label: 'Full-time' });
  await form.getByLabel('Start Date').fill('2022-03');
  await form.getByRole('button', { name: 'Add Highlight' }).click();
  await form.getByLabel('Highlight 1', { exact: true }).fill('Cut batch time.');
  await form.getByRole('button', { name: 'Add Highlight' }).click();
  await form.getByLabel('Highlight 2', { exact: true }).fill('Mentored two engineers.');
  await form.getByRole('button', { name: 'Add Entry' }).click();
  await expect(work.getByTestId('entry-form')).toHaveCount(0);
  await expect(work.getByTestId('section-status')).toHaveText('Entry added.');
  return work;
}

test('member adds a work entry, reorders and edits highlights, then deletes it', async ({
  page
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: [/status of 401/]
  });
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'entry-member-1');

  const work = await addWorkEntry(page);
  const row = work.getByTestId('entry-row');
  await expect(row).toHaveCount(1);
  await expect(row).toContainText('Data Engineer');
  await expect(row.getByTestId('entry-version')).toHaveText('v1');

  const idsBefore = await page.evaluate(
    async (member) => {
      const profile = await (await fetch('/api/v1/profile', { headers: member })).json();
      const entry = profile.sections.find((s: { slug: string }) => s.slug === 'work').entries[0];
      return entry.data.highlights.map((h: { id: string }) => h.id) as string[];
    },
    await memberHeaders(page)
  );
  expect(idsBefore).toHaveLength(2);

  await row.getByRole('button', { name: 'Edit Data Engineer' }).click();
  const form = work.getByTestId('entry-form');
  await expect(form.getByLabel('Employment Type')).toHaveValue('full_time');
  await form.getByRole('button', { name: 'Move highlight 2 up' }).click();
  // At the top the pressed button disables, so focus moves to the row's other arrow.
  await expect(form.getByRole('button', { name: 'Move highlight 1 down' })).toBeFocused();
  await expect(form.getByRole('status')).toHaveText('Highlight moved to position 1 of 2.');
  await form.getByLabel('Highlight 2', { exact: true }).fill('Cut batch time by 80%.');
  await form.getByRole('button', { name: 'Add Highlight' }).click();
  await form.getByLabel('Highlight 3', { exact: true }).fill('Wrote the on-call guide.');
  await form.getByRole('button', { name: 'Save Entry' }).click();
  await expect(work.getByTestId('section-status')).toHaveText('Entry saved.');
  await expect(row.getByTestId('entry-version')).toHaveText('v2');
  await expect(row.getByRole('button', { name: 'Edit Data Engineer' })).toBeFocused();

  await page.reload();
  const afterReload = await page.evaluate(
    async (member) => {
      const profile = await (await fetch('/api/v1/profile', { headers: member })).json();
      const entry = profile.sections.find((s: { slug: string }) => s.slug === 'work').entries[0];
      return entry.data.highlights as { id: string; text: string }[];
    },
    await memberHeaders(page)
  );
  expect(afterReload.map((h) => h.text)).toEqual([
    'Mentored two engineers.',
    'Cut batch time by 80%.',
    'Wrote the on-call guide.'
  ]);
  // Kept highlights keep their IDs across the reorder and the text edit.
  expect(afterReload.slice(0, 2).map((h) => h.id)).toEqual([idsBefore[1], idsBefore[0]]);
  expect(idsBefore).not.toContain(afterReload[2].id);

  const reloaded = await workSection(page);
  await reloaded.getByRole('button', { name: 'Delete Data Engineer' }).click();
  const dialog = page.getByTestId('delete-dialog');
  await expect(dialog).toBeVisible();
  await expect(dialog).toContainText(
    'Data Engineer will be removed from Work. Earlier profile revisions keep their copy.'
  );
  await expect(dialog.getByRole('button', { name: 'Keep Entry' })).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(dialog).toBeHidden();
  await expect(reloaded.getByTestId('entry-row')).toHaveCount(1);

  await reloaded.getByRole('button', { name: 'Delete Data Engineer' }).click();
  await dialog.getByRole('button', { name: 'Delete Entry' }).click();
  await expect(dialog).toBeHidden();
  await expect(reloaded.getByTestId('entry-row')).toHaveCount(0);
  await expect(reloaded.getByTestId('section-status')).toHaveText('Entry deleted.');
  await expect(reloaded.getByRole('button', { name: 'Add Work entry' })).toBeFocused();

  await page.reload();
  await expect((await workSection(page)).getByTestId('entry-row')).toHaveCount(0);

  guards.assertClean();
});

test('a stale entry save keeps the typed text, warns, and Reload Latest discards it', async ({
  page
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: [/status of 401/, /status of 409/]
  });
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'entry-member-2');
  const work = await addWorkEntry(page);

  await work.getByRole('button', { name: 'Edit Data Engineer' }).click();
  // Another tab saves first.
  const status = await page.evaluate(
    async (member) => {
      const profile = await (await fetch('/api/v1/profile', { headers: member })).json();
      const entry = profile.sections.find((s: { slug: string }) => s.slug === 'work').entries[0];
      const res = await fetch(`/api/v1/profile/entries/${entry.id}`, {
        method: 'PUT',
        headers: { ...member, 'Content-Type': 'application/json' },
        body: JSON.stringify({
          expected_version: entry.version,
          data: { ...entry.data, position: 'Saved Elsewhere' }
        })
      });
      return res.status;
    },
    await memberHeaders(page)
  );
  expect(status).toBe(200);

  const form = work.getByTestId('entry-form');
  await form.getByLabel('Position').fill('My Unsaved Title');
  await form.getByLabel('Compact (one line on resumes)').check();
  await form.getByRole('button', { name: 'Save Entry' }).click();
  const conflict = form.getByTestId('entry-conflict');
  await expect(conflict).toBeVisible();
  await expect(conflict).toHaveAttribute('role', 'alert');
  await expect(conflict).toBeFocused();
  await expect(conflict).toContainText('This entry changed elsewhere. Reload to continue.');
  await expect(conflict).toContainText('discards your edits');
  await expect(form.getByLabel('Position')).toHaveValue('My Unsaved Title');
  await expect(form.getByLabel('Compact (one line on resumes)')).toBeChecked();

  await conflict.getByRole('button', { name: 'Reload Latest' }).click();
  await expect(conflict).toHaveCount(0);
  await expect(form.getByLabel('Position')).toHaveValue('Saved Elsewhere');
  await expect(form.getByLabel('Compact (one line on resumes)')).not.toBeChecked();
  await expect(form.getByLabel('Company')).toBeFocused();

  await form.getByLabel('Position').fill('Saved Here');
  await form.getByRole('button', { name: 'Save Entry' }).click();
  await expect(work.getByTestId('entry-version')).toHaveText('v3');
  await expect(work.getByTestId('entry-row')).toContainText('Saved Here');

  guards.assertClean();
});

test('meets 44x44 CSS px touch targets in the mobile entry editor and conflict state', async ({
  page
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: [/status of 401/, /status of 409/]
  });
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'entry-member-3');
  await page.setViewportSize({ width: 390, height: 844 });
  const work = await addWorkEntry(page);

  const expectTarget = async (locator: ReturnType<Page['locator']>) => {
    await locator.scrollIntoViewIfNeeded();
    const box = (await locator.boundingBox())!;
    expect(box.width).toBeGreaterThanOrEqual(44);
    expect(box.height).toBeGreaterThanOrEqual(44);
  };

  await expectTarget(work.getByRole('button', { name: 'Add Work entry' }));
  await expectTarget(work.getByRole('button', { name: 'Edit Data Engineer' }));
  await expectTarget(work.getByRole('button', { name: 'Delete Data Engineer' }));

  await work.getByRole('button', { name: 'Edit Data Engineer' }).click();
  const form = work.getByTestId('entry-form');
  for (const name of [
    'Move highlight 1 down',
    'Move highlight 2 up',
    'Remove highlight 1',
    'Add Highlight',
    'Save Entry',
    'Cancel'
  ]) {
    await expectTarget(form.getByRole('button', { name }));
  }
  await expectTarget(form.getByLabel('Highlight 1', { exact: true }));
  await expectTarget(form.getByLabel('Employment Type'));
  await expectTarget(form.locator('.check-row'));

  await page.evaluate(
    async (member) => {
      const profile = await (await fetch('/api/v1/profile', { headers: member })).json();
      const entry = profile.sections.find((s: { slug: string }) => s.slug === 'work').entries[0];
      await fetch(`/api/v1/profile/entries/${entry.id}`, {
        method: 'PUT',
        headers: { ...member, 'Content-Type': 'application/json' },
        body: JSON.stringify({
          expected_version: entry.version,
          data: { ...entry.data, position: 'Elsewhere' }
        })
      });
    },
    await memberHeaders(page)
  );
  await form.getByRole('button', { name: 'Save Entry' }).click();
  await expect(form.getByTestId('entry-conflict')).toBeVisible();
  await expectTarget(form.getByRole('button', { name: 'Reload Latest' }));
  await form.getByRole('button', { name: 'Reload Latest' }).click();
  await form.getByRole('button', { name: 'Cancel' }).click();

  await work.getByRole('button', { name: 'Delete Elsewhere' }).click();
  const dialog = page.getByTestId('delete-dialog');
  await expectTarget(dialog.getByRole('button', { name: 'Delete Entry' }));
  await expectTarget(dialog.getByRole('button', { name: 'Keep Entry' }));
  const dialogBox = (await dialog.boundingBox())!;
  expect(dialogBox.x).toBeGreaterThanOrEqual(0);
  expect(dialogBox.x + dialogBox.width).toBeLessThanOrEqual(390);

  guards.assertClean();
});

test('an open edit keeps its draft when the entry is deleted elsewhere and the page refreshes', async ({
  page
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: [/status of 401/, /status of 404/]
  });
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'entry-member-4');
  const work = await addWorkEntry(page);
  // A second entry gives the member something else to delete while editing the first.
  await page.evaluate(
    async (member) => {
      const profile = await (await fetch('/api/v1/profile', { headers: member })).json();
      const section = profile.sections.find((s: { slug: string }) => s.slug === 'work');
      await fetch(`/api/v1/profile/sections/${section.id}/entries`, {
        method: 'POST',
        headers: { ...member, 'Content-Type': 'application/json' },
        body: JSON.stringify({
          data: { name: 'Fictional Freight', position: 'Analyst', startDate: '2019' }
        })
      });
    },
    await memberHeaders(page)
  );
  await page.reload();
  await expect(work.getByTestId('entry-row')).toHaveCount(2);

  await work.getByRole('button', { name: 'Edit Data Engineer' }).click();
  const form = work.getByTestId('entry-form');
  await form.getByLabel('Position').fill('Draft Title');
  // Another tab deletes the entry being edited.
  await page.evaluate(
    async (member) => {
      const profile = await (await fetch('/api/v1/profile', { headers: member })).json();
      const entry = profile.sections
        .find((s: { slug: string }) => s.slug === 'work')
        .entries.find((e: { data: { position: string } }) => e.data.position === 'Data Engineer');
      await fetch(`/api/v1/profile/entries/${entry.id}?expected_version=${entry.version}`, {
        method: 'DELETE',
        headers: member
      });
    },
    await memberHeaders(page)
  );

  // Deleting the other entry refreshes the page data; the open draft must survive it.
  await work.getByRole('button', { name: 'Delete Analyst' }).click();
  await page.getByTestId('delete-dialog').getByRole('button', { name: 'Delete Entry' }).click();
  await expect(work.getByTestId('section-status')).toHaveText('Entry deleted.');
  await expect(form.getByLabel('Position')).toHaveValue('Draft Title');

  await form.getByRole('button', { name: 'Save Entry' }).click();
  const conflict = form.getByTestId('entry-conflict');
  await expect(conflict).toContainText('This entry was deleted elsewhere.');
  await expect(form.getByLabel('Position')).toHaveValue('Draft Title');
  await conflict.getByRole('button', { name: 'Reload Latest' }).click();
  await expect(work.getByTestId('entry-form')).toHaveCount(0);
  await expect(work.getByTestId('section-status')).toHaveText('That entry was deleted elsewhere.');
  await expect(work.getByTestId('entry-row')).toHaveCount(0);

  guards.assertClean();
});

test('a failed Reload Latest keeps the unsaved draft and says so', async ({ page }, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: [/status of 401/, /status of 409/, /status of 500/]
  });
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'entry-member-5');
  const work = await addWorkEntry(page);

  await work.getByRole('button', { name: 'Edit Data Engineer' }).click();
  await page.evaluate(
    async (member) => {
      const profile = await (await fetch('/api/v1/profile', { headers: member })).json();
      const entry = profile.sections.find((s: { slug: string }) => s.slug === 'work').entries[0];
      await fetch(`/api/v1/profile/entries/${entry.id}`, {
        method: 'PUT',
        headers: { ...member, 'Content-Type': 'application/json' },
        body: JSON.stringify({
          expected_version: entry.version,
          data: { ...entry.data, position: 'Saved Elsewhere' }
        })
      });
    },
    await memberHeaders(page)
  );
  const form = work.getByTestId('entry-form');
  await form.getByLabel('Position').fill('Keep This Draft');
  await form.getByRole('button', { name: 'Save Entry' }).click();
  await expect(form.getByTestId('entry-conflict')).toBeVisible();

  const failProfile = (url: URL) => url.pathname === '/api/v1/profile';
  await page.route(failProfile, (route) =>
    route.fulfill({
      status: 500,
      contentType: 'application/json',
      body: '{"code":"internal","message":"Internal error"}'
    })
  );
  await form.getByRole('button', { name: 'Reload Latest' }).click();
  await expect(form.getByTestId('entry-form-error')).toContainText(
    'Could not load the latest entry'
  );
  await expect(form.getByTestId('entry-form-error')).toBeFocused();
  await expect(form.getByLabel('Position')).toHaveValue('Keep This Draft');
  await expect(page.getByTestId('profile-refresh-error')).toBeVisible();

  await page.unroute(failProfile);
  await form.getByRole('button', { name: 'Reload Latest' }).click();
  await expect(form.getByLabel('Position')).toHaveValue('Saved Elsewhere');
  await expect(page.getByTestId('profile-refresh-error')).toHaveCount(0);

  guards.assertClean();
});

test('a stale delete moves focus to Reload Latest inside the dialog', async ({
  page
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: [/status of 401/, /status of 409/]
  });
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'entry-member-6');
  const work = await addWorkEntry(page);
  await page.evaluate(
    async (member) => {
      const profile = await (await fetch('/api/v1/profile', { headers: member })).json();
      const entry = profile.sections.find((s: { slug: string }) => s.slug === 'work').entries[0];
      await fetch(`/api/v1/profile/entries/${entry.id}`, {
        method: 'PUT',
        headers: { ...member, 'Content-Type': 'application/json' },
        body: JSON.stringify({
          expected_version: entry.version,
          data: { ...entry.data, location: 'Elsewhere' }
        })
      });
    },
    await memberHeaders(page)
  );

  await work.getByRole('button', { name: 'Delete Data Engineer' }).click();
  const dialog = page.getByTestId('delete-dialog');
  await expect(dialog.getByRole('heading', { level: 2 })).toHaveText('Delete this entry?');
  await dialog.getByRole('button', { name: 'Delete Entry' }).click();
  await expect(dialog.getByRole('alert')).toContainText('This entry changed elsewhere.');
  await expect(dialog.getByRole('button', { name: 'Reload Latest' })).toBeFocused();
  await dialog.getByRole('button', { name: 'Reload Latest' }).click();
  await expect(dialog).toBeHidden();
  await expect(work.getByTestId('entry-version')).toHaveText('v2');

  guards.assertClean();
});

test('editing an entry keeps a large custom number it was created with', async ({
  page
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: [/status of 401/]
  });
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'entry-member-7');
  const created = await page.evaluate(
    async (member) => {
      const profile = await (await fetch('/api/v1/profile', { headers: member })).json();
      const section = profile.sections.find((s: { slug: string }) => s.slug === 'work');
      const res = await fetch(`/api/v1/profile/sections/${section.id}/entries`, {
        method: 'POST',
        headers: { ...member, 'Content-Type': 'application/json' },
        // Sent as raw text so the 1e20 token reaches the server exactly as an API client wrote it.
        body: '{"data":{"name":"Acme","position":"Engineer","startDate":"2020","custom":{"big":1e20}}}'
      });
      return res.status;
    },
    await memberHeaders(page)
  );
  expect(created).toBe(201);
  await page.reload();

  const work = await workSection(page);
  await work.getByRole('button', { name: 'Edit Engineer' }).click();
  const form = work.getByTestId('entry-form');
  await form.getByLabel('Position').fill('Staff Engineer');
  await form.getByRole('button', { name: 'Save Entry' }).click();
  await expect(work.getByTestId('section-status')).toHaveText('Entry saved.');
  await expect(work.getByTestId('entry-version')).toHaveText('v2');

  const big = await page.evaluate(
    async (member) => {
      const profile = await (await fetch('/api/v1/profile', { headers: member })).json();
      return profile.sections.find((s: { slug: string }) => s.slug === 'work').entries[0].data
        .custom.big;
    },
    await memberHeaders(page)
  );
  expect(big).toBe(1e20);

  guards.assertClean();
});

test('two quick submits of a new entry create it once', async ({ page }, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: [/status of 401/]
  });
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'entry-member-8');
  const work = await workSection(page);
  await work.getByRole('button', { name: 'Add Work entry' }).click();
  const form = work.getByTestId('entry-form');
  await form.getByLabel('Company').fill('Acme');
  await form.getByLabel('Position').fill('Engineer');
  await form.getByLabel('Start Date').fill('2020');
  await form.evaluate((el: HTMLFormElement) => {
    el.requestSubmit();
    el.requestSubmit();
  });
  await expect(work.getByTestId('section-status')).toHaveText('Entry added.');

  const count = await page.evaluate(
    async (member) => {
      const profile = await (await fetch('/api/v1/profile', { headers: member })).json();
      return profile.sections.find((s: { slug: string }) => s.slug === 'work').entries.length;
    },
    await memberHeaders(page)
  );
  expect(count).toBe(1);

  guards.assertClean();
});

test('a save whose refresh fails still shows the saved entry', async ({ page }, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: [/status of 401/, /status of 500/]
  });
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'entry-member-9');
  const work = await workSection(page);
  await work.getByRole('button', { name: 'Add Work entry' }).click();
  const form = work.getByTestId('entry-form');
  await form.getByLabel('Company').fill('Acme');
  await form.getByLabel('Position').fill('Engineer');
  await form.getByLabel('Start Date').fill('2020');

  const failProfile = (url: URL) => url.pathname === '/api/v1/profile';
  await page.route(failProfile, (route) =>
    route.fulfill({
      status: 500,
      contentType: 'application/json',
      body: '{"code":"internal","message":"Internal error"}'
    })
  );
  await form.getByRole('button', { name: 'Add Entry' }).click();
  await expect(work.getByTestId('section-status')).toHaveText('Entry added.');
  await expect(page.getByTestId('profile-refresh-error')).toBeVisible();
  await expect(work.getByTestId('entry-row')).toHaveCount(1);
  await expect(work.getByTestId('entry-row')).toContainText('Engineer');

  await page.unroute(failProfile);
  await page
    .getByTestId('profile-refresh-error')
    .getByRole('button', { name: 'Try Again' })
    .click();
  await expect(page.getByTestId('profile-refresh-error')).toHaveCount(0);
  await expect(work.getByTestId('entry-row')).toHaveCount(1);

  guards.assertClean();
});

for (const viewport of [
  { name: 'desktop', width: 1280, height: 900 },
  { name: 'mobile', width: 390, height: 844 }
]) {
  test(`a long unbroken entry title stays clear of the dates and actions on ${viewport.name}`, async ({
    page
  }, testInfo) => {
    const baseURL = getBaseURL();
    const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
      allowedConsoleErrors: [/status of 401/]
    });
    await page.setViewportSize({ width: viewport.width, height: viewport.height });
    await enrollActiveMember(
      page,
      baseURL,
      uniqueName(`${testInfo.project.name}-${viewport.name}`),
      'entry-member-10'
    );
    const work = await workSection(page);
    await work.getByRole('button', { name: 'Add Work entry' }).click();
    const form = work.getByTestId('entry-form');
    await form.getByLabel('Company').fill('Acme');
    await form.getByLabel('Position').fill('X'.repeat(200));
    await form.getByLabel('Start Date').fill('2020-01');
    await form.getByRole('button', { name: 'Add Entry' }).click();
    await expect(work.getByTestId('section-status')).toHaveText('Entry added.');

    const row = work.getByTestId('entry-row');
    const title = row.locator('.entry-name');
    const titleBox = await title.boundingBox();
    const rowBox = await row.boundingBox();
    const dates = await row.getByTestId('entry-dates').boundingBox();
    const edit = await row.getByRole('button', { name: /^Edit / }).boundingBox();
    if (!titleBox || !rowBox || !dates || !edit) throw new Error('entry row not laid out');

    const overlaps = (a: typeof titleBox, b: typeof titleBox) =>
      a.x < b.x + b.width && b.x < a.x + a.width && a.y < b.y + b.height && b.y < a.y + a.height;
    expect(titleBox.x + titleBox.width).toBeLessThanOrEqual(rowBox.x + rowBox.width + 0.5);
    expect(overlaps(titleBox, dates)).toBe(false);
    expect(overlaps(titleBox, edit)).toBe(false);
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(
      viewport.width
    );

    guards.assertClean();
  });
}

// The REST create route has no is_featured, so featured groups are written the way an agent does it.
async function addSkillGroups(page: Page, groups: { data: object; featured?: boolean }[]) {
  const baseURL = getBaseURL();
  const member = await memberHeaders(page);
  const created = await page.request.post(`${baseURL}/api/v1/tokens`, {
    headers: { ...member, Origin: baseURL },
    data: { name: 'E2E Skills', scopes: ['profile:write'] }
  });
  expect(created.status()).toBe(201);
  const { plaintext } = (await created.json()) as { plaintext: string };
  const profile = await (
    await page.request.get(`${baseURL}/api/v1/profile`, { headers: member })
  ).json();
  const skills = profile.sections.find((s: { slug: string }) => s.slug === 'skills');
  for (const group of groups) {
    const response = await page.request.post(`${baseURL}/mcp`, {
      headers: {
        Authorization: `Bearer ${plaintext}`,
        Accept: 'application/json, text/event-stream'
      },
      data: {
        jsonrpc: '2.0',
        id: 1,
        method: 'tools/call',
        params: {
          name: 'add_or_update_profile_entry',
          arguments: {
            schema_version: 1,
            section_id: skills.id,
            data: group.data,
            is_featured: group.featured ?? false
          }
        }
      }
    });
    const reply = await response.json();
    expect(reply.result?.isError ?? !reply.result).toBeFalsy();
  }
  await page.reload();
}

const skillGroups = [
  { data: { name: 'Languages', level: 'Advanced', keywords: ['Go', 'SQL'] } },
  { data: { name: 'Tools' } },
  {
    data: { name: 'Databases', level: 'Expert', keywords: ['SQLite', '<b>bold</b>'] },
    featured: true
  },
  { data: { name: 'Cloud' }, featured: true }
];

test('skills read as groups, featured first and labelled, with no empty level or keywords', async ({
  page
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: [/status of 401/]
  });
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'skill-member-1');
  await addSkillGroups(page, skillGroups);

  const skills = page.locator('[data-section-slug="skills"]');
  const groups = skills.getByTestId('entry-row');
  await expect(skills.getByRole('heading', { level: 3 })).toHaveText([
    'Databases',
    'Cloud',
    'Languages',
    'Tools'
  ]);
  const [databases, cloud, languages, tools] = [0, 1, 2, 3].map((i) => groups.nth(i));

  await expect(databases.getByTestId('entry-featured')).toHaveText('Featured');
  await expect(cloud.getByTestId('entry-featured')).toHaveText('Featured');
  await expect(languages.getByTestId('entry-featured')).toHaveCount(0);
  await expect(tools.getByTestId('entry-featured')).toHaveCount(0);

  await expect(databases.getByTestId('entry-level')).toHaveText('Expert');
  await expect(languages.getByTestId('entry-level')).toHaveText('Advanced');
  await expect(languages.getByRole('list', { name: 'Languages keywords' })).toBeVisible();
  await expect(languages.getByRole('listitem')).toHaveText(['Go', 'SQL']);
  await expect(databases.getByRole('listitem')).toHaveText(['SQLite', '<b>bold</b>']);
  await expect(skills.locator('b')).toHaveCount(0);
  for (const bare of [cloud, tools]) {
    await expect(bare.getByTestId('entry-level')).toHaveCount(0);
    await expect(bare.getByRole('list')).toHaveCount(0);
  }

  // Display order only: the stored order is unchanged.
  const stored = await (
    await page.request.get(`${baseURL}/api/v1/profile`, { headers: await memberHeaders(page) })
  ).json();
  expect(
    stored.sections
      .find((s: { slug: string }) => s.slug === 'skills')
      .entries.map((e: { data: { name: string } }) => e.data.name)
  ).toEqual(['Languages', 'Tools', 'Databases', 'Cloud']);

  guards.assertClean();
});

test('a skill group can be edited and deleted on a phone with 44px targets', async ({
  page
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: [/status of 401/]
  });
  await page.setViewportSize({ width: 390, height: 844 });
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'skill-member-2');
  await addSkillGroups(page, [
    skillGroups[0],
    { data: { name: 'X'.repeat(120), level: 'Expert', keywords: ['k'.repeat(90)] }, featured: true }
  ]);

  const skills = page.locator('[data-section-slug="skills"]');
  const groups = skills.getByTestId('entry-row');
  await expect(groups).toHaveCount(2);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);

  const languages = groups.nth(1);
  const edit = languages.getByRole('button', { name: 'Edit Languages' });
  const remove = languages.getByRole('button', { name: 'Delete Languages' });
  for (const button of [edit, remove]) {
    const box = await button.boundingBox();
    expect(box?.width).toBeGreaterThanOrEqual(44);
    expect(box?.height).toBeGreaterThanOrEqual(44);
  }

  await edit.click();
  const form = skills.getByTestId('entry-form');
  await form.getByLabel('Level').fill('Fluent');
  await form.getByRole('button', { name: 'Save Entry' }).click();
  await expect(skills.getByTestId('section-status')).toHaveText('Entry saved.');
  await expect(languages.getByTestId('entry-level')).toHaveText('Fluent');

  await remove.click();
  const dialog = page.getByTestId('delete-dialog');
  await expect(dialog).toContainText(
    'Languages will be removed from Skills. Earlier profile revisions keep their copy.'
  );
  await dialog.getByRole('button', { name: 'Delete Entry' }).click();
  await expect(skills.getByTestId('section-status')).toHaveText('Entry deleted.');
  await expect(groups).toHaveCount(1);
  await expect(groups.getByTestId('entry-featured')).toHaveText('Featured');

  guards.assertClean();
});

const compactLabel = 'Compact (one line on resumes)';

// The data and flags the browser sends on each entry write.
function captureEntryWrites(page: Page) {
  const writes: Record<string, unknown>[] = [];
  page.on('request', (request) => {
    const path = new URL(request.url()).pathname;
    if (/\/api\/v1\/profile\/(sections\/[^/]+\/entries|entries\/[^/]+)$/.test(path)) {
      if (request.method() === 'POST' || request.method() === 'PUT') {
        writes.push(request.postDataJSON() as Record<string, unknown>);
      }
    }
  });
  return writes;
}

test('a compact role stays compact with every highlight after a reload', async ({
  page
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: [/status of 401/]
  });
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'flag-member-1');
  const writes = captureEntryWrites(page);
  const work = await addWorkEntry(page);
  const row = work.getByTestId('entry-row');
  await expect(row.getByTestId('entry-compact')).toHaveCount(0);

  await work.getByRole('button', { name: 'Edit Data Engineer' }).click();
  const form = work.getByTestId('entry-form');
  await expect(form.getByLabel('Featured')).toHaveCount(0);
  await expect(form.getByLabel(compactLabel)).not.toBeChecked();
  await expect(form.getByLabel(compactLabel)).toHaveAccessibleDescription(
    'Your profile keeps every highlight.'
  );
  await form.getByLabel(compactLabel).check();
  await form.getByRole('button', { name: 'Save Entry' }).click();
  await expect(row.getByTestId('entry-compact')).toHaveText('Compact');

  await page.reload();
  await expect(row.getByTestId('entry-compact')).toHaveText('Compact');
  await expect(row).toContainText('Cut batch time.');
  await expect(row).toContainText('Mentored two engineers.');
  await work.getByRole('button', { name: 'Edit Data Engineer' }).click();
  await expect(form.getByLabel(compactLabel)).toBeChecked();
  await form.getByLabel(compactLabel).uncheck();
  await form.getByRole('button', { name: 'Save Entry' }).click();
  await expect(work.getByTestId('section-status')).toHaveText('Entry saved.');
  await expect(row.getByTestId('entry-compact')).toHaveCount(0);

  expect(writes.map((w) => w.display_style)).toEqual(['full', 'compact', 'full']);
  expect(writes.filter((w) => 'is_featured' in w)).toEqual([]);
  guards.assertClean();
});

test('a skill marked featured on create stays featured after a reload', async ({
  page
}, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: [/status of 401/]
  });
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'flag-member-2');
  const writes = captureEntryWrites(page);
  const skills = page.locator('[data-section-slug="skills"]');
  await skills.getByRole('button', { name: 'Add Skills entry' }).click();
  const form = skills.getByTestId('entry-form');
  await expect(form.getByLabel(compactLabel)).toHaveCount(0);
  await form.getByLabel('Group Name').fill('Databases');
  await form.getByLabel('Featured').check();
  await form.getByRole('button', { name: 'Add Entry' }).click();
  await expect(skills.getByTestId('entry-featured')).toHaveText('Featured');

  await page.reload();
  await expect(skills.getByTestId('entry-featured')).toHaveText('Featured');
  await skills.getByRole('button', { name: 'Edit Databases' }).click();
  await expect(form.getByLabel('Featured')).toBeChecked();
  await form.getByLabel('Featured').uncheck();
  await form.getByRole('button', { name: 'Save Entry' }).click();
  await expect(skills.getByTestId('section-status')).toHaveText('Entry saved.');
  await expect(skills.getByTestId('entry-featured')).toHaveCount(0);

  expect(writes.map((w) => w.is_featured)).toEqual([true, false]);
  expect(writes.filter((w) => 'display_style' in w)).toEqual([]);
  guards.assertClean();
});

test('other entry types show no flag toggle and send no flag', async ({ page }, testInfo) => {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: [/status of 401/]
  });
  await enrollActiveMember(page, baseURL, uniqueName(testInfo.project.name), 'flag-member-3');
  const writes = captureEntryWrites(page);
  const education = page.locator('[data-section-slug="education"]');
  await education.getByRole('button', { name: 'Add Education entry' }).click();
  const form = education.getByTestId('entry-form');
  await expect(form.getByRole('checkbox')).toHaveCount(0);
  await form.getByLabel('Institution').fill('Example University');
  await form.getByRole('button', { name: 'Add Entry' }).click();
  await expect(education.getByTestId('section-status')).toHaveText('Entry added.');

  await education.getByRole('button', { name: 'Edit Example University' }).click();
  await expect(form.getByRole('checkbox')).toHaveCount(0);
  await form.getByLabel('Area').fill('Physics');
  await form.getByRole('button', { name: 'Save Entry' }).click();
  await expect(education.getByTestId('section-status')).toHaveText('Entry saved.');

  expect(writes).toHaveLength(2);
  for (const write of writes) {
    expect(write).not.toHaveProperty('display_style');
    expect(write).not.toHaveProperty('is_featured');
  }
  guards.assertClean();
});
