"""Drive the CHIT-83 reorder routes against a fresh server with fictional data.

Usage: python -I prove_reorder.py <repo-root> <run-dir>
"""
import http.cookiejar, json, os, secrets, socket, subprocess, sys, tempfile, time, urllib.error, urllib.request

repo, run_dir = sys.argv[1], sys.argv[2]
os.makedirs(run_dir, exist_ok=True)
transcript = open(os.path.join(run_dir, "transcript.log"), "w", encoding="utf-8")
results = []


def log(line=""):
    print(line)
    transcript.write(line + "\n")


def check(name, ok):
    results.append((name, ok))
    log(("PASS " if ok else "FAIL ") + name)


with socket.socket() as s:
    s.bind(("127.0.0.1", 0))
    port = s.getsockname()[1]
base = f"http://127.0.0.1:{port}"
work = tempfile.mkdtemp(prefix="chit83-proof-")
binary = os.path.join(work, "chitragupta.exe" if os.name == "nt" else "chitragupta")
subprocess.run(["go", "build", "-o", binary, "./cmd/chitragupta"], cwd=os.path.join(repo, "backend"), check=True)
admin_password = secrets.token_urlsafe(18)
env = dict(os.environ, LISTEN_ADDR=f"127.0.0.1:{port}", APP_BASE_URL=base, COOKIE_SECURE="false",
           LOGIN_RATE="60", DATA_DIR=os.path.join(work, "data"), ADMIN_USERNAME="proofadmin",
           ADMIN_PASSWORD=admin_password, BUNDLED_FONTS_DIR=os.path.join(repo, "build", ".cache", "fonts"))
server_log = open(os.path.join(run_dir, "server.log"), "w", encoding="utf-8")
server = subprocess.Popen([binary], cwd=work, env=env, stdout=server_log, stderr=subprocess.STDOUT)


class Client:
    def __init__(self):
        self.opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
        self.member = None

    def call(self, method, path, body=None, show=False):
        headers = {"Origin": base}
        if body is not None:
            headers["Content-Type"] = "application/json"
        if self.member:
            headers["X-Chitragupta-Member"] = self.member
        data = None if body is None else json.dumps(body).encode()
        request = urllib.request.Request(base + "/api/v1" + path, data=data, headers=headers, method=method)
        try:
            with self.opener.open(request) as response:
                status, raw = response.status, response.read()
        except urllib.error.HTTPError as error:
            status, raw = error.code, error.read()
        parsed = json.loads(raw) if raw else None
        if show:
            log(f"> {method} /api/v1{path}")
            if body is not None:
                log("> " + json.dumps(body))
            log(f"< {status} " + json.dumps(parsed))
        return status, parsed

    def login(self, username, password):
        status, me = self.call("POST", "/auth/login", {"username": username, "password": password})
        assert status == 200, (status, me)
        self.member = me["id"]


