import json, os, sqlite3, subprocess, sys, tempfile, time, urllib.request

run = sys.argv[1]
base = "http://127.0.0.1:18097"
data = tempfile.mkdtemp(prefix="data-", dir=run)
env = dict(os.environ, DATA_DIR=data, LISTEN_ADDR="127.0.0.1:18097", APP_BASE_URL=base,
           ADMIN_USERNAME="proofadmin", ADMIN_PASSWORD=__import__("secrets").token_urlsafe())

def cli(exe, *args):
    r = subprocess.run([os.path.join(run, exe), *args], env=env, capture_output=True, text=True)
    if r.returncode:
        sys.exit(f"{exe} {args[0]}: {r.stderr[-800:]}")
    return r.stdout.strip()

def serve(exe):
    log = open(os.path.join(run, exe + ".log"), "w")
    p = subprocess.Popen([os.path.join(run, exe)], env=env, stdout=log, stderr=log)
    for _ in range(100):
        try:
            print(exe, "/ready", urllib.request.urlopen(base + "/ready").read().decode())
            return p
        except OSError:
            time.sleep(0.2)
    p.kill()
    sys.exit(exe + " never became ready")

def stop(p):
    p.kill()
    p.wait()

def call(token, name, args):
    body = json.dumps({"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": name, "arguments": args}})
    req = urllib.request.Request(base + "/mcp", body.encode(), {"Content-Type": "application/json",
        "Accept": "application/json, text/event-stream", "Authorization": "Bearer " + token})
    text = urllib.request.urlopen(req).read().decode()
    line = next(l for l in text.splitlines() if l.startswith(("{", "data: ")))
    result = json.loads(line.removeprefix("data: "))["result"]
    if result.get("isError"):
        sys.exit(f"{name}: {result['structuredContent']}")
    return result["structuredContent"]

def selection(token):
    profile = call(token, "get_profile", {})
    s = next(s for s in profile["sections"] if s["entries"])
    return {"sections": [{"section_id": s["id"], "entries": [{"entry_id": s["entries"][0]["id"]}]}]}

# The first server start creates the database and the admin; seed adds the fictional member.
stop(serve("old.exe"))
cli("old.exe", "seed")
token = cli("old.exe", "admin", "create-token", "demo", "--scopes", "read,documents:write", "--print")
p = serve("old.exe")
content = selection(token)
doc = call(token, "save_resume", {"schema_version": 1, "title": "Proof resume", "content": content})["document"]
print("old save: version", doc["version"])
stop(p)

p = serve("new.exe")
appended = call(token, "save_resume", {"schema_version": 1, "document_id": doc["id"], "expected_version": 1, "content": content})
print("new append:", appended["outcome"], "version", appended["document"]["version"])
got = call(token, "get_document", {"document_id": doc["id"]})
print("get_document revisions:", [r["version"] for r in got["revisions"]])
stop(p)

db = sqlite3.connect(os.path.join(data, "chitragupta.db"))
print("user_version", db.execute("PRAGMA user_version").fetchone()[0])
print("columns", [r[1] for r in db.execute("PRAGMA table_info(document_revisions)")][-3:])
print("index", db.execute("SELECT sql FROM sqlite_schema WHERE name='document_revisions_request_key'").fetchone()[0])
print("rows (version, request_key, request_hash, theme_overrides_json)",
      db.execute("SELECT version, request_key, request_hash, theme_overrides_json FROM document_revisions ORDER BY version").fetchall())
try:
    db.execute("UPDATE document_revisions SET theme_overrides_json='{bad' WHERE version=2")
    print("invalid JSON ACCEPTED")
except sqlite3.IntegrityError as e:
    print("invalid JSON rejected:", e)
db.rollback()
print("integrity", db.execute("PRAGMA integrity_check").fetchone()[0], "fk", db.execute("PRAGMA foreign_key_check").fetchall())
print("upgrade backups", [f for f in os.listdir(os.path.join(data, "backups")) if f.startswith("pre-upgrade")])
