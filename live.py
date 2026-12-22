"""Live proof for CHIT-84. Usage: python live.py <server-binary> <out-dir>

Starts the server on a throwaway data directory, seeds the fictional demo member and calls /mcp.
Tokens and passwords are never printed.
"""
import http.cookiejar, json, os, secrets, socket, sqlite3, subprocess, sys, tempfile, time, urllib.error, urllib.request

binary, out = sys.argv[1], sys.argv[2]
with socket.socket() as s:
    s.bind(("127.0.0.1", 0))
    port = s.getsockname()[1]
base = f"http://127.0.0.1:{port}"
data = tempfile.mkdtemp(prefix="chit84-")
env = dict(os.environ, DATA_DIR=data, LISTEN_ADDR=f"127.0.0.1:{port}", APP_BASE_URL=base,
           ADMIN_USERNAME="proofadmin", ADMIN_PASSWORD=secrets.token_urlsafe(18))
log = open(os.path.join(out, "server.log"), "w")
server = subprocess.Popen([binary], env=env, stdout=log, stderr=subprocess.STDOUT)

report, results = [], []


def note(text):
    report.append(text)


def check(name, ok, observed):
    results.append(ok)
    note(f"{'PASS' if ok else 'FAIL'} {name}\n     {observed}")


def post(url, body, headers, opener=None):
    req = urllib.request.Request(url, data=body.encode(), headers={"Content-Type": "application/json", **headers})
    try:
        with (opener.open if opener else urllib.request.urlopen)(req, timeout=30) as r:
            return r.status, r.read().decode()
    except urllib.error.HTTPError as e:
        return e.code, e.read().decode()


def mcp(token, method, params):
    return post(base + "/mcp", json.dumps({"jsonrpc": "2.0", "id": 1, "method": method, "params": params}),
                {"Accept": "application/json, text/event-stream", "Authorization": "Bearer " + token})


def call(token, tool, args, show=True):
    status, body = mcp(token, "tools/call", {"name": tool, "arguments": args})
    result = json.loads(body)["result"]
    if show:
        note(f">>> {tool} {json.dumps(args)[:700]}\n<<< HTTP {status} isError={result.get('isError', False)} "
             f"{json.dumps(result['structuredContent'])[:900]}")
    return result["structuredContent"]


def rows():
    db = sqlite3.connect(os.path.join(data, "chitragupta.db") if os.path.exists(os.path.join(data, "chitragupta.db"))
                         else os.path.join(data, next(f for f in os.listdir(data) if f.endswith(".db"))))
    try:
        return {t: db.execute(f"SELECT COUNT(*) FROM {t}").fetchone()[0]
                for t in ("profile_entries", "profile_revisions", "idempotency_keys")}
    finally:
        db.close()


