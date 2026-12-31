import { expect, test, type Page, type Route } from '@playwright/test';
import { attachBrowserGuards, getBaseURL } from './helpers.ts';

// Every API call is mocked: these cases prove how the SPA reacts to a member-mismatch 409, which a
// live server only produces during a real account switch (server enforcement is CHIT-54).
const NOTICE = 'The active account could not be confirmed. Reload and try again.';
const A = '01960a3e-7c1b-7d2a-8f4e-3b9c5a1d2e61';
const B = '01960a3e-7c1b-7d2a-8f4e-3b9c5a1d2e62';
const memberErr = { code: 'conflict', message: 'x', details: [{ field: 'member', message: 'm' }] };
const staleErr = {
  code: 'conflict',
  message: 'x',
  details: [{ field: 'expected_version', message: 's' }]
};
const userErr = { code: 'conflict', message: 'x', details: [{ field: 'username', message: 'u' }] };
const expected409 = [/status of 409/];

type Handler = (route: Route, path: string, method: string) => Promise<void> | void | undefined;

const fulfilled = new WeakSet<Route>();
const json = (route: Route, status: number, body: unknown) => {
  fulfilled.add(route);
  return route.fulfill({ status, contentType: 'application/json', body: JSON.stringify(body) });
};
const user = (id: string, username: string, role = 'user') => ({
  id,
  username,
  role,
  must_change_password: false
});

async function mockApi(page: Page, me: () => unknown, handle: Handler) {
  await page.route('**/api/v1/**', async (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path.endsWith('/auth/me')) return json(route, 200, me());
    await handle(route, path, route.request().method());
    // The document pages read the fonts beside what a test is about.
    if (!fulfilled.has(route) && path.endsWith('/fonts')) {
      return json(route, 200, { fonts: [{ family: 'Source Sans 3', source: 'bundled' }] });
    }
    // A call no handler fulfilled is a test bug; fail it loudly rather than hang.
    if (!fulfilled.has(route)) return json(route, 404, { code: 'not_found', message: 'unmocked' });
  });
}

const entryDefinition = {
  entry_type: 'work',
  fields: [
    { key: 'name', label: 'Company', kind: 'text', required: true },
    { key: 'position', label: 'Role', kind: 'text', required: true }
  ]
};
function profileFor(name: string, withEntry = false) {
  return {
    basics: {
      name,
      title: 'Engineer',
      email: '',
      phone: '',
      location: {},
      links: [],
      summary_variants: [],
      custom: {},
      version: 3
    },
    field_definitions: [entryDefinition],
    sections: [
      {
        id: '01960a3e-8000-7a00-8000-000000000101',
        slug: 'work',
        title: 'Work',
        entry_type: 'work',
        sort_order: 0,
        is_hidden: false,
        is_custom: false,
        version: 1,
        entries: withEntry
          ? [
              {
                id: '01960a3e-8000-7a00-8000-000000000201',
                data: { name: 'Acme', position: 'Builder' },
                display_style: 'default',
                is_featured: false,
                sort_order: 0,
                updated_at: '2026-01-01T00:00:00Z',
                version: 2
              }
            ]
          : []
      }
    ]
  };
}
const token = {
  id: '01960a3e-8000-7a00-8000-000000000301',
  name: 'laptop',
  scopes: ['profile:read'],
  created_at: '2026-01-01T00:00:00Z',
  expires_at: null,
  last_used_at: null
};
const documentView = {
  document: {
    id: 'doc-1',
    title: 'Resume',
    company: 'Acme',
    role: 'Builder',
    kind: 'resume',
    jd_text: '',
    template: { id: 't', name: 'Classic', version: 1, builtin_key: 'classic' },
    updated_at: '2026-01-01T00:00:00Z',
    version: 1
  },
  revision: {
    api_token_id: null,
    api_token_name: null,
    content: { content_schema_version: 1 },
    content_schema_version: 1,
    created_at: '2026-01-01T00:00:00Z',
    created_by: A,
    id: 'rev-1',
    source_profile_revision_id: null,
    template: { id: 't', name: 'Classic', version: 1, builtin_key: 'classic' },
    theme: {},
    version: 1
  },
  revisions: []
};

