import { expect, type Locator, type Page } from '@playwright/test';

// Measuring a surface during its enter transition reports translated, fractional boxes.
export async function waitForTransitions(locator: Locator): Promise<void> {
  await locator.evaluate((el) =>
    Promise.all(el.getAnimations({ subtree: true }).map((animation) => animation.finished))
  );
}

export function getBaseURL(): string {
  const url = process.env.E2E_BASE_URL;
  if (!url) {
    throw new Error('E2E_BASE_URL was not set by globalSetup');
  }
  return url;
}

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