try:
    for _ in range(100):
        try:
            urllib.request.urlopen(base + "/ready", timeout=2)
            break
        except OSError:
            time.sleep(0.2)
    password = subprocess.run([binary, "seed"], env=env, capture_output=True, text=True, check=True).stdout.strip()

    opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
    status, me = post(base + "/api/v1/auth/login", json.dumps({"username": "demo", "password": password}), {}, opener)
    assert status == 200, f"login {status}"

    def new_token(name, scopes):
        status, body = post(base + "/api/v1/tokens", json.dumps({"name": name, "scopes": scopes}),
                            {"X-Chitragupta-Member": json.loads(me)["id"]}, opener)
        assert status == 201, f"token {status} {body}"
        return json.loads(body)["plaintext"]

    writer = new_token("Profile import", ["read", "profile:write"])
    tailoring = new_token("Tailoring", ["documents:write"])

    def profile():
        return call(writer, "get_profile", {"view": "full"}, show=False)

    def section(slug):
        return next(s for s in profile()["sections"] if s["slug"] == slug)

    listed = json.loads(mcp(writer, "tools/list", {})[1])["result"]["tools"]
    tool = next((t for t in listed if t["name"] == "batch_upsert_profile_entries"), None)
    check("tool is listed for profile:write with only schema_version, idempotency_key, entries",
          tool is not None and sorted(tool["inputSchema"]["properties"]) == ["entries", "idempotency_key", "schema_version"],
          sorted(tool["inputSchema"]["properties"]) if tool else "absent")
    hidden = [t["name"] for t in json.loads(mcp(tailoring, "tools/list", {})[1])["result"]["tools"]]
    refused = call(tailoring, "batch_upsert_profile_entries", {"schema_version": 1, "entries": []})
    check("AC4 Tailoring token: hidden and forbidden", "batch_upsert_profile_entries" not in hidden
          and refused["error"]["code"] == "forbidden", refused)

    work, skills = section("work"), section("skills")
    entry = work["entries"][0]
    before = rows()
    good = {"schema_version": 1, "idempotency_key": "import-1", "entries": [
        {"section_id": skills["id"], "data": {"name": "Databases"}},
        {"entry_id": entry["id"], "expected_version": entry["version"],
         "data": {"name": "Northstar Labs", "position": "Senior Engineer", "startDate": "2020"}},
        {"section_id": skills["id"], "data": {"name": "Testing"}},
    ]}

    bad = json.loads(json.dumps(good))
    bad["entries"][2] = {"section_id": section("projects")["id"], "data": {"name": "Pipelines", "startDate": "May 2024"}}
    error = call(writer, "batch_upsert_profile_entries", bad)["error"]
    check("AC2 one bad item: invalid_input at its zero-based index and nothing written",
          error["code"] == "invalid_input" and error["details"][0]["index"] == 2
          and error["details"][0]["field"] == "entries.data.startDate" and rows() == before,
          f"{error['details']} rows before={before} after={rows()}")

    done = call(writer, "batch_upsert_profile_entries", good)
    after = rows()
    check("AC2 key reusable after the failure; AC1 creates and update apply, results in request order",
          [e["outcome"] for e in done.get("entries", [])] == ["created", "updated", "created"]
          and [e["index"] for e in done["entries"]] == [0, 1, 2] and done["sections"] == [], done.get("entries", done))
    check("AC1 exactly one new revision, two new entries, one key record",
          after["profile_revisions"] - before["profile_revisions"] == (2 if before["profile_revisions"] == 0 else 1)
          and after["profile_entries"] - before["profile_entries"] == 2 and after["idempotency_keys"] == 1,
          f"rows before={before} after={after}")
    stored = [(e["data"]["name"], e["id"]) for e in section("skills")["entries"]]
    check("AC1 new entries in one section keep request order",
          [n for n, _ in stored][-2:] == ["Databases", "Testing"], [n for n, _ in stored])
    replay = call(writer, "batch_upsert_profile_entries", good)
    check("replay under the same key returns the same answer and writes nothing", replay == done and rows() == after,
          f"same={replay == done} rows={rows()}")

    unknown = "01960a3e-8000-7a00-8000-000000000999"
    data_ok = {"name": "Northstar Labs", "position": "Engineer", "startDate": "2020"}
    error = call(writer, "batch_upsert_profile_entries", {"schema_version": 1, "entries": [
        {"entry_id": unknown, "expected_version": 1, "data": data_ok},
        {"section_id": skills["id"], "data": {"name": "Ok"}},
        {"section_id": unknown, "data": {"name": "Nope"}}]})["error"]
    check("AC3 all unknown IDs listed with index", error["code"] == "not_found"
          and [d["index"] for d in error["details"]] == [0, 2] and rows() == after, error["details"])
    created = done["entries"][0]["entry_id"]
    error = call(writer, "batch_upsert_profile_entries", {"schema_version": 1, "entries": [
        {"entry_id": entry["id"], "expected_version": entry["version"], "data": data_ok},
        {"entry_id": created, "expected_version": 9, "data": {"name": "x"}}]})["error"]
    check("AC3 all stale versions listed with index", error["code"] == "conflict"
          and [d["index"] for d in error["details"]] == [0, 1] and rows() == after, error["details"])

    empty = call(writer, "batch_upsert_profile_entries", {"schema_version": 1, "entries": []})["error"]
    check("AC4 empty request", empty["code"] == "invalid_input" and empty["details"][0]["field"] == "entries", empty["details"])
    many = call(writer, "batch_upsert_profile_entries", {"schema_version": 1, "entries": [
        {"section_id": skills["id"], "data": {"name": "n"}}] * 201}, show=False)["error"]
    check("AC4 201 entries", many["code"] == "invalid_input" and rows() == after, many["details"])
    full = call(writer, "batch_upsert_profile_entries", {"schema_version": 1, "entries": [
        {"section_id": skills["id"], "data": {"name": f"Skill {i}"}} for i in range(200)]}, show=False)
    check("200 entries are accepted as one revision", len(full.get("entries", [])) == 200
          and rows()["profile_revisions"] == after["profile_revisions"] + 1, f"entries={len(full.get('entries', []))} rows={rows()}")

    big = json.dumps({"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {
        "name": "batch_upsert_profile_entries",
        "arguments": {"schema_version": 1, "entries": [{"data": {"name": "x" * (1 << 20)}}]}}})
    path = os.path.join(data, "big.json")
    with open(path, "w") as f:
        f.write(big)
    # curl reads the early 413 instead of failing mid-upload. The config goes through stdin so the
    # token stays off the command line.
    answer = subprocess.run(["curl", "-s", "-K", "-", "-w", "\n%{http_code}", "-H", "Content-Type: application/json",
                             "-H", "Accept: application/json, text/event-stream", "-H", "Expect: 100-continue",
                             "--data-binary", "@" + path, base + "/mcp"],
                            input=f'header = "Authorization: Bearer {writer}"\n', capture_output=True, text=True).stdout
    body, _, code = answer.rpartition("\n")
    status = int(code)
    check("AC6 body over 1 MB", status == 413, f"HTTP {status} {body.strip()[:200]}")
finally:
    server.terminate()
    server.wait(timeout=15)
    log.close()
    summary = f"{sum(results)}/{len(results)} checks passed"
    with open(os.path.join(out, "transcript.txt"), "w", encoding="utf-8") as f:
        f.write("\n".join(report) + "\n" + summary + "\n")
    print("\n".join(line for line in report if line.startswith(("PASS", "FAIL"))))
    print(summary)
