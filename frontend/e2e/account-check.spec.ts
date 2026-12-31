import { type APIRequestContext, type Browser, type Page } from '@playwright/test';
import { expect, test } from './fixtures.ts';
import { attachBrowserGuards, enrollActiveMember, getBaseURL, memberHeaders } from './helpers.ts';

const NOTICE = 'The active account could not be confirmed. Reload and try again.';
const uniqueName = (prefix: string, projectName: string) =>
  `${prefix}${projectName.slice(0, 3)}${Date.now().toString(36)}${Math.random().toString(36).slice(2, 6)}`;
const allowed = { allowedConsoleErrors: [/status of 40[19]/] };
const allowedWith404 = { allowedConsoleErrors: [/status of 40[149]/] };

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

interface ProfileSummary {
  basics: {
    version: number;
    name: string;
    title: string;
    email: string;
    phone: string;
    location: Record<string, string>;
    links: unknown[];
    custom: Record<string, unknown>;
  };
  sections: {
    id: string;
    slug: string;
    title: string;
    entries: {
      id: string;
      display_style: string;
      is_featured: boolean;
      data: Record<string, unknown> & { highlights?: { id: string }[] };
    }[];
  }[];
}

interface DocList {
  documents: { id: string; title: string; version: number }[];
}

async function seedMemberResume(
  page: Page,
  baseURL: string,
  name: string,
  docTitle: string,
  twoRevisions = false
): Promise<string> {
  await saveBasics(page, baseURL, name);
  const headers = await memberHeaders(page);
  const getProfile = async () =>
    (await (
      await page.request.get(`${baseURL}/api/v1/profile`, { headers })
    ).json()) as ProfileSummary;
  const work = (await getProfile()).sections.find((s) => s.slug === 'work')!;
  const added = await page.request.post(`${baseURL}/api/v1/profile/sections/${work.id}/entries`, {
    headers,
    data: {
      data: {
        name: `${name} Corp`,
        position: 'Engineer',
        startDate: '2021',
        highlights: [{ text: `${name} bullet` }]
      }
    }
  });
  expect(added.status()).toBe(201);

  const live = await getProfile();
  const liveWork = live.sections.find((s) => s.slug === 'work')!;
  const { email, phone, location, links, custom, title } = live.basics;
  const created = await page.request.post(`${baseURL}/api/v1/documents`, {
    headers,
    data: {
      request_key: `acct-${Date.now()}-${Math.random()}`,
      title: docTitle,
      content: {
        basics: {
          refresh_contact: true,
          expected_contact: { name, email, phone, location, links, custom },
          refresh_introduction: true,
          expected_introduction: { headline: title }
        },
        sections: [
          {
            section_id: liveWork.id,
            refresh_title: true,
            expected_section_title: liveWork.title,
            entries: liveWork.entries.map((entry) => ({
              entry_id: entry.id,
              refresh: true,
              expected_entry: {
                display_style: entry.display_style,
                is_featured: entry.is_featured,
                data: entry.data
              },
              highlight_ids: (entry.data.highlights ?? []).map((h) => h.id)
            }))
          }
        ]
      }
    }
  });
  expect(created.status()).toBe(201);
  const { document } = (await created.json()) as {
    document: { id: string; version: number };
  };

  if (twoRevisions) {
    const viewRes = await page.request.get(`${baseURL}/api/v1/documents/${document.id}`, {
      headers
    });
    expect(viewRes.status()).toBe(200);
    const { revision } = (await viewRes.json()) as {
      revision: {
        content: { sections: { section_id: string; entries: { entry_id: string }[] }[] };
      };
    };
    const appended = await page.request.post(
      `${baseURL}/api/v1/documents/${document.id}/revisions`,
      {
        headers,
        data: {
          request_key: `acct-v2-${Date.now()}-${Math.random()}`,
          base_version: document.version,
          expected_version: document.version,
          title: `${docTitle} v2`,
          content: {
            basics: { refresh_contact: false, refresh_introduction: false },
            sections: revision.content.sections.map((s) => ({
              section_id: s.section_id,
              refresh_title: false,
              entries: s.entries.map((e) => ({ entry_id: e.entry_id, refresh: false }))
            }))
          }
        }
      }
    );
    expect(appended.status()).toBe(200);
  }

  return document.id;
}

