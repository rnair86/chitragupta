"""Live proof for CHIT-79: run a freshly built server on a fresh, seeded database and call /mcp.

Usage: python prove.py <chitragupta-binary> <output-dir>
"""

import http.cookiejar
import json
import os
import secrets
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request

binary, out_dir = sys.argv[1], sys.argv[2]
os.makedirs(out_dir, exist_ok=True)
base = "http://127.0.0.1:18079"
data_dir = tempfile.mkdtemp(prefix="chit79-")
env = dict(
    os.environ,
    DATA_DIR=data_dir,
    APP_BASE_URL=base,
    LISTEN_ADDR="127.0.0.1:18079",
    GOMEMLIMIT="off",
    ADMIN_USERNAME="admin",
    ADMIN_PASSWORD=secrets.token_urlsafe(24),
)
server_log = open(os.path.join(out_dir, "server.log"), "w", encoding="utf-8")


def start():
    proc = subprocess.Popen([binary], env=env, stdout=server_log, stderr=subprocess.STDOUT)
    for _ in range(100):
        try:
            urllib.request.urlopen(base + "/healthz", timeout=1)
            return proc
        except urllib.error.HTTPError:
            return proc
        except OSError:
            time.sleep(0.2)
    proc.kill()
    raise SystemExit("server did not start")


def post(opener, path, body, headers=None):
    req = urllib.request.Request(base + path, json.dumps(body).encode(), {"Content-Type": "application/json", **(headers or {})})
    with opener.open(req, timeout=30) as resp:
        return json.loads(resp.read())


