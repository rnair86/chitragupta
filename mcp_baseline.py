import http.cookiejar, json, os, shutil, subprocess, sys, tempfile, time, urllib.request, uuid

ROOT, OUT = sys.argv[1], sys.argv[2]
BASE = "http://127.0.0.1:8098"
work = tempfile.mkdtemp(prefix="chit121-base-")
src = os.path.join(work, "main")
os.makedirs(src)
archive = os.path.join(work, "main.tar")
subprocess.run(["git", "-C", ROOT, "archive", "-o", archive, "origin/main", "backend"], check=True)
shutil.unpack_archive(archive, src)
def build(folder, name):
    exe = os.path.join(work, name)
    subprocess.run(["go", "build", "-o", exe, "./cmd/chitragupta"], cwd=os.path.join(folder, "backend"), check=True)
    return exe
old, new = build(src, "old.exe"), build(ROOT, "new.exe")
password = uuid.uuid4().hex
env = dict(os.environ, LISTEN_ADDR="127.0.0.1:8098", APP_BASE_URL=BASE, COOKIE_SECURE="false", LOGIN_RATE="100",
           DATA_DIR=os.path.join(work, "data"), CUSTOM_FONTS_DIR=os.path.join(work, "none"),
           BUNDLED_FONTS_DIR=os.path.join(ROOT, "build", ".cache", "fonts"),
           ADMIN_USERNAME="proofadmin", ADMIN_PASSWORD=password)
os.makedirs(env["DATA_DIR"])

def start(exe):
    server = subprocess.Popen([exe], env=env, cwd=work, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    for _ in range(150):
        try:
            urllib.request.urlopen(BASE + "/ready", timeout=2)
            return server
        except Exception:
            time.sleep(0.2)
    raise SystemExit("server did not become ready")

def client():
    return urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))

def rest(opener, path, body, member=None):
    headers = {"Origin": BASE, "Content-Type": "application/json"}
    if member:
        headers["X-Chitragupta-Member"] = member
    with opener.open(urllib.request.Request(BASE + path, data=json.dumps(body).encode(), headers=headers), timeout=60) as r:
        raw = r.read()
    return json.loads(raw) if raw else None

def mcp(token, method, params):
    req = urllib.request.Request(BASE + "/mcp", data=json.dumps({"jsonrpc": "2.0", "id": 1, "method": method, "params": params}).encode(),
        headers={"Authorization": "Bearer " + token, "Content-Type": "application/json", "Accept": "application/json, text/event-stream"})
    with urllib.request.urlopen(req, timeout=60) as r:
        return json.loads(r.read())["result"]

def call(token, tool, args):
    return mcp(token, "tools/call", {"name": tool, "arguments": args})

server = start(old)
admin = client()
me = rest(admin, "/api/v1/auth/login", {"username": "proofadmin", "password": password})["id"]
temporary = rest(admin, "/api/v1/admin/users", {"username": "proofmember"}, me)["temporary_password"]
member = client()
uid = rest(member, "/api/v1/auth/login", {"username": "proofmember", "password": temporary})["id"]
rest(member, "/api/v1/auth/change-password", {"current_password": temporary, "new_password": password + "x"}, uid)
member = client()
rest(member, "/api/v1/auth/login", {"username": "proofmember", "password": password + "x"})
token = rest(member, "/api/v1/tokens", {"name": "Proof", "scopes": ["documents:write"]}, uid)["plaintext"]
saved = call(token, "save_resume", {"schema_version": 1, "title": "Acme", "content": {"sections": []}})["structuredContent"]
doc = saved["document"]["id"]

def capture():
    tools = {t["name"]: t for t in mcp(token, "tools/list", {})["tools"]}
    return {"list_documents": call(token, "list_documents", {}), "get_document": call(token, "get_document", {"document_id": doc}),
            "tool_schemas": tools}

before = capture()
server.terminate(); server.wait(timeout=20)
server = start(new)
after = capture()
server.terminate(); server.wait(timeout=20)
failed = 0
with open(os.path.join(OUT, "mcp-baseline.log"), "w", encoding="utf-8") as log:
    for key in before:
        same = json.dumps(before[key], sort_keys=True) == json.dumps(after[key], sort_keys=True)
        failed += not same
        line = f"{'PASS' if same else 'FAIL'} {key}: origin/main and the change answer identically ({len(json.dumps(after[key]))} bytes)"
        print(line); log.write(line + "\n")
shutil.rmtree(work, ignore_errors=True)
sys.exit(1 if failed else 0)
