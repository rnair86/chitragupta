"""Live HTTP scenarios for CHIT-81 against a throwaway server. Usage: proof.py BINARY DATA_DIR"""
import json, os, subprocess, sys, time, urllib.request, urllib.error

binary, data = sys.argv[1], sys.argv[2]
base = 'http://127.0.0.1:8097'
env = {**os.environ, 'LISTEN_ADDR': '127.0.0.1:8097', 'APP_BASE_URL': base, 'COOKIE_SECURE': 'false',
       'DATA_DIR': data, 'ADMIN_USERNAME': 'proofadmin', 'LOGIN_RATE': '60', 'ADMIN_PASSWORD': 'proof-admin-password-1'}
server = subprocess.Popen([binary], env=env, stdout=open(data + '/../server.log', 'w'), stderr=subprocess.STDOUT)
failures = 0

def call(method, path, body=None, cookie=None, member=None, headers=None):
    h = {'Content-Type': 'application/json', 'Origin': base, **(headers or {})}
    if cookie: h['Cookie'] = cookie
    if member: h['X-Chitragupta-Member'] = member
    req = urllib.request.Request(base + '/api/v1' + path, method=method, headers=h,
                                 data=None if body is None else json.dumps(body).encode())
    try:
        res = urllib.request.urlopen(req)
    except urllib.error.HTTPError as e:
        res = e
    raw = res.read()
    return res.status, json.loads(raw) if raw else None, res.headers.get('Set-Cookie', '').split(';')[0]

def check(name, ok, detail):
    global failures
    failures += not ok
    print(('PASS ' if ok else 'FAIL ') + name + '\n     ' + detail)

def show(status, body):
    return f'{status} {json.dumps(body, separators=(",", ":"))}'

def login(user, password):
    status, body, cookie = call('POST', '/auth/login', {'username': user, 'password': password})
    assert status == 200, (status, body)
    return cookie

try:
    for _ in range(100):
        try:
            urllib.request.urlopen(base + '/healthz'); break
        except urllib.error.HTTPError:
            break
        except OSError:
            time.sleep(0.2)
    admin = login('proofadmin', 'proof-admin-password-1')
    admin_id = call('GET', '/auth/me', cookie=admin)[1]['id']

    def member(name, activate=True):
        status, body, _ = call('POST', '/admin/users', {'username': name}, admin, admin_id)
        assert status == 201, (status, body)
        temp = body['temporary_password']
        cookie = login(name, temp)
        if activate:
            new = 'proof-member-password-1'
            status = call('POST', '/auth/change-password', {'current_password': temp, 'new_password': new},
                          cookie, body['user']['id'])[0]
            assert status == 204, status
            cookie = login(name, new)
        return cookie, body['user']['id']

    cookie, me = member('proofmember')
    other, other_id = member('proofother')
    gated, gated_id = member('proofgated', activate=False)
    mine = lambda method, path, body=None: call(method, path, body, cookie, me)
    profile = lambda: mine('GET', '/profile')[1]['sections']
    revisions = lambda: mine('GET', '/profile/revisions')[1]

    status, created, _ = mine('POST', '/profile/sections', {'title': '  Conference Talks  '})
    check('create: custom, visible, version 1, trimmed title', status == 201 and created['title'] == 'Conference Talks'
          and created['slug'] == 'conference-talks' and created['is_custom'] and not created['is_hidden']
          and created['version'] == 1 and created['entry_type'] == 'generic' and created['entries'] == [], show(status, created))
    check('create: stored last', profile()[-1]['id'] == created['id'], 'order=' + ','.join(s['slug'] for s in profile()))
    status, second, _ = mine('POST', '/profile/sections', {'title': 'Conference Talks'})
    check('create: duplicate title gets a suffixed slug', status == 201 and second['slug'] == 'conference-talks-2'
          and second['sort_order'] == created['sort_order'] + 1, show(status, second))
    r = revisions()
    check('create: revisions are Starting profile then one per create', len(r['revisions']) == 3,
          json.dumps([(x['version'], x['created_by'], x['change_summary']) for x in r['revisions']]))

    work = next(s for s in profile() if s['slug'] == 'work')
    path = f"/profile/sections/{work['id']}"
    status, saved, _ = mine('PUT', path, {'expected_version': 1, 'title': 'Experience', 'is_hidden': True})
    check('update: only title, is_hidden, version change', status == 200 and saved == {
        **work, 'title': 'Experience', 'is_hidden': True, 'version': 2}, f'before={json.dumps(work)}\n     after={show(status, saved)}')
    n = len(revisions()['revisions'])
    status, same, _ = mine('PUT', path, {'expected_version': 2, 'title': 'Experience', 'is_hidden': True})
    check('update: equal request keeps version and adds no revision', status == 200 and same['version'] == 2
          and len(revisions()['revisions']) == n, show(status, same))
    status, body, _ = mine('PUT', path, {'expected_version': 1, 'title': 'Stale', 'is_hidden': False})
    check('update: stale version is 409', status == 409 and body['details'][0]['field'] == 'expected_version', show(status, body))

    target = {'expected_version': 2, 'title': 'Taken', 'is_hidden': False}
    before = profile()
    cases = [
        ('foreign id is 404', 404, call('PUT', path, target, other, other_id)),
        ('unknown id is 404', 404, mine('PUT', '/profile/sections/01960a3e-8000-7a00-8000-000000000999', target)),
        ('blank title is 400', 400, mine('POST', '/profile/sections', {'title': '   '})),
        ('unknown field is 400', 400, mine('POST', '/profile/sections', {'title': 'T', 'slug': 'x'})),
    ]
    for verb, method, p, payload in (('create', 'POST', '/profile/sections', {'title': 'T'}), ('update', 'PUT', path, target)):
        cases += [
            (f'{verb}: anonymous is 401', 401, call(method, p, payload)),
            (f'{verb}: admin is 403', 403, call(method, p, payload, admin, admin_id)),
            (f'{verb}: gated member is 403', 403, call(method, p, payload, gated, gated_id)),
            (f'{verb}: missing member header is 409', 409, call(method, p, payload, cookie)),
            (f'{verb}: cross-origin is 403', 403, call(method, p, payload, cookie, me,
                                                      {'Origin': 'http://evil.test', 'Sec-Fetch-Site': 'cross-site'})),
        ]
    for name, want, (status, body, _) in cases:
        check(name, status == want, show(status, body))
    check('refused requests wrote nothing', profile() == before, f'{len(before)} sections unchanged')

    last = None
    while len(profile()) < 50:
        status, last, _ = mine('POST', '/profile/sections', {'title': f'Extra {len(profile())}'})
        assert status == 201, (status, last)
    status, body, _ = mine('POST', '/profile/sections', {'title': 'One too many'})
    check('cap: create with 50 live sections is 400 on title', status == 400 and body['details'][0]['field'] == 'title'
          and len(profile()) == 50, show(status, body))
    status, body, _ = mine('PUT', f"/profile/sections/{last['id']}", {'expected_version': 1, 'title': 'Renamed at cap', 'is_hidden': True})
    check('cap: rename and hide still work', status == 200 and body['version'] == 2 and body['is_hidden'], show(status, body))
finally:
    server.terminate()
    server.wait()
print(f'{failures} failures')
sys.exit(1 if failures else 0)
