import http.cookiejar, json, os, shutil, sqlite3, subprocess, sys, tempfile, time, urllib.request, urllib.error, uuid

ROOT = sys.argv[1]
OUT = sys.argv[2]
BASE = "http://127.0.0.1:8097"
work = tempfile.mkdtemp(prefix="chit121-")
data, custom, empty = (os.path.join(work, n) for n in ("data", "custom", "empty"))
for d in (data, custom, empty):
    os.makedirs(d)
shutil.copy(r"C:\Windows\Fonts\consola.ttf", custom)
exe = os.path.join(work, "chitragupta.exe")
subprocess.run(["go", "build", "-o", exe, "./cmd/chitragupta"], cwd=os.path.join(ROOT, "backend"), check=True)
password = uuid.uuid4().hex
server = None
log = open(os.path.join(OUT, "server.log"), "w", encoding="utf-8")
report = open(os.path.join(OUT, "requests.log"), "w", encoding="utf-8")
failures = []

def note(text):
    print(text)
    report.write(text + "\n")

def check(name, ok, observed):
    note(f"{'PASS' if ok else 'FAIL'} {name} | {observed}")
    if not ok:
        failures.append(name)

def start(label, fonts, path=None):
    global server
    stop()
    env = dict(os.environ, LISTEN_ADDR="127.0.0.1:8097", APP_BASE_URL=BASE, COOKIE_SECURE="false",
               DATA_DIR=data, BUNDLED_FONTS_DIR=os.path.join(ROOT, "build", ".cache", "fonts"),
               CUSTOM_FONTS_DIR=fonts, ADMIN_USERNAME="proofadmin", ADMIN_PASSWORD=password, LOGIN_RATE="100")
    if path is not None:
        env["PATH"] = path
    note(f"\n## server: {label}")
    log.write(f"--- {label}\n"); log.flush()
    server = subprocess.Popen([exe], env=env, cwd=work, stdout=log, stderr=log)
    for _ in range(150):
        try:
            urllib.request.urlopen(BASE + "/ready", timeout=2)
            return
        except Exception:
            time.sleep(0.2)
    raise SystemExit("server did not become ready")

def stop():
    global server
    if server:
        server.terminate(); server.wait(timeout=20); server = None

class Client:
    def __init__(self):
        self.opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
        self.headers = {"Origin": BASE}
    def call(self, method, path, body=None, extra=None):
        headers = dict(self.headers, **(extra or {}))
        if body is not None:
            headers["Content-Type"] = "application/json"
        req = urllib.request.Request(BASE + path, method=method, headers=headers,
                                     data=None if body is None else json.dumps(body).encode())
        try:
            with self.opener.open(req, timeout=60) as r:
                raw = r.read(); status = r.status
        except urllib.error.HTTPError as e:
            raw = e.read(); status = e.code
        return status, (json.loads(raw) if raw else None)

def login(c, user, pw):
    status, body = c.call("POST", "/api/v1/auth/login", {"username": user, "password": pw})
    assert status == 200, (status, body)
    c.headers["X-Chitragupta-Member"] = body["id"]

contact = {"name": "", "email": "", "phone": "", "location": {}, "links": [], "custom": {}}
live = {"basics": {"refresh_contact": True, "expected_contact": contact, "refresh_introduction": True,
                   "expected_introduction": {"headline": ""}}, "sections": []}
kept = {"basics": {"refresh_contact": False, "refresh_introduction": False}, "sections": []}

start("A: bundled fonts only", empty)
admin = Client(); login(admin, "proofadmin", password)
status, body = admin.call("POST", "/api/v1/admin/users", {"username": "proofmember"})
assert status == 201, (status, body)
temporary = body["temporary_password"]
member = Client(); login(member, "proofmember", temporary)
status, body = member.call("POST", "/api/v1/auth/change-password", {"current_password": temporary, "new_password": password + "x"})
assert status == 204, (status, body)
member = Client(); login(member, "proofmember", password + "x")
status, body = member.call("POST", "/api/v1/tokens", {"name": "Proof", "scopes": ["documents:write"]})
assert status == 201, (status, body)
token = body["plaintext"]

def mcp(tool, args):
    req = urllib.request.Request(BASE + "/mcp", method="POST", data=json.dumps(
        {"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": tool, "arguments": args}}).encode(),
        headers={"Authorization": "Bearer " + token, "Content-Type": "application/json",
                 "Accept": "application/json, text/event-stream"})
    with urllib.request.urlopen(req, timeout=60) as r:
        return json.loads(r.read())["result"]

def save(path, key, extra=None, base=None, expected=None, content=None):
    body = {"request_key": key, "title": "Acme Corp - Data Engineer", "content": content or (live if base is None else kept)}
    if base is not None:
        body["base_version"] = base
    if expected is not None:
        body["expected_version"] = expected
    body.update(extra or {})
    return member.call("POST", "/api/v1/documents" + path, body)