try:
    for _ in range(100):
        try:
            urllib.request.urlopen(base + "/readyz")
            break
        except urllib.error.HTTPError:
            break
        except OSError:
            time.sleep(0.1)
    demo_password = subprocess.run([binary, "seed"], cwd=work, env=env, check=True, capture_output=True,
                                   text=True).stdout.strip()
    demo = Client()
    demo.login("demo", demo_password)

    def profile():
        return demo.call("GET", "/profile")[1]

    def revisions():
        return demo.call("GET", "/profile/revisions")[1]["revisions"]

    def sections():
        return profile()["sections"]

    def section(section_id):
        return next(s for s in sections() if s["id"] == section_id)

    def rows(items):
        return [(r["id"], r["sort_order"], r["version"]) for r in items]

    def moved(items, *indexes):
        return [{"id": items[i]["id"], "expected_version": items[i]["version"]} for i in indexes]

    def refused(name, path, body, status, field=None, client=None):
        before, revs = profile(), revisions()
        got, answer = (client or demo).call("PUT", path, body, show=True)
        fields = [d.get("field") for d in (answer or {}).get("details") or []]
        ok = got == status and (field is None or field in fields)
        check(f"{name}: {status}" + (f" on {field}" if field else ""), ok)
        check(f"{name}: profile and history unchanged", profile() == before and revisions() == revs)

    log("== AC1: a valid swap moves both rows, raises versions, adds one revision")
    before, revs = sections(), revisions()
    order = [s["id"] for s in before]
    order[0], order[1] = order[1], order[0]
    status, answer = demo.call("PUT", "/profile/section-order", {"order": order, "moved": moved(before, 1, 0)}, show=True)
    check("AC1 sections: 200 with the whole scope in the new order",
          status == 200 and [i["id"] for i in answer["items"]] == order)
    after = sections()
    check("AC1 sections: both rows moved and rose one version",
          rows(after)[:2] == [(before[1]["id"], 0, before[1]["version"] + 1), (before[0]["id"], 1, before[0]["version"] + 1)])
    check("AC1 sections: no other row changed", rows(after)[2:] == rows(before)[2:])
    new = revisions()
    log(f"revisions: {len(revs)} -> {len(new)}; newest: created_by={new[0]['created_by']}")
    # The seed already wrote history, so the swap adds exactly one.
    check("AC1 sections: exactly one user revision added", len(new) == len(revs) + 1 and new[0]["created_by"] == "user")

    log("\n== AC2: stored 0,1,3 and a swap of the first two")
    status, talks = demo.call("POST", "/profile/sections", {"title": "Conference Talks"})
    assert status == 201, talks
    for title in ["Alpha", "Bravo", "Charlie", "Delta"]:
        status, entry = demo.call("POST", f"/profile/sections/{talks['id']}/entries", {"data": {"title": title}})
        assert status == 201, entry
    third = section(talks["id"])["entries"][2]
    assert demo.call("DELETE", f"/profile/entries/{third['id']}?expected_version={third['version']}")[0] == 204
    entries = section(talks["id"])["entries"]
    log("stored sort_order: " + str([e["sort_order"] for e in entries]))
    check("AC2 setup: stored sort_order is 0,1,3", [e["sort_order"] for e in entries] == [0, 1, 3])
    path = f"/profile/sections/{talks['id']}/entry-order"
    order = [entries[1]["id"], entries[0]["id"], entries[2]["id"]]
    refused("AC2 third row left out of moved", path, {"order": order, "moved": moved(entries, 1, 0)}, 409, "order")
    revs = revisions()
    status, answer = demo.call("PUT", path, {"order": order, "moved": moved(entries, 1, 0, 2)}, show=True)
    check("AC2: with the third listed, 200 and it becomes 2",
          status == 200 and answer["items"][2] == {"id": entries[2]["id"], "sort_order": 2, "version": entries[2]["version"] + 1})
    check("AC2: stored sort_order is now 0,1,2", [e["sort_order"] for e in section(talks["id"])["entries"]] == [0, 1, 2])
    check("AC2: exactly one revision added", len(revisions()) == len(revs) + 1)

    log("\n== AC3: stale version (RR 9.5), missing row, added row")
    page = sections()
    order = [s["id"] for s in page]
    order[0], order[1] = order[1], order[0]
    second = page[1]
    status, renamed = demo.call("PUT", f"/profile/sections/{second['id']}", {
        "expected_version": second["version"], "title": second["title"] + " (renamed)", "is_hidden": second["is_hidden"]})
    assert status == 200, renamed
    stale = [{"id": second["id"], "expected_version": second["version"]},
             {"id": page[0]["id"], "expected_version": page[0]["version"]}]
    refused("AC3 stale version", "/profile/section-order", {"order": order, "moved": stale}, 409, "moved.expected_version")
    status, answer = demo.call("PUT", "/profile/section-order", {"order": order, "moved": stale})
    check("AC3 stale version: body matches the RR 9.5 example", answer == {
        "code": "conflict", "message": "Your profile changed since you loaded it",
        "details": [{"index": 0, "field": "moved.expected_version", "message": "changed since you loaded it"}]})
    page = sections()
    refused("AC3 missing row", "/profile/section-order", {"order": [s["id"] for s in page][1:], "moved": []}, 409, "order")
    assert demo.call("POST", "/profile/sections", {"title": "Added Later"})[0] == 201
    order = [s["id"] for s in page]
    order[0], order[1] = order[1], order[0]
    refused("AC3 added row", "/profile/section-order", {"order": order, "moved": moved(page, 1, 0)}, 409, "order")

    log("\n== AC4: duplicate 400, unknown or foreign 404")
    page = sections()
    ids = [s["id"] for s in page]
    refused("AC4 duplicate ID", "/profile/section-order", {"order": [ids[0]] + ids, "moved": []}, 400, "order")
    unknown = "01960a3e-8000-7a00-8000-000000000999"
    refused("AC4 unknown section ID", "/profile/section-order", {"order": ids[1:] + [unknown], "moved": []}, 404)
    refused("AC4 unknown path section", f"/profile/sections/{unknown}/entry-order", {"order": [], "moved": []}, 404)
    admin = Client()
    admin.login("proofadmin", admin_password)
    status, created = admin.call("POST", "/admin/users", {"username": "intruder"})
    assert status == 201, status
    intruder = Client()
    intruder.login("intruder", created["temporary_password"])
    assert intruder.call("POST", "/auth/change-password", {
        "current_password": created["temporary_password"], "new_password": secrets.token_urlsafe(18)})[0] == 204
    refused("AC4 another member's section IDs", "/profile/section-order", {"order": ids, "moved": []}, 404, client=intruder)
    refused("AC4 another member's path section", path, {"order": [], "moved": []}, 404, client=intruder)

    log("\n== AC5: an unchanged order writes nothing")
    before, revs = profile(), revisions()
    status, answer = demo.call("PUT", "/profile/section-order", {"order": ids, "moved": []}, show=True)
    check("AC5 sections: 200 with stored values", status == 200 and rows(answer["items"]) == rows(before["sections"]))
    entries = section(talks["id"])["entries"]
    status, answer = demo.call("PUT", path, {"order": [e["id"] for e in entries], "moved": []}, show=True)
    check("AC5 entries: 200 with stored values", status == 200 and rows(answer["items"]) == rows(entries))
    check("AC5: profile (updated_at included) and history unchanged", profile() == before and revisions() == revs)

    log("\n== AC4: revoked session 401")
    stale_client = Client()
    stale_client.login("demo", demo_password)
    cookies = next(h for h in stale_client.opener.handlers if isinstance(h, urllib.request.HTTPCookieProcessor)).cookiejar
    revoked = list(cookies)
    assert stale_client.call("POST", "/auth/logout")[0] == 204
    for cookie in revoked:
        cookies.set_cookie(cookie)
    order = list(ids)
    order[0], order[1] = order[1], order[0]
    refused("AC4 revoked session, sections", "/profile/section-order",
            {"order": order, "moved": moved(page, 1, 0)}, 401, client=stale_client)
    refused("AC4 revoked session, entries", path, {"order": [], "moved": []}, 401, client=stale_client)
finally:
    server.terminate()
    server.wait()
    server_log.close()
    failed = [name for name, ok in results if not ok]
    log(f"\n{len(results) - len(failed)} passed, {len(failed)} failed")
    transcript.close()
sys.exit(1 if failed or not results else 0)
