"""Live check of CHIT-88 against a freshly built server with an empty data directory.
Usage: python -I verify.py <binary> <run-dir>"""
import json, os, secrets, sqlite3, subprocess, sys, time, urllib.request

binary, run = sys.argv[1], sys.argv[2]
data = os.path.join(run, "data")
os.makedirs(data)
base = "http://127.0.0.1:18092"
env = dict(os.environ, DATA_DIR=data, LISTEN_ADDR="127.0.0.1:18092", APP_BASE_URL=base,
           ADMIN_USERNAME="proofadmin", ADMIN_PASSWORD=secrets.token_urlsafe(18))
log_path = os.path.join(run, "server.log")
log = open(log_path, "w", encoding="utf-8")
server = subprocess.Popen([binary], env=env, stdout=log, stderr=subprocess.STDOUT)
transcript, results, headers, n = [], [], {}, 0

def cli(*args, stdin=None):
    p = subprocess.run([binary, *args], env=env, input=stdin, capture_output=True, text=True)
    if p.returncode:
        raise SystemExit(f"{args}: {p.stderr}")
    return p.stdout.strip()

def rpc(method, params, notify=False):
    global n
    n += 1
    body = {"jsonrpc": "2.0", "method": method, "params": params}
    if not notify:
        body["id"] = n
    req = urllib.request.Request(base + "/mcp", json.dumps(body).encode(), {
        "Content-Type": "application/json", "Accept": "application/json, text/event-stream", **headers})
    with urllib.request.urlopen(req) as res:
        if res.headers.get("Mcp-Session-Id"):
            headers["Mcp-Session-Id"] = res.headers["Mcp-Session-Id"]
        text = res.read().decode()
    if notify:
        return None
    if text.lstrip().startswith(("event:", "data:")):
        text = [l[5:] for l in text.splitlines() if l.startswith("data:")][-1]
    return json.loads(text)

def call(tool, args, label):
    out = rpc("tools/call", {"name": tool, "arguments": args})["result"]
    transcript.append({"scenario": label, "tool": tool, "request": args,
                       "isError": out.get("isError", False), "response": out["structuredContent"]})
    return out["structuredContent"]

def profile():
    return call("get_profile", {"view": "full"}, "read back")

def revisions():
    db = sqlite3.connect(f"file:{os.path.join(data, 'chitragupta.db')}?mode=ro", uri=True)
    try:
        return db.execute("select version, created_by from profile_revisions order by version").fetchall()
    finally:
        db.close()

def check(criterion, scenario, expected, ok, observed):
    results.append((criterion, scenario, expected, observed, "pass" if ok else "fail"))

def basics(version, variants, **over):
    out = {"expected_version": version, "name": "Jordan Example", "title": "Data Engineer",
           "email": "jordan@example.com", "phone": "", "location": {"city": "Springfield"},
           "links": [{"label": "Portfolio", "url": "https://example.com/jordan"}],
           "summary_variants": variants, "custom": {"monogram": "JE"}}
    out.update(over)
    return out

def variant(name, id=None):
    v = {"name": name, "summary": "Fictional summary " + name}
    if id:
        v["id"] = id
    return v

def write(label, b=None, **rest):
    args = {"schema_version": 1, **rest}
    if b is not None:
        args["basics"] = b
    return call("batch_upsert_profile_entries", args, label)

def names():
    return [v["name"] for v in profile()["basics"]["summary_variants"]]

