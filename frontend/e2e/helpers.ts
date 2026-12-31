import { expect, type Locator, type Page } from '@playwright/test';
import { loginSession, postJSON, type AuthSession } from './seed-resume.ts';

// Measuring a surface during its enter transition reports translated, fractional boxes.
export async function waitForTransitions(locator: Locator): Promise<void> {
  await locator.evaluate((el) =>
    Promise.all(el.getAnimations({ subtree: true }).map((animation) => animation.finished))
  );
}

// Dark themes outline the navy logo tile with --border-subtle (#43474e); light themes do not.
const brandRing = { light: 'rgba(0, 0, 0, 0)', dark: 'rgb(67, 71, 78)' } as const;

// The top-bar brand mark shows the static app logo: decoded, same-origin, served with 200,
// actually painted, and outlined only in dark themes.
export async function expectBrandLogo(
  page: Page,
  scheme: keyof typeof brandRing = 'light'
): Promise<void> {
  const brand = page.getByRole('link', { name: 'Chitragupta' });
  const logo = brand.getByTestId('brand-logo');
  await expect(logo).toBeVisible();
  await expect(logo).toHaveAttribute('alt', '');
  // toBeVisible accepts opacity: 0, so check every box from the image up to <html>.
  const painted = await logo.evaluate((img: HTMLImageElement) => {
    for (let el: Element | null = img; el; el = el.parentElement) {
      const style = getComputedStyle(el);
      if (style.opacity !== '1' || style.visibility !== 'visible') return false;
    }
    return true;
  });
  expect(painted).toBe(true);
  await expect(brand.locator('.brand-mark')).toHaveCSS(
    'box-shadow',
    `${brandRing[scheme]} 0px 0px 0px 1px`
  );
  await expect
    .poll(() => logo.evaluate((img: HTMLImageElement) => img.complete && img.naturalWidth > 0))
    .toBe(true);
  const { src, naturalWidth } = await logo.evaluate((img: HTMLImageElement) => ({
    src: img.currentSrc,
    naturalWidth: img.naturalWidth
  }));
  expect(new URL(src).origin).toBe(new URL(page.url()).origin);
  expect(new URL(src).pathname).toBe('/android-chrome-192x192.png');
  expect(naturalWidth).toBe(192);
  const box = await logo.boundingBox();
  expect(box).not.toBeNull();
  expect(box!.width).toBe(28);
  expect(box!.height).toBe(28);
  const response = await page.request.get(src);
  expect(response.status()).toBe(200);
  expect(response.headers()['content-type']).toContain('image/png');
}

export function getBaseURL(): string {
  const url = process.env.E2E_BASE_URL;
  if (!url) {
    throw new Error('E2E_BASE_URL was not set by globalSetup');
  }
  return url;
}

// The signed-in member, for direct API calls that the SPA client does not make.
export async function memberHeaders(page: Page): Promise<Record<string, string>> {
  const response = await page.request.get(`${getBaseURL()}/api/v1/auth/me`);
  expect(response.status()).toBe(200);
  const { id } = (await response.json()) as { id: string };
  return { 'X-Chitragupta-Member': id };
}

const memberExempt = new Set(['/api/v1/auth/me', '/api/v1/auth/login', '/api/v1/auth/logout']);

export interface BrowserGuards {
  assertClean: () => void;
}

export interface BrowserGuardOptions {
  allowedConsoleErrors?: RegExp[];
}

export async function attachBrowserGuards(
  page: Page,
  expectedOrigin: string,
  options: BrowserGuardOptions = {}
): Promise<BrowserGuards> {
  const consoleIssues: string[] = [];
  const pageErrors: string[] = [];
  const cspViolations: string[] = [];
  const externalRequests: string[] = [];
  const requestsWithoutMember: string[] = [];
  const allowedConsoleErrors = options.allowedConsoleErrors ?? [];

  page.on('console', (msg) => {
    const type = msg.type();
    const text = msg.text();
    if (type === 'warning' && /content security policy|csp/i.test(text)) {
      consoleIssues.push(`${type}: ${text}`);
      return;
    }
    if (type === 'error' && !allowedConsoleErrors.some((pattern) => pattern.test(text))) {
      consoleIssues.push(`${type}: ${text}`);
    }
  });
  page.on('pageerror', (err) => {
    pageErrors.push(err.message);
  });
  page.on('request', (req) => {
    const reqURL = req.url();
    if (/^(https?|wss?):\/\//i.test(reqURL)) {
      const origin = new URL(reqURL).origin;
      if (origin !== expectedOrigin) {
        externalRequests.push(`${req.method()} ${reqURL}`);
      }
      const { pathname } = new URL(reqURL);
      if (
        pathname.startsWith('/api/v1/') &&
        !memberExempt.has(pathname) &&
        !req.headers()['x-chitragupta-member']
      ) {
        requestsWithoutMember.push(`${req.method()} ${pathname}`);
      }
    }
  });

  await page.exposeFunction('__recordCspViolation', (detail: string) => {
    cspViolations.push(detail);
  });
  await page.addInitScript(() => {
    window.addEventListener('securitypolicyviolation', (event) => {
      const record = (window as unknown as { __recordCspViolation?: (detail: string) => void })
        .__recordCspViolation;
      if (!record) {
        throw new Error('__recordCspViolation binding is missing');
      }
      record(`${event.effectiveDirective}: ${event.blockedURI}`);
    });
  });

  return {
    assertClean() {
      expect(consoleIssues).toEqual([]);
      expect(pageErrors).toEqual([]);
      expect(cspViolations).toEqual([]);
      expect(externalRequests).toEqual([]);
      expect(requestsWithoutMember).toEqual([]);
    }
  };
}