def read(doc, version=None):
    status, body = member.call("GET", f"/api/v1/documents/{doc}" + (f"?version={version}" if version else ""))
    assert status == 200, (status, body)
    return body

def look(doc, version=None):
    v = read(doc, version)
    r = v["revision"]
    return (r["version"], r["template"]["version"], r["theme_overrides"], r["theme"]["fonts"]["body"], r["theme"]["colors"]["accent"])

status, body = save("", "create-1")
assert status == 201, (status, body)
doc = body["document"]["id"]
status, body = member.call("POST", f"/api/v1/documents/{doc}/export", {})
check("AC1 setup: PDF stored for v1", status == 200, status)
v = read(doc)
check("AC1 same toolchain is not stale", v["revision"]["toolchain_stale"] is False and v["document"]["template"]["latest_version"] == 1,
      f"stale={v['revision']['toolchain_stale']} latest={v['document']['template']['latest_version']}")
before_get = mcp("get_document", {"document_id": doc})["structuredContent"]
stop()

db = sqlite3.connect(os.path.join(data, "chitragupta.db"))
# Age v1 so that the server's own startup sync installs the built-in theme as v2.
db.execute("UPDATE template_versions SET default_theme_json=replace(default_theme_json,'#1f4e79','#aa0000') WHERE version=1")
db.commit(); db.close()

start("B: custom font Consolas installed, v1 default theme aged so startup sync installs v2", custom)
v = read(doc)
check("AC1 latest_version=2 and older-toolchain PDF is stale",
      v["document"]["template"]["latest_version"] == 2 and v["revision"]["toolchain_stale"] is True,
      f"latest={v['document']['template']['latest_version']} stale={v['revision']['toolchain_stale']}")
check("AC1 REST-only read fields", v["document"]["theme_overrides"] == {} and v["revision"]["theme_overrides"] == {}
      and v["revision"]["template_default_theme"]["theme_version"] == 1,
      json.dumps({"doc": v["document"]["theme_overrides"], "rev": v["revision"]["theme_overrides"], "default": v["revision"]["template_default_theme"]}))
status, listed = member.call("GET", "/api/v1/documents")
check("AC1 list has latest_version", listed["documents"][0]["template"]["latest_version"] == 2, json.dumps(listed["documents"][0]["template"]))
after_get = mcp("get_document", {"document_id": doc})["structuredContent"]
mcp_text = json.dumps([after_get, mcp("list_documents", {})["structuredContent"]])
leaked = [f for f in ("latest_version", "theme_overrides", "template_default_theme", "toolchain_stale") if f in mcp_text]
check("AC1 MCP get_document and list_documents unchanged", not leaked and after_get == before_get,
      f"new fields={leaked} identical_to_before={after_get == before_get}")

mono = {"fonts": {"body": "Consolas"}}
accent = {"colors": {"accent": "#000000"}}
status, body = save(f"/{doc}/revisions", "a-2", {"theme_overrides": mono}, 1, 1)
check("AC2 append with a discovered custom font", status == 200 and look(doc)[1:4] == (1, mono, "Consolas"), f"{status} {look(doc)}")
status, _ = save(f"/{doc}/revisions", "a-3", None, 2, 2)
check("AC2 omitted keeps overrides and version", status == 200 and look(doc)[1:4] == (1, mono, "Consolas"), f"{status} {look(doc)}")
status, upgraded = save(f"/{doc}/revisions", "a-4", {"template_version": 2}, 3, 3)
check("AC2 template_version=2 re-merges, keeps overrides", status == 200 and look(doc)[1:] == (2, mono, "Consolas", "#1f4e79"), f"{status} {look(doc)}")
status, _ = save(f"/{doc}/revisions", "a-5", {"theme_overrides": accent}, 4, 4)
check("AC2 non-empty replaces the whole object", status == 200 and look(doc)[2] == accent and look(doc)[3] != "Consolas", f"{status} {look(doc)}")
status, _ = save(f"/{doc}/revisions", "a-6", {"theme_overrides": {}}, 5, 5)
check("AC2 {} clears to the template default", status == 200 and look(doc)[2] == {} and look(doc)[4] == "#1f4e79", f"{status} {look(doc)}")
status, _ = save(f"/{doc}/revisions", "a-7-stale", {"template_version": 2}, 2, 6)
check("AC2 stale append takes base overrides plus supplied version", status == 200 and look(doc)[1:4] == (2, mono, "Consolas"), f"{status} {look(doc)}")
status, copied = save(f"/{doc}/copy", "c-1", {"theme_overrides": accent, "template_version": 2}, 1)
check("AC2 copy with both", status == 201 and look(copied["document"]["id"])[1:3] == (2, accent), f"{status}")
for key, extra, want in (("c-2", None, look(doc, 1)), ("c-3", {"theme_overrides": {}}, None)):
    status, copied = save(f"/{doc}/copy", key, extra, 1)
    got = look(copied["document"]["id"])
    check(f"AC2 copy with overrides {'omitted keeps the base look' if extra is None else '{} clears'}",
          status == 201 and got[1] == 1 and got[2] == {} and (want is None or got[3:] == want[3:]), f"{status} {got}")
