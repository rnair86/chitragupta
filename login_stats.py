import zipfile, json, glob, sys, datetime, collections
d = sys.argv[1]
ev = []
for z in glob.glob(d + '/*.zip'):
    with zipfile.ZipFile(z) as zf:
        for n in zf.namelist():
            if n.endswith('.network'):
                for line in zf.read(n).decode('utf-8', 'replace').splitlines():
                    try: o = json.loads(line)
                    except Exception: continue
                    s = o.get('snapshot')
                    if not s: continue
                    r = s['request']
                    if r['method'] == 'POST' and r['url'].endswith('/api/v1/auth/login'):
                        t = datetime.datetime.fromisoformat(s['startedDateTime'].replace('Z', '+00:00')).timestamp()
                        ev.append((t, s['response']['status']))
ev.sort()
print('login POSTs:', len(ev), 'status counts:', dict(collections.Counter(s for _, s in ev)))
if ev:
    span = ev[-1][0] - ev[0][0]
    print('span seconds: %.0f  avg per minute: %.1f' % (span, len(ev) / span * 60))
    best = 0
    j = 0
    for i in range(len(ev)):
        while ev[i][0] - ev[j][0] > 60: j += 1
        best = max(best, i - j + 1)
    print('max logins in any 60s window:', best)
# Token bucket with the e2e server's settings: capacity 60, refill 1 per second, shared by every login from 127.0.0.1.
tokens, last, low = 60.0, ev[0][0] if ev else 0, 60.0
for t, _ in ev:
    tokens = min(60.0, tokens + (t - last)); last = t
    tokens -= 1; low = min(low, tokens)
print('lowest bucket level (60 cap, 1/s refill):', round(low, 1))
for scale in (0.77, 0.6, 0.5):
    tokens, low, t0 = 60.0, 60.0, ev[0][0]; last = 0.0
    for t, _ in ev:
        ts = (t - t0) * scale
        tokens = min(60.0, tokens + (ts - last)); last = ts
        tokens -= 1; low = min(low, tokens)
    print('if the same logins ran in %.0f%% of the time: lowest bucket level %.1f' % (scale * 100, low))