async function listDocuments(request: APIRequestContext, baseURL: string): Promise<DocList> {
  const me = await request.get(`${baseURL}/api/v1/auth/me`);
  expect(me.status()).toBe(200);
  const { id } = (await me.json()) as { id: string };
  const res = await request.get(`${baseURL}/api/v1/documents`, {
    headers: { 'X-Chitragupta-Member': id }
  });
  expect(res.status()).toBe(200);
  return (await res.json()) as DocList;
}

const allDraftText = (page: Page) =>
  page.evaluate(() =>
    Object.keys(localStorage)
      .filter((key) => key.startsWith('chitragupta.draft.'))
      .map((key) => localStorage.getItem(key) ?? '')
      .join('\n')
  );

async function expectMember409(response: { status: () => number; json: () => Promise<unknown> }) {
  expect(response.status()).toBe(409);
  const body = (await response.json()) as { code: string; details?: { field: string }[] };
  expect(body.code).toBe('conflict');
  expect(body.details?.[0]?.field).toBe('member');
}

// Holds the reload started by a refusal so the emptied stale tab can be inspected before reload.
async function stopReload(page: Page) {
  const documents = (url: URL) => url.pathname.startsWith('/documents');
  let stopped = 0;
  page.on('requestfailed', (request) => {
    if (request.resourceType() === 'document' && documents(new URL(request.url()))) stopped += 1;
  });
  await page.route(documents, (route) => {
    if (route.request().resourceType() !== 'document') return route.fallback();
    return route.fulfill({ status: 204 });
  });
  return async () => {
    await expect.poll(() => stopped).toBe(1);
    await page.unroute(documents);
    await page.reload();
  };
}

for (const target of ['document', 'new'] as const) {
  test(`editor load on /documents/${target === 'new' ? 'new' : '{id}'} held across an account switch leaks no marker text`, async ({
    page,
    context,
    browser
  }, testInfo) => {
    const baseURL = getBaseURL();
    const guards = await attachBrowserGuards(page, new URL(baseURL).origin, allowed);
    const bob = await enrollOtherMember(browser, baseURL, testInfo.project.name);
    const maya = uniqueName('maya', testInfo.project.name);
    await enrollActiveMember(page, baseURL, maya, 'maya-editor-load-1');
    const mayaDocId = await seedMemberResume(page, baseURL, 'Maya Load', 'Maya Resume');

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

    const url = target === 'new' ? `${baseURL}/documents/new` : `${baseURL}/documents/${mayaDocId}`;
    await page.goto(url, { waitUntil: 'domcontentloaded' });
    await answered;

    const marker = `Marker ${uniqueName('ed', testInfo.project.name)}`;
    const second = await context.newPage();
    await signInByApi(second, baseURL, bob.username, bob.password);
    await seedMemberResume(second, baseURL, marker, `${marker} Resume`);

    const profileReply = page.waitForResponse(
      (r) => new URL(r.url()).pathname === '/api/v1/profile' && r.request().method() === 'GET'
    );
    const docReply =
      target === 'document'
        ? page.waitForResponse(
            (r) =>
              new URL(r.url()).pathname === `/api/v1/documents/${mayaDocId}` &&
              r.request().method() === 'GET'
          )
        : null;
    deliverMe();

    // Assert every editor data read got a member-mismatch 409 (not a foreign-ID 404).
    await expectMember409(await profileReply);
    if (docReply) await expectMember409(await docReply);

    const errorBox = page.locator('.error-box').first();
    await expect(errorBox).toContainText(NOTICE);
    await expect(page.getByRole('button', { name: 'Reload' })).toBeVisible();
    await expect(page.getByTestId('resume-editor')).toHaveCount(0);
    await expect(page.locator('body')).not.toContainText(marker);
    expect(await page.content()).not.toContain(marker);
    expect(await allDraftText(page)).not.toContain(marker);
    guards.assertClean();
    await second.close();
  });
}

