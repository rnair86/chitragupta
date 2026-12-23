// Usage: SEED_PW_FILE=<file> node verify.mjs <repo>/frontend <base-url> <out-dir>
import { createRequire } from 'node:module';
import { readFileSync, writeFileSync } from 'node:fs';
const [frontend, base, out] = process.argv.slice(2);
const { chromium } = createRequire(`${frontend}/package.json`)('@playwright/test');
const password = readFileSync(process.env.SEED_PW_FILE, 'utf8').trim();

const lines = [];
const log = (...parts) => lines.push(parts.join(' '));
const check = (label, ok) => {
  log(ok ? 'PASS' : 'FAIL', label);
  if (!ok) process.exitCode = 1;
};

const browser = await chromium.launch();
const page = await browser.newPage({ viewport: { width: 1280, height: 900 } });
const consoleErrors = [];
page.on('console', (m) => m.type() === 'error' && consoleErrors.push(m.text()));
page.on('response', async (r) => {
  if (r.url().endsWith('/api/v1/profile/basics')) {
    log(`HTTP ${r.request().method()} /api/v1/profile/basics -> ${r.status()}`);
    log('  sent', JSON.stringify(r.request().postDataJSON().summary_variants).slice(0, 600));
    if (r.status() !== 200) log('  got', await r.text());
  }
});

await page.goto(`${base}/login`);
await page.getByLabel('Username').fill('demo');
await page.getByLabel('Password', { exact: true }).fill(password);
await page.getByRole('button', { name: 'Sign In' }).click();
await page.getByTestId('profile-basics').waitFor();
const me = await (await page.request.get(`${base}/api/v1/auth/me`)).json();
const variants = async () =>
  (
    await (
      await page.request.get(`${base}/api/v1/profile`, {
        headers: { 'X-Chitragupta-Member': me.id }
      })
    ).json()
  ).basics.summary_variants;

const card = page.getByTestId('profile-basics');
const edit = () => card.getByRole('button', { name: 'Edit Basics' }).click();
const save = async () => {
  await page.getByRole('button', { name: 'Save Basics' }).click();
};
const saved = () => page.getByTestId('basics-status').filter({ hasText: 'Basics saved.' }).waitFor();
const groups = page.getByRole('group', { name: /^Introduction \d+$/ });
const intro = (n) => page.getByRole('group', { name: `Introduction ${n}`, exact: true });
const shot = (name, target = page.getByTestId('basics-form')) =>
  target.screenshot({ path: `${out}/${name}.png` });
const add = async (name, tagline, summary) => {
  await page.getByRole('button', { name: 'Add Introduction' }).click();
  const c = groups.last();
  await c.getByLabel('Introduction Name').fill(name);
  await c.getByLabel('Tagline').fill(tagline);
  await c.getByLabel('Summary').fill(summary);
};

log('seeded variants', JSON.stringify((await variants()).map((v) => v.name)));
await edit();
if ((await groups.count()) === 0) await add('Backend', 'Builds services', 'Builds APIs.');
await add('Platform', 'Keeps services up', 'Runs the platform.');
await save();
await saved();
const before = await variants();
log('before', JSON.stringify(before));

log('\n## AC1 edit one of two');
await edit();
await intro(2).getByLabel('Summary').fill('Runs the platform and its on-call.');
await shot('ac1-editing-second');
await save();
await saved();
const after = await variants();
log('after ', JSON.stringify(after));
check('same IDs', JSON.stringify(after.map((v) => v.id)) === JSON.stringify(before.map((v) => v.id)));
check('first unchanged', JSON.stringify(after[0]) === JSON.stringify(before[0]));
check('only summary of second changed', JSON.stringify({ ...before[1], summary: after[1].summary }) === JSON.stringify(after[1]) && after[1].summary !== before[1].summary);

log('\n## AC2 add, remove+Cancel, remove+Save');
await edit();
await add('Lead', '', 'Leads teams.');
await save();
await saved();
await page.reload();
check('new variant present after reload', (await variants()).some((v) => v.name === 'Lead'));
await edit();
await page.getByRole('button', { name: /^Remove introduction 2,/ }).click();
await shot('ac2-removed-undo-offered');
await page.getByRole('button', { name: 'Cancel' }).click();
await page.reload();
check('removed then Cancel: still present', (await variants()).some((v) => v.name === 'Platform'));
await edit();
await page.getByRole('button', { name: /^Remove introduction 2,/ }).click();
await save();
await saved();
await page.reload();
const names = (await variants()).map((v) => v.name);
log('names after reload', JSON.stringify(names));
check('removed then Save: gone', !names.includes('Platform') && names.includes('Lead'));

