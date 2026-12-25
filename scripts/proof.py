"""Live checks for CHIT-102 against a running server with the fictional seed profile."""
import json, os, sqlite3, sys, time, urllib.request, urllib.error, http.cookiejar

base, data_dir, fixtures, password = sys.argv[1:5]
jar = http.cookiejar.CookieJar()
opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(jar))
results = []

def call(method, path, body=None, headers=None, anonymous=False):
    raw = body if isinstance(body, (bytes, type(None))) else json.dumps(body).encode()
    h = {"Content-Type": "application/json", "Origin": base}
    if member and not anonymous:
        h["X-Chitragupta-Member"] = member
    h.update(headers or {})
    h = {k: v for k, v in h.items() if v is not None}
    req = urllib.request.Request(base + path, data=raw, method=method, headers=h)
    op = urllib.request.build_opener() if anonymous else opener
    try:
        with op.open(req, timeout=30) as r:
            return r.status, r.read().decode(), r.headers
    except urllib.error.HTTPError as e:
        return e.code, e.read().decode(), e.headers

def check(ac, name, ok, observed):
    results.append(ok)
    print(f"[{'PASS' if ok else 'FAIL'}] {ac} {name}\n    {observed}")

member = None
status, body, _ = call("POST", "/api/v1/auth/login", {"username": "demo", "password": password})
assert status == 200, (status, body)
member = json.loads(call("GET", "/api/v1/auth/me")[1])
member = (member.get("user") or member)["id"]

db = sqlite3.connect(os.path.join(data_dir, "chitragupta.db"), timeout=10)
def count():
    return db.execute("SELECT COUNT(*) FROM document_revisions").fetchone()[0]

def read(name):
    with open(os.path.join(fixtures, name), "rb") as f:
        return f.read()
def canonical(obj):
    return json.dumps(obj, sort_keys=True, separators=(",", ":"), ensure_ascii=False)

# A live create from the seeded profile; its head and theme are reused for the fixture document.
profile = json.loads(call("GET", "/api/v1/profile")[1])
basics = profile["basics"]
contact = {k: basics[k] for k in ("name", "email", "phone", "location", "links", "custom")}
section = next(s for s in profile["sections"] if s["entries"])
entry = section["entries"][0]
create = {"request_key": "proof-create", "title": "Proof resume", "content": {
    "basics": {"refresh_contact": True, "expected_contact": contact, "refresh_introduction": True,
               "expected_introduction": {"headline": basics["title"]}},
    "sections": [{"section_id": section["id"], "refresh_title": True, "expected_section_title": section["title"],
                  "entries": [{"entry_id": entry["id"], "refresh": True, "expected_entry": {
                      "display_style": entry["display_style"], "is_featured": entry["is_featured"], "data": entry["data"]}}]}]}}
status, body, headers = call("POST", "/api/v1/documents", create)
created = json.loads(body)
check("create", "POST /documents", status == 201 and created["outcome"] == "created" and headers["Cache-Control"] == "no-store",
      f"{status} {body.strip()}")

# AC1: put the fixture's version 1 into this throwaway database, then post the fixture request.
doc_id = "01960a40-2000-7000-8000-000000000801"
src = created["document"]["id"]
with db:
    cols = [r[1] for r in db.execute("PRAGMA table_info(documents)")]
    row = dict(zip(cols, db.execute(f"SELECT {','.join(cols)} FROM documents WHERE id=?", (src,)).fetchone()))
    row["id"] = doc_id
    db.execute(f"INSERT INTO documents ({','.join(cols)}) VALUES ({','.join('?'*len(cols))})", [row[c] for c in cols])
    cols = [r[1] for r in db.execute("PRAGMA table_info(document_revisions)")]
    row = dict(zip(cols, db.execute(f"SELECT {','.join(cols)} FROM document_revisions WHERE document_id=?", (src,)).fetchone()))
    row.update(id="01960a40-3000-7000-8000-000000000901", document_id=doc_id, request_key=None, request_hash=None,
               content_json=canonical(json.loads(read("resume-content.v1/create.json"))))
    db.execute(f"INSERT INTO document_revisions ({','.join(cols)}) VALUES ({','.join('?'*len(cols))})", [row[c] for c in cols])

request = read("browser_documents/reorder-only.request.json")
url = f"/api/v1/documents/{doc_id}/revisions"
status, body, _ = call("POST", url, request)
appended = json.loads(body)
saved = db.execute("SELECT content_json FROM document_revisions WHERE document_id=? AND version=2", (doc_id,)).fetchone()
want = canonical(json.loads(read("browser_documents/reorder-only.content.json")))
check("AC1", "reorder-only append of the fixture request", status == 200 and appended["outcome"] == "appended"
      and appended["revision"]["version"] == 2 and appended["revision"]["source_profile_revision_id"] is None,
      f"{status} {body.strip()}")