at = read(doc)["document"]["version"]
status, _ = save(f"/{doc}/revisions", "a-8-stale", {"theme_overrides": accent}, 2, at)
check("AC2 stale append with supplied overrides", status == 200 and look(doc)[1:3] == (1, accent), f"{status} {look(doc)}")
at = read(doc)["document"]["version"]
status, _ = save(f"/{doc}/revisions", "a-9", {"theme_overrides": mono}, at, at)
check("setup: head is back on the custom font", status == 200 and look(doc)[3] == "Consolas", f"{status} {look(doc)}")
status, created = save("", "create-2", {"theme_overrides": mono})
check("AC2 create with theme_overrides", status == 201 and look(created["document"]["id"])[2:4] == (mono, "Consolas"), f"{status}")
status, replay = save(f"/{doc}/revisions", "a-4", {"template_version": 2}, 3, 3)
check("AC2 request_key replay returns the original revision", status == 200 and replay["revision"]["id"] == upgraded["revision"]["id"],
      f"{status} same_id={replay.get('revision', {}).get('id') == upgraded['revision']['id']} version={replay['revision']['version']}")

def refused(name, result, want_status, want_field):
    status, body = result
    field = (body.get("details") or [{}])[0].get("field", "")
    check(name, status == want_status and (want_field is None or field == want_field), f"{status} {json.dumps(body)}")

head = read(doc)["document"]["version"]
refused("AC3 template_version on create", save("", "x-1", {"template_version": 1}), 400, "template_version")
refused("AC3 unknown template_version on append", save(f"/{doc}/revisions", "x-2", {"template_version": 99}, head, head), 404, None)
refused("AC3 supplied unavailable font", save(f"/{doc}/revisions", "x-3", {"theme_overrides": {"fonts": {"heading": "Gone Sans"}}}, head, head), 400, "theme_overrides.fonts.heading")
refused("AC3 out-of-range override", save("", "x-4", {"theme_overrides": {"fonts": {"size_pt": 30}}}), 400, "theme_overrides.fonts.size_pt")
db = sqlite3.connect(os.path.join(data, "chitragupta.db"))
good = db.execute("SELECT theme_overrides_json FROM documents WHERE id=?", (doc,)).fetchone()[0]
db.execute("UPDATE documents SET theme_overrides_json=? WHERE id=?", ('{"colors":{"accent":"red"}}', doc)); db.commit()
refused("AC3 stored overrides invalid on the new template version", save(f"/{doc}/revisions", "x-5", {"template_version": 2}, head, head), 400, "theme_overrides")
db.execute("UPDATE documents SET theme_overrides_json=? WHERE id=?", (good, doc)); db.commit(); db.close()
check("AC3 refusals wrote nothing", read(doc)["document"]["version"] == head, f"version now {read(doc)['document']['version']}")

start("C: custom font removed", empty)
refused("AC3 inherited removed font on append", save(f"/{doc}/revisions", "x-6", None, head, head), 400, "theme.fonts.body")
refused("AC3 inherited removed font on copy", save(f"/{doc}/copy", "x-7", None, head), 400, "theme.fonts.body")
result = mcp("save_resume", {"schema_version": 1, "document_id": doc, "expected_version": head, "title": "T", "content": {"sections": []}})
check("AC3 inherited removed font on MCP save_resume", result.get("isError") is True and "theme.fonts.body" in json.dumps(result), json.dumps(result.get("content")))
status, restored = member.call("POST", f"/api/v1/documents/{doc}/revisions/2/restore", {"request_key": "r-1", "expected_version": head})
check("Contract: restore is not font-checked", status == 200, status)
status, body = member.call("POST", f"/api/v1/documents/{doc}/export", {})
check("Contract: uncached export of that revision fails on the font", status == 500 and "missing_font" in json.dumps(body), f"{status} {json.dumps(body)}")

system32 = os.path.join(os.environ["SystemRoot"], "System32")
start("D: Typst not on PATH, custom font dir kept so the v1 PDF would read as stale", custom, system32)
v = read(doc, 1)
check("AC1 without Typst GET is 200 and not stale", v["revision"]["toolchain_stale"] is False, f"200 stale={v['revision']['toolchain_stale']}")
status, replay = save(f"/{doc}/revisions", "a-4", {"template_version": 2}, 3, 3)
check("Edge: replay works without Typst", status == 200, status)
status, body = save("", "x-8")
check("Edge (behavior change): a new save without Typst is refused", status == 500, f"{status} {json.dumps(body)}")

stop(); log.close()
note(f"\nfailures: {len(failures)} {failures}")
report.close()
shutil.rmtree(work, ignore_errors=True)
sys.exit(1 if failures else 0)