log('\n## AC3 invalid name or summary');
await edit();
await add('', 'Typed tagline stays', '');
await save();
const bad = groups.last();
await bad.getByText('Add a name for this introduction.').waitFor();
check('summary error on same card', await bad.getByText('Add a summary to keep this tagline.').isVisible());
check('typed tagline kept', (await bad.getByLabel('Tagline').inputValue()) === 'Typed tagline stays');
await shot('ac3-client-errors');
await page.getByRole('button', { name: /^Remove introduction 1/ }).click();
// maxlength is lifted in the page so the real server, not the browser, refuses a long name.
const field = bad.getByLabel('Introduction Name');
await field.evaluate((el) => el.removeAttribute('maxlength'));
await field.fill('N'.repeat(101));
await bad.getByLabel('Summary').fill('A summary.');
await save();
await bad.getByText(/must be at most 100 characters/).waitFor();
check('server error on the matching card (sent index differs from card number)', (await field.getAttribute('aria-invalid')) === 'true' && (await field.evaluate((el) => el === document.activeElement)));
check('typed name kept', (await field.inputValue()).length === 101);
await shot('ac3-server-error');
await page.getByRole('button', { name: 'Cancel' }).click();

log('\n## AC4 twenty variants');
await edit();
while ((await groups.count()) < 20) {
  const n = (await groups.count()) + 1;
  await add(`Role ${n}`, '', 'Summary.');
}
check('20 cards, no add action', (await page.getByRole('button', { name: 'Add Introduction' }).count()) === 0);
await shot('ac4-limit', page.getByRole('group', { name: 'Introductions' }).last());
await save();
await saved();
check('20 saved', (await variants()).length === 20);

log('\n## AC5 mobile 390x844');
await page.setViewportSize({ width: 390, height: 844 });
await edit();
await page.getByRole('button', { name: /^Remove introduction 20,/ }).click();
for (const [label, target] of [
  ['Remove', page.getByRole('button', { name: /^Remove introduction 1,/ })],
  ['Undo', page.getByRole('button', { name: /^Undo removing/ })],
  ['Add Introduction', page.getByRole('button', { name: 'Add Introduction' })],
  ['Introduction Name', intro(1).getByLabel('Introduction Name')],
  ['Tagline', intro(1).getByLabel('Tagline')],
  ['Summary', intro(1).getByLabel('Summary')]
]) {
  await target.scrollIntoViewIfNeeded();
  const b = await target.boundingBox();
  check(`${label} ${b.width.toFixed(0)}x${b.height.toFixed(0)}`, b.width >= 44 && b.height >= 44);
}
await intro(1).getByLabel('Introduction Name').fill('A'.repeat(100));
await page.getByRole('button', { name: /^Remove introduction 1,/ }).click();
check('no horizontal scroll with a 100-character unbroken name', (await page.evaluate(() => document.documentElement.scrollWidth)) <= 390);
await page.screenshot({ path: `${out}/ac5-mobile-removed-long-name.png` });
await intro(2).scrollIntoViewIfNeeded();
await page.screenshot({ path: `${out}/ac5-mobile-card.png` });
await page.emulateMedia({ colorScheme: 'dark' });
await page.screenshot({ path: `${out}/ac5-mobile-card-dark.png` });

log('\n## Basics card lists every introduction');
await page.emulateMedia({ colorScheme: 'light' });
await page.setViewportSize({ width: 1280, height: 900 });
await page.getByRole('button', { name: 'Cancel' }).click();
await edit();
while ((await groups.count()) > 0) await page.getByRole('button', { name: /^Remove introduction \d+/ }).first().click();
await add('Backend', 'Builds services', 'Builds APIs.\n\nSecond paragraph.');
await add('Platform', '', 'Runs the platform.');
await add('N'.repeat(100), 'Long name check', 'Summary.');
await save();
await saved();
const listed = page.getByTestId('basics-introduction');
check('three listed', (await listed.count()) === 3);
check('names in order', (await listed.nth(0).innerText()).startsWith('Backend') && (await listed.nth(1).innerText()).startsWith('Platform'));
check('paragraph break kept', (await listed.nth(0).getByTestId('basics-summary').innerText()) === 'Builds APIs.\n\nSecond paragraph.');
await shot('card-desktop', card);
await page.setViewportSize({ width: 390, height: 844 });
check('card fits 390px', (await page.evaluate(() => document.documentElement.scrollWidth)) <= 390);
await card.screenshot({ path: `${out}/card-mobile.png` });

log('\n## Alert after removing cards, trimmed Remove name');
await edit();
await add('  Padded  ', 'Tagline only', '');
check('Remove label uses the trimmed name', (await page.getByRole('button', { name: 'Remove introduction 4, Padded', exact: true }).getAttribute('aria-label')) === 'Remove introduction 4, Padded');
await add('', '', 'Second invalid card.');
await save();
const alert = page.getByTestId('basics-form-error');
await alert.waitFor();
await page.getByRole('button', { name: 'Remove introduction 4, Padded' }).click();
check('other card keeps its error and the alert stays', (await intro(5).getByText('Add a name for this introduction.').isVisible()) && (await alert.isVisible()));
await page.getByRole('button', { name: 'Remove introduction 5' }).click();
check('alert cleared once nothing is marked', (await alert.count()) === 0);

log('\nconsole errors:', JSON.stringify(consoleErrors));
writeFileSync(`${out}/verify.log`, lines.join('\n') + '\n');
await browser.close();
