"""Drive add_or_update_profile_entry over real HTTP and assert CHIT-80 against the stored state.

usage: python live_replay.py <server-binary> <empty-data-dir>
Uses only the fictional seed profile. Passwords and tokens are never printed.
"""
import concurrent.futures, http.cookiejar, json, os, secrets, sqlite3, subprocess, sys, time, urllib.error, urllib.request

binary, data_dir = sys.argv[1], sys.argv[2]
base = "http://127.0.0.1:18080"
env = dict(os.environ, DATA_DIR=data_dir, LISTEN_ADDR="127.0.0.1:18080", APP_BASE_URL=base, WRITE_RATE="40",
           ADMIN_USERNAME="admin", ADMIN_PASSWORD=secrets.token_urlsafe(24))
failures = []


def check(name, ok, detail=""):
    print(f"[{'pass' if ok else 'FAIL'}] {name}" + (f"\n       {detail}" if detail else ""))
    if not ok:
        failures.append(name)


def start():
    proc = subprocess.Popen([binary], env=env, stdout=log, stderr=log)
    for _ in range(100):
        try:
            urllib.request.urlopen(base + "/readyz", timeout=1)
            return proc
        except urllib.error.HTTPError:
            return proc
        except OSError:
            time.sleep(0.2)
    proc.terminate()
    raise SystemExit("server did not start")


def stop(proc):
    proc.terminate()
    proc.wait(10)


opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))


def rest(method, path, body=None, member=None):
    headers = {"Content-Type": "application/json"}
    if member:
        headers["X-Chitragupta-Member"] = member
    req = urllib.request.Request(base + "/api/v1" + path, json.dumps(body).encode() if body else None, headers, method=method)
    with opener.open(req) as res:
        raw = res.read()
        return json.loads(raw) if raw else None


def mcp(token, tool, args):
    """Return (HTTP status, isError, result text)."""
    body = {"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": tool, "arguments": args}}
    req = urllib.request.Request(base + "/mcp", json.dumps(body).encode(), {
        "Content-Type": "application/json", "Accept": "application/json, text/event-stream",
        "Authorization": "Bearer " + token})
    try:
        with urllib.request.urlopen(req) as res:
            result = json.loads(res.read())["result"]
            return res.status, result.get("isError", False), result["content"][0]["text"]
    except urllib.error.HTTPError as err:
        return err.code, True, err.read().decode()


def query(sql):
    db = sqlite3.connect(f"file:{os.path.join(data_dir, 'chitragupta.db')}?mode=ro", uri=True)
    try:
        return db.execute(sql).fetchall()
    finally:
        db.close()


def rows():
    return {t: query(f"SELECT count(*) FROM {t}")[0][0] for t in ("profile_entries", "profile_revisions", "idempotency_keys")}


