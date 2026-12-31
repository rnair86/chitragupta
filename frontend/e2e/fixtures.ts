import { test as base } from '@playwright/test';

// For specs that are not about the live preview. A real preview would use one of the member's two
// slots, which parallel tests share, and would be the first request to notice an ended session or a
// switched account. preview.spec.ts covers both against the real route.
export const test = base.extend({
  context: async ({ context }, use) => {
    await context.route('**/api/v1/documents/preview', (route) =>
      route.fulfill({ json: { pages: [], page_count: 0 } })
    );
    await use(context);
  }
});

export { expect } from '@playwright/test';
