import { expect, type Locator, type Page } from '@playwright/test';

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

export async function signIn(page: Page, baseURL: string, username: string, password: string) {
  await page.goto(`${baseURL}/login`);
  await page.getByLabel('Username').fill(username);
  await page.getByLabel('Password').fill(password);
  await page.getByRole('button', { name: 'Sign In' }).click();
}

export async function enrollActiveMember(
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
