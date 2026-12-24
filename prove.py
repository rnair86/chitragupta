import http.cookiejar, json, os, secrets, shutil, socket, subprocess, sys, tempfile, time, urllib.request, urllib.error

binary, out = sys.argv[1], sys.argv[2]
with socket.socket() as s:
    s.bind(("127.0.0.1", 0)); port = s.getsockname()[1]
base = f"http://127.0.0.1:{port}"
data = tempfile.mkdtemp(prefix="chit91-")
pw = lambda: secrets.token_urlsafe(18)
env = dict(os.environ, DATA_DIR=data, APP_BASE_URL=base, LISTEN_ADDR=f"127.0.0.1:{port}",
           ADMIN_USERNAME="admin", ADMIN_PASSWORD=pw())
server_log = open(os.path.join(out, "server.log"), "w")
server = subprocess.Popen([binary], env=env, stdout=server_log, stderr=subprocess.STDOUT)
log = open(os.path.join(out, "scenarios.log"), "w", encoding="utf-8")
failed = []
def say(*a):
    line = " ".join(str(x) for x in a); print(line); log.write(line + "\n")
def check(name, ok, detail=""):
    say(("PASS " if ok else "FAIL ") + name, detail)
    if not ok: failed.append(name)

browser = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
member = None
def route(method, path, body=None):
    req = urllib.request.Request(base + "/api/v1" + path, method=method,
                                 data=None if body is None else json.dumps(body).encode())
    if body is not None: req.add_header("Content-Type", "application/json")
    if member: req.add_header("X-Chitragupta-Member", member)
    try:
        with browser.open(req) as r: status, raw = r.status, r.read()
    except urllib.error.HTTPError as e: status, raw = e.code, e.read()
    return status, json.loads(raw) if raw else None

def tool(name, args):
    req = urllib.request.Request(base + "/mcp", method="POST", data=json.dumps(
        {"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": name, "arguments": args}}).encode())
    for k, v in {"Content-Type": "application/json", "Accept": "application/json, text/event-stream",
                 "Authorization": "Bearer " + token}.items(): req.add_header(k, v)
    with urllib.request.urlopen(req) as r: raw = r.read().decode()
    if not raw.startswith("{"):
        raw = next(l[5:] for l in raw.splitlines() if l.startswith("data:"))
    result = json.loads(raw)["result"]
    return result["content"][0]["text"], result.get("isError", False)

def ok(name, args):
    text, err = tool(name, args)
    assert not err, f"{name}: {text}"
    return json.loads(text)

