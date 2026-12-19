import fs from 'node:fs';
const base = 'http://chitragupta.test:8091';
const password = fs.readFileSync('seed.pw', 'utf8').trim();
const out = [];
let failures = 0;
const log = (s) => { out.push(s); console.log(s); };
const check = (name, ok, detail = '') => { if (!ok) failures++; log(`${ok ? 'PASS' : 'FAIL'} ${name}${detail ? ': ' + detail : ''}`); };
let cookie = '', member = '';
async function call(method, path, body, extra = {}) {
  const r = await fetch(base + path, {
    method,
    headers: { 'Content-Type': 'application/json', Origin: base, Cookie: cookie, ...(member ? { 'X-Chitragupta-Member': member } : {}), ...extra },
    body: body === undefined ? undefined : JSON.stringify(body)
  });
  const text = await r.text();
  let json; try { json = JSON.parse(text); } catch { json = text; }
  return { status: r.status, json, headers: r.headers };
}
const revs = async () => (await call('GET', '/api/v1/profile/revisions')).json.revisions;
const ready = await (await fetch(base + '/ready')).json();
log(`/ready: ${JSON.stringify(ready)}`);
check('schema_version is 8', ready.schema_version === 8);

const login = await call('POST', '/api/v1/auth/login', { username: 'demo', password });
cookie = login.headers.getSetCookie().map((v) => v.split(';')[0]).join('; ');
member = login.json.user?.id ?? login.json.id;
check('login', login.status === 200 && !!member);

const startRevs = await revs();
const target = startRevs[0];
let profile = (await call('GET', '/api/v1/profile')).json;
const work = profile.sections.find((s) => s.slug === 'work');
const entry = work.entries[0];
log(`target v${target.version}; work entry version ${entry.version}, position ${JSON.stringify(entry.data.position)}`);

const { version: basicsVersion, ...basicsBody } = profile.basics;
const put = await call('PUT', '/api/v1/profile/basics', { ...basicsBody, name: 'Drifted Name', expected_version: basicsVersion });
check('drift: basics saved', put.status === 200, String(put.status));
const upd = await call('PUT', `/api/v1/profile/entries/${entry.id}`, { expected_version: entry.version, data: { ...entry.data, position: 'Drifted Position' } });
check('drift: entry edited', upd.status === 200, `version ${upd.json.version}`);
const add = await call('POST', `/api/v1/profile/sections/${work.id}/entries`, { data: { name: 'Added Later', position: 'Temp', startDate: '2024' } });
check('drift: entry added', add.status === 201);

// A form loaded now, after the drift and before the restore.
const formProfile = (await call('GET', '/api/v1/profile')).json;
const formBasicsVersion = formProfile.basics.version;
const formEntry = formProfile.sections.find((s) => s.slug === 'work').entries.find((e) => e.id === entry.id);

const before = await revs();
const latest = before[0];
const restoreURL = `/api/v1/profile/revisions/${target.id}/restore`;
const stale = await call('POST', restoreURL, { current_revision_id: target.id, mode: 'restore_only' });
check('stale current_revision_id is 409 on that field', stale.status === 409 && stale.json.details?.[0]?.field === 'current_revision_id', JSON.stringify(stale.json));
const merge = await call('POST', restoreURL, { current_revision_id: latest.id, mode: 'restore_and_merge', merge: {} });
check('restore_and_merge is 400 on mode', merge.status === 400 && merge.json.details?.[0]?.field === 'mode');
const notV7 = await call('POST', restoreURL, { current_revision_id: 'nope', mode: 'restore_only' });
check('a non-UUIDv7 current_revision_id is 400', notV7.status === 400 && notV7.json.details?.[0]?.field === 'current_revision_id');
const unknown = await call('POST', '/api/v1/profile/revisions/00000000-0000-7000-8000-000000000000/restore', { current_revision_id: latest.id, mode: 'restore_only' });
check('unknown revision is 404', unknown.status === 404);
const cross = await call('POST', restoreURL, { current_revision_id: latest.id, mode: 'restore_only' }, { Origin: 'http://evil.test', 'Sec-Fetch-Site': 'cross-site' });
check('cross-site restore is 403', cross.status === 403);
const afterRefusals = await revs();
check('refusals wrote nothing', afterRefusals.length === before.length && afterRefusals[0].id === latest.id, `${before.length} -> ${afterRefusals.length}, latest ${afterRefusals[0].id === latest.id ? 'same' : 'changed'}`);

const restore = await call('POST', restoreURL, { current_revision_id: latest.id, mode: 'restore_only' });
check('restore appends one "Restored from v' + target.version + '" revision', restore.status === 200 && restore.json.restored === true && restore.json.revision.change_summary === `Restored from v${target.version}` && restore.json.revision.version === latest.version + 1 && restore.json.revision.created_by === 'user', JSON.stringify(restore.json.revision));
profile = (await call('GET', '/api/v1/profile')).json;
const w2 = profile.sections.find((s) => s.slug === 'work');
const restoredEntry = w2.entries.find((e) => e.id === entry.id);
check('basics and entry match the target', profile.basics.name !== 'Drifted Name' && restoredEntry.data.position === entry.data.position, `name ${JSON.stringify(profile.basics.name)}, position ${JSON.stringify(restoredEntry.data.position)}`);
check('entry version bumped exactly once', restoredEntry.version === formEntry.version + 1, `${formEntry.version} -> ${restoredEntry.version}`);
check('basics version bumped exactly once', profile.basics.version === formBasicsVersion + 1, `${formBasicsVersion} -> ${profile.basics.version}`);
check('the entry added since is gone', !w2.entries.some((e) => e.id === add.json.id));
const again = await call('POST', restoreURL, { current_revision_id: restore.json.revision.id, mode: 'restore_only' });
check('repeat restore appends nothing', again.status === 200 && again.json.restored === false && again.json.revision.id === restore.json.revision.id);
const staleBasics = await call('PUT', '/api/v1/profile/basics', { ...basicsBody, name: 'Stale Form', expected_version: formBasicsVersion });
check('a basics form loaded before the restore is refused (409)', staleBasics.status === 409, String(staleBasics.status));
const staleEntry = await call('PUT', `/api/v1/profile/entries/${entry.id}`, { expected_version: formEntry.version, data: formEntry.data });
check('an entry form loaded before the restore is refused (409)', staleEntry.status === 409, String(staleEntry.status));
log(failures === 0 ? 'ALL PASS' : `${failures} FAILED`);
fs.writeFileSync('proof-run.txt', out.join('\n') + '\n');
process.exit(failures ? 1 : 0);