export function assertCSPHeader(header: string | undefined): void {
  expect(header).toBeDefined();
  const directives = new Map<string, string[]>();
  for (const part of header!.split(';')) {
    const tokens = part.trim().split(/\s+/).filter(Boolean);
    if (tokens.length > 0) {
      directives.set(tokens[0], tokens.slice(1));
    }
  }
  expect(directives.get('default-src')).toEqual(["'self'"]);
  expect(directives.get('base-uri')).toEqual(["'none'"]);
  expect(directives.get('frame-ancestors')).toEqual(["'none'"]);
  expect(directives.get('script-src')).not.toContain("'unsafe-inline'");
  expect(directives.get('script-src')).not.toContain("'unsafe-eval'");
}

export const adminUsername = process.env.ADMIN_USERNAME || 'e2eadmin';
export const adminPassword = process.env.ADMIN_PASSWORD || 'e2e-test-password-123';

function readEnvSession(name: 'E2E_DEMO_SESSION' | 'E2E_ADMIN_SESSION'): AuthSession {
  const raw = process.env[name];
  if (!raw) throw new Error(`${name} was not set by globalSetup`);
  return JSON.parse(raw) as AuthSession;
}

export async function setSessionCookie(
  page: Page,
  baseURL: string,
  cookieValue: string
): Promise<void> {
  await page.context().addCookies([
    {
      name: 'chitragupta_session',
      value: cookieValue,
      url: baseURL,
      httpOnly: true,
      sameSite: 'Lax'
    }
  ]);
}

// Reuses the globalSetup demo session without hitting /login or Argon2id.
// Tests that click Sign Out must use signInByApi instead so they do not revoke this shared session.
export async function useDemoSession(page: Page, baseURL = getBaseURL()): Promise<void> {
  const { cookieValue } = readEnvSession('E2E_DEMO_SESSION');
  await setSessionCookie(page, baseURL, cookieValue);
}

// Reuses the globalSetup admin session without hitting /login or Argon2id.
// Tests that click Sign Out as admin must sign in separately.
export async function useAdminSession(page: Page, baseURL = getBaseURL()): Promise<void> {
  const { cookieValue } = readEnvSession('E2E_ADMIN_SESSION');
  await setSessionCookie(page, baseURL, cookieValue);
}

export async function signInByApi(
  page: Page,
  baseURL: string,
  username: string,
  password: string
): Promise<void> {
  const response = await page.request.post(`${baseURL}/api/v1/auth/login`, {
    headers: { Origin: new URL(baseURL).origin },
    data: { username, password }
  });
  expect(response.status()).toBe(200);
}

export async function signIn(page: Page, baseURL: string, username: string, password: string) {
  await page.goto(`${baseURL}/login`);
  await page.getByLabel('Username').fill(username);
  await page.getByLabel('Password').fill(password);
  await page.getByRole('button', { name: 'Sign In' }).click();
}

// Creates a fresh member and clears the forced password change over HTTP using the cached admin session.
// UI coverage for admin user creation and forced password change lives in member-enrollment.spec.ts.
export async function enrollActiveMemberViaApi(
  baseURL: string,
  username: string,
  newPassword: string
): Promise<AuthSession> {
  const origin = new URL(baseURL).origin;
  const admin = readEnvSession('E2E_ADMIN_SESSION');
  const created = await postJSON(
    `${baseURL}/api/v1/admin/users`,
    {
      Origin: origin,
      Cookie: `chitragupta_session=${admin.cookieValue}`,
      'X-Chitragupta-Member': admin.id
    },
    { username }
  );
  const { temporary_password: tempPassword } = (await created.json()) as {
    temporary_password: string;
  };
  const session = await loginSession(baseURL, username, tempPassword);
  await postJSON(
    `${baseURL}/api/v1/auth/change-password`,
    {
      Origin: origin,
      Cookie: `chitragupta_session=${session.cookieValue}`,
      'X-Chitragupta-Member': session.id
    },
    { current_password: tempPassword, new_password: newPassword }
  );
  return session;
}

export async function enrollActiveMember(
  page: Page,
  baseURL: string,
  username: string,
  newPassword: string,
  options: { navigate?: boolean } = {}
) {
  const { cookieValue } = await enrollActiveMemberViaApi(baseURL, username, newPassword);
  await setSessionCookie(page, baseURL, cookieValue);
  if (options.navigate !== false) {
    await page.goto(`${baseURL}/profile`);
    await expect(page).toHaveURL(`${baseURL}/profile`);
    await expect(page.getByTestId('profile-basics')).toBeVisible();
  }
}