async function open(page: Page, path: string) {
  const baseURL = getBaseURL();
  const guards = await attachBrowserGuards(page, new URL(baseURL).origin, {
    allowedConsoleErrors: expected409
  });
  await page.goto(`${baseURL}${path}`);
  return guards;
}

async function expectReload(scope: ReturnType<Page['locator']>) {
  await expect(scope).toContainText(NOTICE);
  await expect(scope.getByRole('button', { name: 'Reload' })).toBeVisible();
  // Optional local proof capture; never set in CI.
  const dir = process.env.PROOF_DIR;
  if (dir && test.info().project.name === 'chromium') {
    await scope.scrollIntoViewIfNeeded();
    const slug = test
      .info()
      .title.replace(/[^a-z0-9]+/gi, '-')
      .slice(0, 70);
    await scope.page().screenshot({ path: `${dir}/e2e-${slug}-${Date.now() % 100000}.png` });
  }
}

test.describe('member-mismatch refusals on loads', () => {
  for (const [path, role, name] of [
    ['/profile', 'user', 'profile'],
    ['/documents', 'user', 'documents'],
    ['/documents/doc-1', 'user', 'document detail'],
    ['/tokens', 'user', 'tokens'],
    ['/admin', 'admin', 'admin']
  ] as const) {
    test(`${name} load shows the notice with Reload and no data`, async ({ page }) => {
      await mockApi(
        page,
        () => user(A, 'alice', role),
        (route, _p, method) => (method === 'GET' ? json(route, 409, memberErr) : undefined)
      );
      const guards = await open(page, path);
      await expectReload(page.locator('.error-box').first());
      await expect(page.getByTestId('profile-basics')).toHaveCount(0);
      await expect(page.getByTestId('users-table')).toHaveCount(0);
      await expect(page.getByTestId('tokens-table')).toHaveCount(0);
      guards.assertClean();
    });
  }

  test('a refused refresh drops the held profile', async ({ page }) => {
    let refuse = false;
    await mockApi(
      page,
      () => user(A, 'alice'),
      (route, path, method) => {
        if (path.endsWith('/profile') && method === 'GET') {
          return refuse ? json(route, 409, memberErr) : json(route, 200, profileFor('Alice'));
        }
        if (path.endsWith('/profile/basics')) return json(route, 409, staleErr);
      }
    );
    const guards = await open(page, '/profile');
    await page.getByRole('button', { name: 'Edit Basics' }).click();
    await page.getByLabel('Name', { exact: true }).fill('Typed');
    await page.getByRole('button', { name: 'Save Basics' }).click();
    await page.getByTestId('basics-conflict').waitFor();
    refuse = true;
    await page.getByRole('button', { name: 'Reload Latest' }).click();
    await expectReload(page.getByTestId('profile-error'));
    await expect(page.getByTestId('profile-basics')).toHaveCount(0);
    guards.assertClean();
  });

  test('a refused read hides a previously issued token and temporary password', async ({
    page
  }) => {
    let refuse = false;
    await mockApi(
      page,
      () => user(A, 'alice'),
      (route, path, method) => {
        if (path.endsWith('/tokens') && method === 'GET') {
          return refuse
            ? json(route, 409, memberErr)
            : json(route, 200, { tokens: [], profile_token_ttl_seconds: 86400 });
        }
        if (path.endsWith('/tokens') && method === 'POST') {
          refuse = true;
          return json(route, 201, { plaintext: 'chp_secret_value', token: token });
        }
      }
    );
    const guards = await open(page, '/tokens');
    await page.getByLabel('Token Name').fill('laptop');
    await page.getByRole('button', { name: 'Create Token' }).click();
    await expectReload(page.locator('.error-box').first());
    await expect(page.locator('body')).not.toContainText('chp_secret_value');
    await expect(page.locator('textarea')).toHaveCount(0);
    guards.assertClean();
  });

  test('a refused admin read hides a previously issued temporary password', async ({ page }) => {
    let refuse = false;
    await mockApi(
      page,
      () => user(A, 'root', 'admin'),
      (route, path, method) => {
        if (path.endsWith('/admin/users') && method === 'GET') {
          return refuse ? json(route, 409, memberErr) : json(route, 200, { users: [] });
        }
        if (path.endsWith('/admin/users') && method === 'POST') {
          refuse = true;
          return json(route, 201, {
            user: { id: B, username: 'newuser' },
            temporary_password: 'temp-secret-password'
          });
        }
      }
    );
    const guards = await open(page, '/admin');
    await page.getByLabel('Username').fill('newuser');
    await page.getByRole('button', { name: 'Create User' }).click();
    await expectReload(page.locator('.error-box').first());
    await expect(page.locator('body')).not.toContainText('temp-secret-password');
    await expect(page.locator('textarea')).toHaveCount(0);
    guards.assertClean();
  });

  test('a create that succeeds while the read is already refused never shows the token', async ({
    page
  }) => {
    let posted = false;
    let releaseRefresh = () => {};
    const release = new Promise<void>((resolve) => (releaseRefresh = resolve));
    await mockApi(
      page,
      () => user(A, 'alice'),
      async (route, path, method) => {
        if (path.endsWith('/tokens') && method === 'GET') {
          // Hold the follow-up refresh so the window before invalidation settles is observable.
          if (posted) await release;
          return json(route, 409, memberErr);
        }
        if (path.endsWith('/tokens') && method === 'POST') {
          posted = true;
          return json(route, 201, { plaintext: 'chp_late_secret', token: token });
        }
      }
    );
    const guards = await open(page, '/tokens');
    await expectReload(page.locator('.error-box').first());
    await page.getByLabel('Token Name').fill('laptop');
    await page.getByRole('button', { name: 'Create Token' }).click();
    await expect(page.getByLabel('Token Name')).toHaveValue('');
    await expect(page.locator('body')).not.toContainText('chp_late_secret');
    await expect(page.locator('textarea')).toHaveCount(0);
    releaseRefresh();
    await expect(page.locator('body')).not.toContainText('chp_late_secret');
    guards.assertClean();
  });

  test('an admin create that succeeds while the read is already refused never shows the password', async ({
    page
  }) => {
    let posted = false;
    let releaseRefresh = () => {};
    const release = new Promise<void>((resolve) => (releaseRefresh = resolve));
    await mockApi(
      page,
      () => user(A, 'root', 'admin'),
      async (route, path, method) => {
        if (path.endsWith('/admin/users') && method === 'GET') {
          if (posted) await release;
          return json(route, 409, memberErr);
        }
        if (path.endsWith('/admin/users') && method === 'POST') {
          posted = true;
          return json(route, 201, {
            user: { id: B, username: 'newuser' },
            temporary_password: 'late-temp-secret'
          });
        }
      }
    );
    const guards = await open(page, '/admin');
    await expectReload(page.locator('.error-box').first());
    await page.getByLabel('Username').fill('newuser');
    await page.getByRole('button', { name: 'Create User' }).click();
    await expect(page.getByLabel('Username')).toHaveValue('');
    await expect(page.locator('body')).not.toContainText('late-temp-secret');
    await expect(page.locator('textarea')).toHaveCount(0);
    releaseRefresh();
    await expect(page.locator('body')).not.toContainText('late-temp-secret');
    guards.assertClean();
  });
});