check("AC1", "stored content equals reorder-only.content.json", bool(saved) and saved[0] == want,
      f"stored {len(saved[0])} bytes, expected {len(want)} bytes, identical={saved[0] == want}")

# AC2: an agent appends version 3 over MCP, then the browser retries the same request.
status, body, _ = call("POST", "/api/v1/tokens", {"name": "proof-agent", "scopes": ["documents:write"]})
assert status == 201, (status, body)
made = json.loads(body)
secret = made.get("plaintext") or made.get("secret") or made.get("token_value")
if not isinstance(secret, str):
    secret = next(v for v in made.values() if isinstance(v, str))
rpc = {"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": "save_resume", "arguments": {
    "schema_version": 1, "document_id": doc_id, "expected_version": 2, "content": {"sections": []}}}}
status, body, _ = call("POST", "/mcp", rpc, headers={"Authorization": "Bearer " + secret, "Origin": None,
                       "Accept": "application/json, text/event-stream"}, anonymous=True)
check("AC2", "agent appends version 3 over MCP", status == 200 and '"appended"' in body and '"isError":true' not in body,
      f"{status} {body.strip()[:200]}")
before = count()
status, body, _ = call("POST", url, request)
again = json.loads(body)
check("AC2", "lost-response retry", status == 200 and again["document"]["version"] == 3 and again["revision"]["version"] == 2
      and again["revision"]["id"] == appended["revision"]["id"] and count() == before, f"{status} {body.strip()} revisions={before}->{count()}")
changed = json.loads(request); changed["title"] = "Changed"
status, body, _ = call("POST", url, changed)
check("AC2", "same key, different body", status == 409 and "idempotency_key_reused" in body and count() == before, f"{status} {body.strip()}")

# AC3: stale append with a job description.
stale = json.loads(request); stale.update(request_key="proof-stale", base_version=1, expected_version=3, jd_text="New job text")
status, body, _ = call("POST", url, stale)
check("AC3", "stale append with jd_text", status == 400 and '"field":"jd_text"' in body and count() == before, f"{status} {body.strip()}")
del stale["jd_text"]
status, body, _ = call("POST", url, stale)
check("stale save", "same stale append without jd_text", status == 200 and json.loads(body)["revision"]["version"] == 4, f"{status} {body.strip()}")

status, body, _ = call("POST", f"/api/v1/documents/{doc_id}/copy", {k: v for k, v in dict(stale, request_key="proof-copy").items() if k != "expected_version"})
check("copy", "POST /copy", status == 201 and json.loads(body)["outcome"] == "copied", f"{status} {body.strip()}")

# AC4: refusals write nothing.
before = count()
fresh = dict(json.loads(request), request_key="proof-refused", base_version=4, expected_version=4)
def refuse(name, want_status, want, path=url, payload=fresh, **kw):
    status, body, _ = call("POST", path, payload, **kw)
    check("AC4", name, status == want_status and want in body and count() == before, f"{status} {body.strip()}")
refuse("anonymous", 401, "unauthorized", anonymous=True)
refuse("cross-origin", 403, "forbidden", headers={"Origin": "http://evil.test", "Sec-Fetch-Site": "cross-site"})
refuse("missing member header", 409, '"field":"member"', headers={"X-Chitragupta-Member": None})
refuse("wrong member header", 409, '"field":"member"', headers={"X-Chitragupta-Member": doc_id})
refuse("unknown document", 404, "not_found", path="/api/v1/documents/01960a40-2000-7000-8000-000000000fff/revisions")
refuse("stale head", 409, '"field":"expected_version"', payload=dict(fresh, expected_version=2, base_version=2))
with db:
    db.execute("UPDATE documents SET kind='cover_letter' WHERE id=?", (doc_id,))
refuse("non-resume document", 400, "is not a resume")

admin = http.cookiejar.CookieJar()
opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(admin))
member = None
status, body, _ = call("POST", "/api/v1/auth/login", {"username": "proof-admin", "password": os.environ["ADMIN_PASSWORD"]})
assert status == 200, (status, body)
me = json.loads(call("GET", "/api/v1/auth/me")[1]); member = (me.get("user") or me)["id"]
status, body, _ = call("POST", url, fresh)
check("AC4", "admin role", status == 403 and '"forbidden"' in body and count() == before, f"{status} {body.strip()}")
status, body, _ = call("POST", "/api/v1/admin/users", {"username": "proof-gated"})
assert status == 201, status
temporary = json.loads(body)["temporary_password"]
opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
member = None
status, body, _ = call("POST", "/api/v1/auth/login", {"username": "proof-gated", "password": temporary})
assert status == 200, status
me = json.loads(call("GET", "/api/v1/auth/me")[1]); member = (me.get("user") or me)["id"]
status, body, _ = call("POST", url, fresh)
check("AC4", "password-gated account", status == 403 and "must_change_password" in body and count() == before, f"{status} {body.strip()}")
print(f"\n{sum(results)}/{len(results)} passed")
sys.exit(0 if all(results) else 1)