# First run creates the schema and the admin; seeding adds the fictional demo member.
server = start()
try:
    seeded = subprocess.run([binary, "seed"], env=env, capture_output=True, text=True, check=True).stdout
    username = "demo"  # seed prints only the password
    password = seeded.strip()

    browser = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
    member = post(browser, "/api/v1/auth/login", {"username": username, "password": password})
    token = post(
        browser,
        "/api/v1/tokens",
        {"name": "Profile import", "scopes": ["read", "profile:write"]},
        {"X-Chitragupta-Member": member["id"]},
    )["plaintext"]

    agent = urllib.request.build_opener()
    mcp_headers = {"Authorization": "Bearer " + token, "Accept": "application/json, text/event-stream"}
    transcript = open(os.path.join(out_dir, "mcp-transcript.log"), "w", encoding="utf-8")

    def call(label, tool, args):
        reply = post(agent, "/mcp", {"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": tool, "arguments": args}}, mcp_headers)
        result = reply["result"]
        body = result["structuredContent"]
        transcript.write(f"## {label}\n>> {tool} {json.dumps(args)}\n<< isError={result.get('isError', False)} {json.dumps(body)}\n\n")
        return body

    def profile():
        return call("get_profile (full)", "get_profile", {"view": "full"})

    def stored_entry(entry_id):
        def find(node):
            if isinstance(node, dict):
                if entry_id in (node.get("id"), node.get("entry_id")):
                    return node
                node = list(node.values())
            if isinstance(node, list):
                for child in node:
                    found = find(child)
                    if found:
                        return found
            return None

        return find(profile())

    checks = []

    def check(criterion, scenario, expected, observed):
        checks.append((criterion, scenario, json.dumps(expected), json.dumps(observed), "pass" if expected == observed else "fail"))

    def sections():
        return {s["slug"]: s for s in profile()["sections"]}

    write = "add_or_update_profile_entry"
    work_id = sections()["work"]["id"]
    skills_id = sections()["skills"]["id"]
    job = {"name": "Example Robotics", "position": "Data Engineer", "startDate": "2022-03"}

    def new_job(texts, extra=None):
        data = {**job, "highlights": [{"text": t} for t in texts], **(extra or {})}
        return call("create", write, {"schema_version": 1, "section_id": work_id, "data": data})["entry"]

    def update(label, entry_id, version, data, **extra):
        return call(label, write, {"schema_version": 1, "entry_id": entry_id, "expected_version": version, "data": data, **extra})

    def texts(entry_id):
        entry = stored_entry(entry_id)
        data = entry.get("data", entry)
        return [h["text"] for h in data.get("highlights", [])]

    # AC1: every row of the PW 3.4 table.
    table = [
        ("text update", [("B", "new text")], [], ["A", "new text", "C"]),
        ("partial list and new", [("B", "B"), (None, "D")], [], ["A", "B", "C", "D"]),
        ("full reorder", [("C", "C"), ("A", "A"), ("B", "B")], [], ["C", "A", "B"]),
        ("survivors and new", [("C", "C"), (None, "D"), ("A", "A")], ["B"], ["C", "D", "A"]),
        ("removal only", [], ["B"], ["A", "C"]),
    ]
    for name, sent, removed, want in table:
        entry = new_job(["A", "B", "C"])
        ids = dict(zip("ABC", entry["highlight_ids"]))
        highlights = [{"id": ids[n], "text": t} if n else {"text": t} for n, t in sent]
        update("table: " + name, entry["entry_id"], 1, {**job, "highlights": highlights}, remove_highlight_ids=[ids[n] for n in removed])
        check("AC1", name, want, texts(entry["entry_id"]))

    # AC2: omitted optional field cleared, omitted flag kept, flag on the wrong type refused.
    entry = new_job(["A"], {"summary": "To be cleared."})
    eid = entry["entry_id"]
    update("set compact", eid, 1, {**job, "summary": "To be cleared."}, display_style="compact")
    update("omit summary and flag", eid, 2, job)
    after = json.dumps(stored_entry(eid))
    check("AC2", "omitted summary is cleared", False, "To be cleared." in after)
    check("AC2", "omitted display_style is kept", True, '"display_style": "compact"' in after)
    wrong = update("flag on wrong type", eid, 3, job, is_featured=True)
    check("AC2", "is_featured on work", "invalid_input", wrong["error"]["code"])

    # AC3: highlight ID errors.
    unknown = "01960a3e-a000-7c00-8000-000000000999"
    hid = entry["highlight_ids"][0]
    got = update("unknown highlight", eid, 3, job, remove_highlight_ids=[unknown])
    check("AC3", "unknown highlight id", "not_found", got["error"]["code"])
    got = update("repeated highlight", eid, 3, {**job, "highlights": [{"id": hid, "text": "x"}] * 2})
    check("AC3", "repeated highlight id", "invalid_input", got["error"]["code"])
    got = update("overlap", eid, 3, {**job, "highlights": [{"id": hid, "text": "x"}]}, remove_highlight_ids=[hid])
    check("AC3", "id both sent and removed", "invalid_input", got["error"]["code"])
    got = update("101 merged", eid, 3, {**job, "highlights": [{"text": "x"}] * 100})
    check("AC3", "101 merged highlights", ["invalid_input", "data.highlights"], [got["error"]["code"], got["error"]["details"][0]["field"]])

    got = update("101 unknown ids", eid, 3, {**job, "highlights": [{"id": f"01960a3e-a000-7c00-8000-{n:012d}", "text": "x"} for n in range(101)]})
    check("AC3", "101 unknown ids give one detail", ["invalid_input", ["data.highlights"]], [got["error"]["code"], [d["field"] for d in got["error"]["details"]]])
    got = update("compact id", eid, 3, {**job, "highlights": [{"id": hid.replace("-", ""), "text": "Must not apply"}]})
    check("AC3", "compact highlight id refused", ["invalid_input", ["A"]], [got["error"]["code"], texts(eid)])
    missing = "01960a3e-8000-7a00-8000-000000000999"
    got = call("create, unknown section, repeated ids", write, {"schema_version": 1, "section_id": missing, "data": {**job, "highlights": [{"id": hid, "text": "x"}] * 2}})
    check("AC3", "create reports the missing section first", ["not_found", "section_id"], [got["error"]["code"], got["error"]["details"][0]["field"]])

    # AC4: stale version.
    before = stored_entry(eid)
    got = update("stale version", eid, 1, {**job, "position": "Stale"})
    check("AC4", "stale expected_version", "conflict", got["error"]["code"])
    check("AC4", "nothing written", before, stored_entry(eid))

    # AC5: equal update.
    got = update("equal update", eid, 3, job)
    check("AC5", "equal update", [3, "unchanged", None], [got["entry"]["version"], got["entry"]["outcome"], got["revision"]])

    # AC6: flag-only change.
    skill = call("create skill", write, {"schema_version": 1, "section_id": skills_id, "data": {"name": "Rust"}})["entry"]
    got = update("flag only", skill["entry_id"], 1, {"name": "Rust"}, is_featured=True)
    check("AC6", "is_featured only", [2, "updated", True], [got["entry"]["version"], got["entry"]["outcome"], got["revision"] is not None])
    got = update("display_style only", eid, 3, job, display_style="full")
    check("AC6", "display_style only", [4, "updated", True], [got["entry"]["version"], got["entry"]["outcome"], got["revision"] is not None])

    # Both flags must survive a restart, i.e. be on disk.
    server.kill()
    server.wait()
    server = start()
    check("AC6", "is_featured persisted across restart", True, '"is_featured": true' in json.dumps(stored_entry(skill["entry_id"])))
    check("AC6", "display_style persisted across restart", True, '"display_style": "full"' in json.dumps(stored_entry(eid)))

    with open(os.path.join(out_dir, "results.md"), "w", encoding="utf-8") as out:
        out.write("| Criterion | Scenario | Expected | Observed | Status |\n|---|---|---|---|---|\n")
        for row in checks:
            out.write("| " + " | ".join(row) + " |\n")
    failed = [c for c in checks if c[4] != "pass"]
    print(f"passed {len(checks) - len(failed)} failed {len(failed)}")
    for row in failed:
        print(row)
    text = open(os.path.join(out_dir, "server.log"), encoding="utf-8").read()
    print("profile text in server log:", any(s in text for s in ("Example Robotics", "To be cleared", token)))
finally:
    server.kill()