test.describe('member-mismatch refusals on writes', () => {
  test('BasicsForm: member copy, draft kept; stale copy unchanged; stale then member is exclusive', async ({
    page
  }) => {
    let mode: 'stale' | 'member' = 'stale';
    await mockApi(
      page,
      () => user(A, 'alice'),
      (route, path, method) => {
        if (path.endsWith('/profile') && method === 'GET') {
          return json(route, 200, profileFor('Alice'));
        }
        if (path.endsWith('/profile/basics')) {
          return json(route, 409, mode === 'stale' ? staleErr : memberErr);
        }
      }
    );
    const guards = await open(page, '/profile');
    await page.getByRole('button', { name: 'Edit Basics' }).click();
    await page.getByLabel('Name', { exact: true }).fill('Typed Draft');
    await page.getByRole('button', { name: 'Save Basics' }).click();
    await expect(page.getByTestId('basics-conflict')).toContainText('changed elsewhere');
    await expect(page.getByTestId('basics-member-conflict')).toHaveCount(0);

    mode = 'member';
    await page.getByRole('button', { name: 'Save Basics' }).click();
    await expectReload(page.getByTestId('basics-member-conflict'));
    await expect(page.getByTestId('basics-conflict')).toHaveCount(0);
    await expect(page.getByLabel('Name', { exact: true })).toHaveValue('Typed Draft');
    guards.assertClean();
  });

  test('DefinitionForm: member copy, draft kept; stale then member is exclusive', async ({
    page
  }) => {
    let mode: 'stale' | 'member' = 'stale';
    await mockApi(
      page,
      () => user(A, 'alice'),
      (route, path, method) => {
        if (path.endsWith('/profile') && method === 'GET') {
          return json(route, 200, profileFor('Alice', true));
        }
        if (path.includes('/profile/') && method !== 'GET') {
          return json(route, 409, mode === 'stale' ? staleErr : memberErr);
        }
      }
    );
    const guards = await open(page, '/profile');
    await page.getByRole('button', { name: 'Edit Builder' }).click();
    await page.getByLabel('Role').fill('Typed Role');
    await page.getByRole('button', { name: 'Save Entry' }).click();
    await expect(page.getByTestId('entry-conflict')).toBeVisible();
    await expect(page.getByTestId('entry-member-conflict')).toHaveCount(0);

    mode = 'member';
    await page.getByRole('button', { name: 'Save Entry' }).click();
    await expectReload(page.getByTestId('entry-member-conflict'));
    await expect(page.getByTestId('entry-conflict')).toHaveCount(0);
    await expect(page.getByLabel('Role')).toHaveValue('Typed Role');
    guards.assertClean();
  });

  test('profile entry delete shows the account notice with Reload', async ({ page }) => {
    await mockApi(
      page,
      () => user(A, 'alice'),
      (route, path, method) => {
        if (path.endsWith('/profile') && method === 'GET') {
          return json(route, 200, profileFor('Alice', true));
        }
        if (method === 'DELETE') return json(route, 409, memberErr);
      }
    );
    const guards = await open(page, '/profile');
    await page.getByRole('button', { name: 'Delete Builder' }).click();
    await page.getByRole('button', { name: 'Delete Entry' }).click();
    await expectReload(page.getByTestId('delete-member-conflict'));
    await expect(page.getByRole('button', { name: 'Delete Entry' })).toBeDisabled();
    guards.assertClean();
  });

  for (const [label, err, want, notWant] of [
    ['member', memberErr, NOTICE, 'already taken'],
    ['username', userErr, 'already taken', 'active account']
  ] as const) {
    test(`admin create user 409 ${label} keeps its own copy and the typed username`, async ({
      page
    }) => {
      await mockApi(
        page,
        () => user(A, 'root', 'admin'),
        (route, path, method) => {
          if (path.endsWith('/admin/users')) {
            return method === 'GET' ? json(route, 200, { users: [] }) : json(route, 409, err);
          }
        }
      );
      const guards = await open(page, '/admin');
      await page.getByLabel('Username').fill('newuser');
      await page.getByRole('button', { name: 'Create User' }).click();
      const box = page.getByTestId('create-error');
      await expect(box).toContainText(want);
      await expect(box).not.toContainText(notWant);
      await expect(page.getByLabel('Username')).toHaveValue('newuser');
      if (label === 'member') await expectReload(box);
      guards.assertClean();
    });
  }

  test('token create and revoke show the account notice with Reload', async ({ page }) => {
    await mockApi(
      page,
      () => user(A, 'alice'),
      (route, path, method) => {
        if (path.endsWith('/tokens') && method === 'GET') {
          return json(route, 200, { tokens: [token], profile_token_ttl_seconds: 86400 });
        }
        if (path.endsWith('/tokens') && method === 'POST') return json(route, 409, memberErr);
        if (method === 'DELETE') return json(route, 409, memberErr);
      }
    );
    const guards = await open(page, '/tokens');
    await page.getByLabel('Token Name').fill('typed-name');
    await page.getByRole('button', { name: 'Create Token' }).click();
    await expectReload(page.getByTestId('create-token-error'));
    await expect(page.getByLabel('Token Name')).toHaveValue('typed-name');

    await page
      .getByRole('button', { name: /Revoke/ })
      .first()
      .click();
    await page.getByRole('button', { name: 'Revoke Token' }).click();
    await expectReload(page.getByTestId('revoke-error'));
    guards.assertClean();
  });

  test('change-password shows the account notice with Reload', async ({ page }) => {
    await mockApi(
      page,
      () => user(A, 'alice'),
      (route, path, method) => {
        if (path.endsWith('/auth/change-password') && method === 'POST') {
          return json(route, 409, memberErr);
        }
      }
    );
    const guards = await open(page, '/change-password');
    await page.getByLabel('Current Password').fill('old-password-1234');
    await page.getByLabel('New Password', { exact: true }).fill('new-password-12345');
    await page.getByLabel('Confirm New Password').fill('new-password-12345');
    await page.getByRole('button', { name: /Change Password|Update/ }).click();
    await expectReload(page.getByTestId('change-password-error'));
    guards.assertClean();
  });

  test('document export reloads the page after the refusal', async ({ page }) => {
    await mockApi(
      page,
      () => user(A, 'alice'),
      (route, path, method) => {
        if (path.endsWith('/export') && method === 'POST') return json(route, 409, memberErr);
        if (path.endsWith('/profile') && method === 'GET') {
          return json(route, 200, profileFor('Alice'));
        }
        if (path.includes('/documents/doc-1') && method === 'GET') {
          return json(route, 200, documentView);
        }
      }
    );
    const guards = await open(page, '/documents/doc-1');
    // No notice: the page drops what it holds and reads everything again.
    const reloaded = page.waitForRequest((request) => request.resourceType() === 'document');
    await page.getByTestId('download-pdf').click();
    await reloaded;
    await expect(page.getByTestId('document-provenance')).toBeVisible();
    await expect(page.getByTestId('export-error')).toHaveCount(0);
    guards.assertClean();
  });
});

test('layout remounts children when the signed-in member changes in place', async ({ page }) => {
  let current = user(A, 'alice');
  await mockApi(
    page,
    () => current,
    (route, path, method) => {
      if (path.endsWith('/profile') && method === 'GET') {
        return json(route, 200, profileFor(current.id === A ? 'Alice' : 'Bob'));
      }
      if (path.endsWith('/profile/basics')) return json(route, 409, staleErr);
    }
  );
  const guards = await open(page, '/profile');
  await page.getByRole('button', { name: 'Edit Basics' }).click();
  await page.getByLabel('Name', { exact: true }).fill('Alice private draft');
  await page.getByRole('button', { name: 'Save Basics' }).click();
  await page.getByTestId('basics-conflict').waitFor();
  current = user(B, 'bob');
  await page.getByRole('button', { name: 'Reload Latest' }).click();
  await expect(page.getByTestId('signed-in-user')).toHaveText('bob');
  await expect(page.getByTestId('basics-form')).toHaveCount(0);
  await expect(page.locator('input[value="Alice private draft"]')).toHaveCount(0);
  await expect(page.getByTestId('profile-basics')).toContainText('Bob');
  guards.assertClean();
});