try:
    for _ in range(100):
        try:
            urllib.request.urlopen(base + "/health")
            break
        except Exception:
            time.sleep(0.2)
    cli("admin", "create-user", "proofmember", stdin=secrets.token_urlsafe(18) + "\n")
    token = cli("admin", "create-token", "proofmember", "--scopes", "read,profile:write", "--print").splitlines()[-1]
    headers["Authorization"] = "Bearer " + token
    init = rpc("initialize", {"protocolVersion": "2025-06-18", "capabilities": {},
                              "clientInfo": {"name": "proof", "version": "1"}})
    headers["Mcp-Protocol-Version"] = init["result"]["protocolVersion"]
    rpc("notifications/initialized", {}, notify=True)

    before = profile()
    r = write("AC1 create", basics(0, [variant("A"), variant("B"), variant("C")]))
    p = profile()["basics"]
    check("AC1", "no basics, expected_version 0", "created, version 1, stored",
          before["basics"]["version"] == 0 and r.get("basics", {}).get("outcome") == "created"
          and p["version"] == 1 and p["name"] == "Jordan Example",
          f"before version {before['basics']['version']}; {r.get('basics', {}).get('outcome')} v{p['version']}")
    ids = {v["name"]: v["id"] for v in p["summary_variants"]}

    write("AC2 partial", basics(1, [variant("D"), variant("B2", ids["B"])]))
    got = names()
    check("AC2", "partial variant list", "A,B2,C,D", got == ["A", "B2", "C", "D"], ",".join(got))
    ids = {v["name"]: v["id"] for v in profile()["basics"]["summary_variants"]}
    write("AC2 complete", basics(2, [variant("D", ids["D"]), variant("E"), variant("C", ids["C"]),
                                     variant("B2", ids["B2"]), variant("A", ids["A"])]))
    got = names()
    check("AC2", "every current variant listed", "request order D,E,C,B2,A",
          got == ["D", "E", "C", "B2", "A"], ",".join(got))

    def refused(criterion, scenario, code, field, body):
        stored, revs = profile()["basics"], revisions()
        e = write(scenario, body).get("error", {})
        fields = [d.get("field") for d in e.get("details", [])]
        ok = e.get("code") == code and field in fields and profile()["basics"] == stored and revisions() == revs
        check(criterion, scenario, f"{code} on {field}, nothing written", ok, f"{e.get('code')} on {fields}; state unchanged={profile()['basics'] == stored}")

    refused("AC3", "unknown variant ID", "not_found", "basics.summary_variants[0].id",
            basics(3, [variant("X", "01960a3e-b000-7d00-8000-000000000999")]))
    refused("AC3", "more than 20 merged", "invalid_input", "basics.summary_variants",
            basics(3, [variant(f"N{i}") for i in range(16)]))
    missing = basics(3, [])
    del missing["phone"]
    refused("AC3", "missing field", "invalid_input", "basics.phone", missing)
    refused("AC3", "stale version", "conflict", "basics.expected_version", basics(1, []))

    known = profile()["basics"]["summary_variants"][0]["id"]
    for kind, sent in (("blank", ""), ("whitespace-only", "   "), ("padded", f" {known} ")):
        v = variant("Y")
        v["id"] = sent
        refused("SP1", f"{kind} variant id", "invalid_input", "basics.summary_variants[0].id", basics(3, [v]))

    work = next(s["id"] for s in profile()["sections"] if s["slug"] == "work")
    revs = revisions()
    r = write("AC4 basics with entries", basics(3, [], title="Lead Data Engineer"), entries=[
        {"section_id": work, "data": {"name": "Example Analytics", "position": "Data Engineer", "startDate": "2020-01"}},
        {"section_id": work, "data": {"name": "Example Robotics", "position": "Analyst", "startDate": "2018-01"}}])
    after = revisions()
    check("AC4", "basics and two entries in one batch", "exactly one new revision, by agent",
          len(after) == len(revs) + 1 and after[-1][1] == "agent" and r["revision"]["version"] == after[-1][0]
          and len(r["entries"]) == 2, f"revisions {len(revs)} -> {len(after)}, last {after[-1]}")

    revs = revisions()
    current = profile()["basics"]
    r = write("AC5 unchanged", basics(current["version"], [], title="Lead Data Engineer"))
    check("AC5", "unchanged basics", "unchanged, version kept, no revision",
          r["basics"]["outcome"] == "unchanged" and r["basics"]["version"] == current["version"]
          and r["revision"] is None and revisions() == revs,
          f"{r['basics']['outcome']} v{r['basics']['version']}, revision {r['revision']}")
finally:
    server.terminate()
    server.wait()
    log.close()

text = open(log_path, encoding="utf-8").read()
leaked = [s for s in ("Jordan Example", "Fictional summary", "jordan@example.com") if s in text]
check("Plan 6", "server log", "no basics text", not leaked, f"{len(text.splitlines())} log lines, leaked {leaked}")
json.dump(transcript, open(os.path.join(run, "transcript.json"), "w"), indent=1)
table = ["| Criterion | Scenario | Expected | Observed | Status |", "|---|---|---|---|---|"]
table += ["| " + " | ".join(str(c).replace("|", "/") for c in r) + " |" for r in results]
open(os.path.join(run, "table.md"), "w").write("\n".join(table) + "\n")
print("\n".join(table))