try:
    for _ in range(100):
        try: urllib.request.urlopen(base + "/ready"); break
        except Exception: time.sleep(0.1)
    temp, new = pw(), pw()
    subprocess.run([binary, "admin", "create-user", "demo"], env=env, input=temp + "\n", text=True, check=True, capture_output=True)
    assert route("POST", "/auth/login", {"username": "demo", "password": temp})[0] == 200
    member = route("GET", "/auth/me")[1]["id"]
    assert route("POST", "/auth/change-password", {"current_password": temp, "new_password": new})[0] < 300
    route("POST", "/auth/login", {"username": "demo", "password": new})
    token = subprocess.run([binary, "admin", "create-token", "demo", "--scopes", "read,profile:write,documents:write",
                            "--name", "Profile import", "--print"], env=env, text=True, check=True, capture_output=True).stdout.strip()

    def revisions(): return route("GET", "/profile/revisions")[1]["revisions"]
    def profile(hidden=True): return ok("get_profile", {"include_hidden": hidden})
    def sections(hidden=True): return {s["id"]: s for s in profile(hidden)["sections"]}
    def restore(rid):
        status, body = route("POST", f"/profile/revisions/{rid}/restore",
                             {"current_revision_id": revisions()[0]["id"], "mode": "restore_only"})
        say(f"POST restore -> {status} {json.dumps(body)}")
        assert status == 200 and body["restored"]
        return body["revision"]["id"]
    def snapshot(rid, without=None):
        snap = route("GET", f"/profile/revisions/{rid}")[1]["snapshot"]
        snap["sections"] = [s for s in snap["sections"] if s["id"] != without]
        return snap

    say("== AC1: one-call import on a fresh account, then restore to before it")
    check("fresh account has no revisions", revisions() == [])
    ids = {s["slug"]: s["id"] for s in profile()["sections"]}
    talks = {"ref": "talks", "title": "Conference Talks"}
    basics = {"expected_version": 0, "name": "Jordan Example", "title": "Data Engineer", "email": "jordan@example.com",
              "phone": "", "location": {}, "links": [], "summary_variants": [], "custom": {}}
    imp = ok("batch_upsert_profile_entries", {"schema_version": 1, "basics": basics, "sections": [talks], "entries": [
        {"section_id": ids["work"], "data": {"name": "Example Analytics", "position": "Data Engineer", "startDate": "2020-01",
                                             "highlights": [{"text": "Cut runtime."}]}},
        {"section_id": ids["skills"], "data": {"name": "Go"}},
        {"section_ref": "talks", "data": {"title": "Pipelines on a Budget"}},
        {"section_ref": "talks", "data": {"title": "Testing Data Loads"}}]})
    say("import result:", json.dumps(imp))
    revs = revisions()
    say("revisions:", json.dumps([{k: r.get(k) for k in ("version", "created_by", "token_name", "change_summary")} for r in revs]))
    check("Starting profile plus one agent revision", len(revs) == 2 and revs[1]["change_summary"] == "Starting profile"
          and revs[0]["created_by"] == "agent")
    saved = ok("save_resume", {"schema_version": 1, "title": "Imported", "content": {"sections": [
        {"section_id": ids["work"], "entries": [{"entry_id": imp["entries"][0]["entry_id"]}]}]}})
    doc_args = {"document_id": saved["document"]["id"]}
    doc_before = tool("get_document", doc_args)[0]
    restored = restore(revs[1]["id"])
    talks_id = imp["sections"][0]["section_id"]
    check("restored profile equals starting profile apart from the imported section",
          snapshot(restored, talks_id) == snapshot(revs[1]["id"]))
    visible, everything = sections(False), sections(True)
    check("get_profile omits it without include_hidden", talks_id not in visible)
    s = everything[talks_id]
    say("imported section:", json.dumps(s))
    check("imported section is live, hidden and empty", s["is_hidden"] and not s["entries"])

    say("== AC4: saved documents")
    doc_after = tool("get_document", doc_args)[0]
    say(f"get_document bytes before={len(doc_before)} after={len(doc_after)}")
    check("saved document is byte-identical after restore", doc_after == doc_before)

    again = ok("batch_upsert_profile_entries", {"schema_version": 1, "sections": [talks]})
    say("repeat import:", json.dumps(again["sections"]))
    check("repeat import gets slug -2", again["sections"][0]["slug"] == "conference-talks-2")

    say("== AC2: delete, recreate with the same title, restore to before the deletion")
    original = route("POST", "/profile/sections", {"title": "Talks"})[1]
    entry = route("POST", f"/profile/sections/{original['id']}/entries", {"data": {"title": "Pipelines on a Budget"}})[1]
    while len(sections()) < 50: assert route("POST", "/profile/sections", {"title": "Extra"})[0] == 201
    target = revisions()[0]["id"]
    assert route("DELETE", f"/profile/entries/{entry['id']}?expected_version=1")[0] == 204
    assert route("DELETE", f"/profile/sections/{original['id']}?expected_version=1")[0] == 204
    repl = route("POST", "/profile/sections", {"title": "Talks"})[1]
    say("original:", original["id"], original["slug"], "entry", entry["id"], "| replacement:", repl["id"], repl["slug"])
    restore(target)
    now = sections()
    o, r = now[original["id"]], now[repl["id"]]
    say("after restore original:", json.dumps({k: o[k] for k in ("id", "slug", "is_hidden")}), "entries", [e["id"] for e in o["entries"]])
    check("original section and entry IDs and slug return", o["slug"] == "talks" and not o["is_hidden"]
          and [e["id"] for e in o["entries"]] == [entry["id"]])
    check("newer section is hidden and empty", r["slug"] == "talks-2" and r["is_hidden"] and not r["entries"])

    say("== AC3: more than 50 live sections after restore")
    live = route("GET", "/profile")[1]["sections"]
    say("live sections:", len(live))
    check("51 live sections", len(live) == 51)
    o = next(s for s in live if s["id"] == original["id"])
    status, body = route("PUT", f"/profile/sections/{o['id']}", {"expected_version": o["version"], "title": "Renamed", "is_hidden": False})
    check("browser rename works", status == 200, f"-> {status}")
    batch = ok("batch_upsert_profile_entries", {"schema_version": 1,
        "sections": [{"section_id": o["id"], "expected_version": o["version"] + 1, "title": "Talks Given"}],
        "entries": [{"section_id": o["id"], "data": {"title": "Still Writable"}}]})
    check("agent rename and entry create work", batch["sections"][0]["outcome"] == "updated" and batch["entries"][0]["outcome"] == "created")
    live = route("GET", "/profile")[1]["sections"]
    live[0], live[1] = live[1], live[0]
    status, body = route("PUT", "/profile/section-order", {"order": [s["id"] for s in live],
        "moved": [{"id": s["id"], "expected_version": s["version"]} for s in live]})
    after = [s["id"] for s in route("GET", "/profile")[1]["sections"]]
    check("reorder works", status == 200 and after[:2] == [live[0]["id"], live[1]["id"]], f"-> {status}")
    status, body = route("POST", "/profile/sections", {"title": "One Too Many"})
    check("browser create is refused", status == 400, f"-> {status} {json.dumps(body)}")
    text, err = tool("batch_upsert_profile_entries", {"schema_version": 1, "sections": [{"ref": "a", "title": "One Too Many"}]})
    check("agent create is refused", err and "at most 50 sections" in text, text)
    say("RESULT:", "all passed" if not failed else f"failed: {failed}")
finally:
    server.terminate(); server.wait(); server_log.close(); log.close()
    shutil.rmtree(data, ignore_errors=True)
sys.exit(1 if failed else 0)
