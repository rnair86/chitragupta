"""CHIT-103 live proof: restore against a running server with the fictional seed profile."""

import http.cookiejar
import json
import os
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request

binary, repo = sys.argv[1], sys.argv[2]
BASE = "http://127.0.0.1:18473"
work = tempfile.mkdtemp(prefix="chit103-")
env = dict(
    os.environ,
    LISTEN_ADDR="127.0.0.1:18473",
    APP_BASE_URL=BASE,
    COOKIE_SECURE="false",
    DATA_DIR=os.path.join(work, "data"),
    BUNDLED_FONTS_DIR=os.path.join(repo, "build", ".cache", "fonts"),
    ADMIN_USERNAME="proofadmin",
    ADMIN_PASSWORD="proof-only-password-123",
)
server = subprocess.Popen([binary], env=env, cwd=work, stdout=open(os.path.join(os.path.dirname(os.path.abspath(__file__)), "server.log"), "w"), stderr=subprocess.STDOUT)
opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))


def call(method, path, body=None, headers=None):
    request = urllib.request.Request(BASE + path, method=method, data=None if body is None else json.dumps(body).encode())
    for key, value in {"Content-Type": "application/json", "Origin": BASE, **(headers or {})}.items():
        request.add_header(key, value)
    try:
        with opener.open(request, timeout=10) as response:
            return response.status, json.loads(response.read() or b"null"), response.headers
    except urllib.error.HTTPError as err:
        return err.code, json.loads(err.read() or b"null"), err.headers


def check(label, ok):
    print(("PASS " if ok else "FAIL ") + label)
    if not ok:
        check.failed = True


check.failed = False
try:
    for _ in range(100):
        try:
            if call("GET", "/ready")[0] == 200:
                break
        except (OSError, ValueError):
            pass
        time.sleep(0.2)
    password = subprocess.check_output([binary, "seed"], env=env, cwd=work, stderr=subprocess.DEVNULL).decode().strip()
    status, me, _ = call("POST", "/api/v1/auth/login", {"username": "demo", "password": password})
    member = {"X-Chitragupta-Member": me["id"]}
    _, token, _ = call("POST", "/api/v1/tokens", {"name": "proof", "scopes": ["documents:write"]}, member)
    bearer = {"Authorization": "Bearer " + token["plaintext"], "Accept": "application/json, text/event-stream"}

    def tool(name, args):
        rpc = {"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": name, "arguments": args}}
        reply = call("POST", "/mcp", rpc, bearer)[1]["result"]
        assert not reply.get("isError"), reply
        return reply["structuredContent"]

    profile = tool("get_profile", {})
    sections = {s["slug"]: s for s in profile["sections"]}

    def selection(*slugs):
        return {"sections": [{"section_id": sections[x]["id"], "entries": [{"entry_id": e["id"]} for e in sections[x]["entries"]]} for x in slugs]}

    def save(n, **extra):
        return tool("save_resume", {"schema_version": 1, "idempotency_key": "proof-%d" % n, **extra})

    doc = save(1, title="First title", company="First Co", role="First Role", jd_text="Old job text", content=selection("work", "education"))["document"]["id"]
    save(2, document_id=doc, expected_version=1, title="Second title", content=selection("skills"))
    save(3, document_id=doc, expected_version=2, title="Third title", company="Third Co", jd_text="Current job text", content=selection("education"))

    def view(version=None):
        return call("GET", "/api/v1/documents/%s%s" % (doc, "?version=%d" % version if version else ""), headers=member)[1]

    def restore(version, key, expected):
        path = "/api/v1/documents/%s/revisions/%s/restore" % (doc, version)
        return call("POST", path, {"request_key": key, "expected_version": expected}, member)

    status, got, headers = restore(1, "restore-1", 3)
    print(status, json.dumps(got, indent=2))
    check("200 outcome restored, revision 4", status == 200 and got["outcome"] == "restored" and got["revision"]["version"] == 4)
    check("Cache-Control no-store", headers["Cache-Control"] == "no-store")
    one, four = view(1), view(4)
    check("content identical to version 1", one["revision"]["content"] == four["revision"]["content"])
    check("template identical to version 1", one["revision"]["template"] == four["revision"]["template"])
    head = four["document"]
    check("head title/company/role from version 1", (head["title"], head["company"], head["role"]) == ("First title", "First Co", "First Role"))
    check("head jd_text unchanged", head["jd_text"] == "Current job text")

    status, again, _ = restore(1, "restore-1", 3)
    check("retry replays revision 4", status == 200 and again["revision"]["id"] == got["revision"]["id"])
    check("retry appended nothing", view()["document"]["version"] == 4)
    for label, args, want_status, code in [
        ("reused key, other body", (1, "restore-1", 4), 409, "idempotency_key_reused"),
        ("stale expected_version", (1, "restore-2", 3), 409, "conflict"),
        ("missing version", (99, "restore-3", 4), 404, "not_found"),
        ("malformed version", ("one", "restore-4", 4), 404, "not_found"),
    ]:
        status, body, _ = restore(*args)
        print(status, json.dumps(body))
        check(label, status == want_status and body["code"] == code)
    check("refusals wrote nothing", view()["document"]["version"] == 4 and len(view()["revisions"]) == 4)
finally:
    server.kill()
    server.wait()
sys.exit(1 if check.failed else 0)
