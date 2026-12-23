// Usage: SEED_PW_FILE=<file> node keyboard-dark.mjs <repo>/frontend <base-url> <out-dir>
import { createRequire } from 'node:module';
import { readFileSync, writeFileSync } from 'node:fs';
const [frontend, base, out] = process.argv.slice(2);
const { chromium } = createRequire(`${frontend}/package.json`)('@playwright/test');
const lines = [];
const check = (label, ok) => {
  lines.push(`${ok ? 'PASS' : 'FAIL'} ${label}`);
  if (!ok) process.exitCode = 1;
};
const browser = await chromium.launch();
const page = await browser.newPage({
  viewport: { width: 390, height: 844 },
  colorScheme: 'dark',
  reducedMotion: 'reduce'
});
await page.goto(`${base}/login`);
await page.getByLabel('Username').fill('demo');
await page.getByLabel('Password', { exact: true }).fill(readFileSync(process.env.SEED_PW_FILE, 'utf8').trim());
await page.getByRole('button', { name: 'Sign In' }).click();
const card = page.getByTestId('profile-basics');
await card.waitFor();
await page.waitForTimeout(500);
await card.screenshot({ path: `${out}/card-mobile-dark.png` });
await page.getByRole('button', { name: 'Edit Basics' }).click();
const remove = page.getByRole('button', { name: /^Remove introduction 1,/ });
const focused = () => page.evaluate(() => document.activeElement.getAttribute('aria-label') ?? document.activeElement.id);
await remove.focus();
await page.keyboard.press('Enter');
const afterRemove = await focused();
check(`Enter on Remove focuses "${afterRemove}"`, afterRemove.startsWith('Undo removing'));
await page.waitForTimeout(500);
await page.screenshot({ path: `${out}/removed-mobile-dark.png` });
await page.keyboard.press('Enter');
const afterUndo = await focused();
check(`Enter on Undo focuses ${afterUndo}`, afterUndo.startsWith('basics-variant-name-'));
writeFileSync(`${out}/keyboard-dark.log`, lines.join('\n') + '\n');
await browser.close();