for (const action of ['create', 'save', 'restore', 'export'] as const) {
  test(`stale-tab editor ${action} is refused after another member signs in and writes nothing`, async ({
    page,
    context,
    browser
  }, testInfo) => {
    const baseURL = getBaseURL();
    const guards = await attachBrowserGuards(page, new URL(baseURL).origin, allowedWith404);
    const bob = await enrollOtherMember(browser, baseURL, testInfo.project.name);
    const maya = uniqueName('maya', testInfo.project.name);
    const mayaPassword = 'maya-editor-write-1';
    await enrollActiveMember(page, baseURL, maya, mayaPassword);
    const mayaDocId = await seedMemberResume(
      page,
      baseURL,
      'Maya Writer',
      'Maya Doc',
      action === 'restore'
    );

    const marker = `Marker ${uniqueName(action, testInfo.project.name)}`;
    if (action === 'create') {
      await page.goto(`${baseURL}/documents/new`);
      await page.getByTestId('resume-editor').locator('input[name="title"]').fill('Never Created');
    } else if (action === 'save') {
      await page.goto(`${baseURL}/documents/${mayaDocId}`);
      await page.getByRole('button', { name: 'Edit Resume' }).click();
      await page.getByTestId('resume-editor').locator('input[name="title"]').fill('Never Saved');
    } else if (action === 'restore') {
      await page.goto(`${baseURL}/documents/${mayaDocId}?version=1`);
      await page.getByTestId('document-restore').click();
    } else {
      await page.goto(`${baseURL}/documents/${mayaDocId}`);
    }

    const dlRequests: string[] = [];
    page.on('request', (req) => {
      if (new URL(req.url()).pathname.startsWith('/dl/')) dlRequests.push(req.url());
    });

    // Second member signs in on the same browser context with a distinct marker profile & resume.
    const second = await context.newPage();
    await signInByApi(second, baseURL, bob.username, bob.password);
    await seedMemberResume(second, baseURL, marker, `${marker} Doc`);
    const bobBefore = await listDocuments(second.request, baseURL);

    const mutationPath =
      action === 'create'
        ? '/api/v1/documents'
        : action === 'save'
          ? `/api/v1/documents/${mayaDocId}/revisions`
          : action === 'restore'
            ? `/api/v1/documents/${mayaDocId}/revisions/1/restore`
            : `/api/v1/documents/${mayaDocId}/export`;
    const mutationReply = page.waitForResponse(
      (r) => new URL(r.url()).pathname === mutationPath && r.request().method() === 'POST'
    );
    const reload = await stopReload(page);

    if (action === 'create' || action === 'save') {
      await page
        .getByTestId('resume-editor')
        .getByRole('button', { name: 'Save', exact: true })
        .click();
    } else if (action === 'restore') {
      await page.getByTestId('document-restore-confirm').click();
    } else {
      await page.getByTestId('download-pdf').click();
    }

    // Prove the mutation itself returned a member-mismatch 409, and the stale tab emptied with no marker.
    await expectMember409(await mutationReply);
    await expect
      .poll(() =>
        page.evaluate(
          (hidden) => {
            const text = document.title + document.body.innerHTML;
            return {
              headers: document.querySelectorAll('header').length,
              fields: document.querySelectorAll('input, textarea, select, dialog').length,
              leaked: hidden.filter((s) => text.includes(s))
            };
          },
          [marker, 'Never Created', 'Never Saved', 'Maya Writer']
        )
      )
      .toEqual({ headers: 0, fields: 0, leaked: [] });
    expect(await allDraftText(page)).not.toContain(marker);
    expect(dlRequests).toEqual([]);

    // Complete the reload and confirm neither Bob's nor Maya's documents were modified.
    await reload();
    await expect(page.getByTestId('signed-in-user')).toHaveText(bob.username);
    if (action !== 'create') {
      await expect(page.getByTestId('document-not-found')).toBeVisible();
      await expect(page.locator('body')).not.toContainText(marker);
    }
    expect(await allDraftText(page)).not.toContain(marker);

    const bobAfter = await listDocuments(second.request, baseURL);
    expect(bobAfter.documents).toEqual(bobBefore.documents);

    await signInByApi(second, baseURL, maya, mayaPassword);
    const mayaAfter = await listDocuments(second.request, baseURL);
    expect(mayaAfter.documents).toHaveLength(1);
    expect(mayaAfter.documents[0]).toMatchObject({
      id: mayaDocId,
      version: action === 'restore' ? 2 : 1,
      title: action === 'restore' ? 'Maya Doc v2' : 'Maya Doc'
    });

    guards.assertClean();
    await second.close();
  });
}