log = open(os.path.join(data_dir, "..", "server.log"), "w")
stop(start())  # serve runs the migrations seed needs
seeded = subprocess.run([binary, "seed"], env=env, capture_output=True, text=True, check=True)
password = seeded.stdout.strip().splitlines()[-1]
server = start()
try:
    member = rest("POST", "/auth/login", {"username": "demo", "password": password})["id"]

    def new_token(name):
        made = rest("POST", "/tokens", {"name": name, "scopes": ["read", "profile:write", "documents:write"]}, member)
        return made["plaintext"], made["token"]["id"]

    token, _ = new_token("proof")
    section = query("SELECT id FROM profile_sections WHERE slug = 'work'")[0][0]
    data = {"name": "Proof Labs", "position": "Engineer", "startDate": "2024-01", "highlights": [{"text": "Fictional highlight."}]}
    create = {"schema_version": 1, "idempotency_key": "proof-create", "section_id": section, "data": data}
    tool = "add_or_update_profile_entry"

    _, err, first = mcp(token, tool, create)
    check("keyed create succeeds", not err, first)
    entry = json.loads(first)["entry"]

    before = rows()
    _, err, again = mcp(token, tool, create)
    check("repeat returns the same bytes and stores nothing", not err and again == first and rows() == before, f"rows {before} -> {rows()}")

    update = {"schema_version": 1, "idempotency_key": "proof-update", "entry_id": entry["entry_id"], "expected_version": 1,
              "data": dict(data, position="Lead", highlights=[])}
    _, err, updated = mcp(token, tool, update)
    check("keyed update succeeds", not err, updated)
    mcp(token, tool, {"schema_version": 1, "entry_id": entry["entry_id"], "expected_version": 2,
                      "data": dict(data, position="Principal", highlights=[])})
    before = rows()
    _, err_c, replay_c = mcp(token, tool, create)
    _, err_u, replay_u = mcp(token, tool, update)
    version = query(f"SELECT version FROM profile_entries WHERE id = '{entry['entry_id']}'")[0][0]
    check("replays answer as before after the profile changed (stale expected_version included)",
          not err_c and not err_u and replay_c == first and replay_u == updated and rows() == before and version == 3,
          f"rows {before} -> {rows()}, entry version {version}; replayed update = {replay_u}")

    _, err, text = mcp(token, tool, dict(create, data=dict(data, position="Other")))
    check("same key, another payload", err and "idempotency_key_reused" in text and rows() == before, text)

    resume = {"schema_version": 1, "title": "Proof resume", "content": {"sections": []}}
    _, err, saved = mcp(token, "save_resume", dict(resume, idempotency_key="proof-resume"))
    check("save_resume with its own key", not err, saved)
    _, err, again = mcp(token, "save_resume", dict(resume, idempotency_key="proof-resume"))
    check("save_resume replay is unchanged by the shared helper", not err and again == saved)
    _, err, text = mcp(token, tool, dict(create, idempotency_key="proof-resume"))
    check("key first used by save_resume", err and "idempotency_key_reused" in text, text)
    _, err, text = mcp(token, "save_resume", dict(resume, idempotency_key="proof-create"))
    check("save_resume with a profile write's key", err and "idempotency_key_reused" in text, text)

    before = rows()
    bad = dict(create, idempotency_key="proof-fail", data={"name": "Proof Labs"})
    _, err, text = mcp(token, tool, bad)
    check("failed call stores no record", err and "invalid_input" in text and rows() == before, text)
    _, err, text = mcp(token, tool, dict(create, idempotency_key="proof-fail"))
    check("its key can be reused", not err, text)

    _, err, text = mcp(token, tool, dict(create, idempotency_key="has space"))
    check("bad key", err and "invalid_input" in text and "idempotency_key" in text, text)
    def huge(key, section_id, tok):
        """A call whose data.custom.n is 1e400, which json.dumps cannot write."""
        args = dict(create, idempotency_key=key, section_id=section_id, data=dict(data, custom={"n": "HUGE"}))
        body = json.dumps({"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": tool, "arguments": args}})
        req = urllib.request.Request(base + "/mcp", body.replace('"HUGE"', "1e400").encode(), {
            "Content-Type": "application/json", "Accept": "application/json, text/event-stream", "Authorization": "Bearer " + tok})
        with urllib.request.urlopen(req) as res:
            return json.loads(res.read())["result"]["content"][0]["text"]

    before = rows()
    text = huge("proof-huge", section, token)
    check("keyed 1e400 is refused by data validation", "data.custom.n" in text and rows() == before, text)
    text = huge("proof-huge", "01960a3e-8000-7a00-8000-000000000999", token)
    check("unknown section is reported before the number", '"not_found"' in text, text)
    text = huge("proof-create", section, token)
    check("used key with that payload is reused", "idempotency_key_reused" in text, text)

    before = rows()
    concurrent_args = dict(create, idempotency_key="proof-concurrent")
    with concurrent.futures.ThreadPoolExecutor(8) as pool:
        answers = list(pool.map(lambda _: mcp(token, tool, concurrent_args), range(8)))
    added = rows()["profile_entries"] - before["profile_entries"]
    check("8 concurrent calls with one key write once",
          not any(a[1] for a in answers) and len({a[2] for a in answers}) == 1 and added == 1,
          f"{len({a[2] for a in answers})} distinct answer(s), {added} entry added")

    stored = [r[0] for r in query("SELECT response FROM idempotency_keys")]
    check("stored records hold no profile text", not any("Proof Labs" in r or "Fictional" in r for r in stored),
          f"{len(stored)} records, sample: {stored[0]}")

    stop(server)
    server = start()
    before = rows()
    _, err, again = mcp(token, tool, create)
    check("replay survives a server restart", not err and again == first and rows() == before)

    revoked, revoked_id = new_token("to revoke")
    mcp(revoked, tool, dict(create, idempotency_key="proof-revoked"))
    rest("DELETE", "/tokens/" + revoked_id, member=member)
    status, err, text = mcp(revoked, tool, dict(create, idempotency_key="proof-revoked"))
    check("revoked token cannot replay (refused at authentication over HTTP)", status == 401, f"HTTP {status} {text.strip()}")

    before = rows()
    for calls in range(1, 45):
        _, err, text = mcp(token, tool, create)
        if err:
            break
    check("replays draw on WRITE_RATE", "rate_limited" in text and rows() == before, f"refused after {calls - 1} replays: {text}")
finally:
    stop(server)
    log.close()

print(f"\n{len(failures)} failed")
sys.exit(1 if failures else 0)
