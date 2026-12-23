"""CHIT-87 live check: drives /mcp of a running server and checks stored state.

usage: python verify.py <proof-dir> <run-dir>
"""

import json
import sqlite3
import sys
import urllib.request
from pathlib import Path

proof, run = Path(sys.argv[1]), Path(sys.argv[2])
URL = "http://127.0.0.1:18187/mcp"
TOKEN = (proof / "token").read_text().strip()
DB = next((proof / "data").glob("*.db"))
BATCH = "batch_upsert_profile_entries"

log = []
results = []
session = {}


def rpc(method, params, notify=False):
    body = {"jsonrpc": "2.0", "method": method, "params": params}
    if not notify:
        body["id"] = len(log) + 1
    headers = {
        "Authorization": "Bearer " + TOKEN,
        "Content-Type": "application/json",
        "Accept": "application/json, text/event-stream",
        **session,
    }
    req = urllib.request.Request(URL, json.dumps(body).encode(), headers)
    with urllib.request.urlopen(req) as res:
        if sid := res.headers.get("Mcp-Session-Id"):
            session["Mcp-Session-Id"] = sid
        raw = res.read().decode()
    if notify:
        return None
    if raw.startswith(("event:", "data:")):
        raw = [line[5:] for line in raw.splitlines() if line.startswith("data:")][-1]
    return json.loads(raw)["result"]


def call(label, arguments, tool=BATCH):
    out = rpc("tools/call", {"name": tool, "arguments": arguments})
    text = out["content"][0]["text"]
    if tool == BATCH:
        log.append(f"## {label}\nrequest:  {json.dumps(arguments)}\nisError:  {out.get('isError', False)}\nresponse: {text}\n")
    return out.get("isError", False), text


def state():
    con = sqlite3.connect(DB.as_uri() + "?mode=ro", uri=True)
    demo = "(SELECT id FROM users WHERE username='demo')"
    sections = con.execute(f"SELECT id, slug, title, version, deleted_at FROM profile_sections WHERE user_id={demo} ORDER BY id").fetchall()
    entries = con.execute(f"SELECT count(*) FROM profile_entries WHERE user_id={demo}").fetchone()[0]
    revisions = con.execute(f"SELECT count(*) FROM profile_revisions WHERE user_id={demo}").fetchone()[0]
    con.close()
    return sections, entries, revisions


def check(criterion, scenario, ok, observed):
    results.append((criterion, scenario, "pass" if ok else "fail", observed))


def counts():
    s, e, r = state()
    return f"{sum(1 for x in s if x[4] is None)} live sections, {e} entries, {r} revisions"


def refused(criterion, scenario, args, code, field, message=None):
    before = state()
    is_error, text = call(scenario, args)
    body = json.loads(text).get("error", {})
    detail = (body.get("details") or [{}])[0]
    ok = (is_error and body.get("code") == code and detail.get("field") == field
          and (message is None or detail.get("message") == message) and state() == before)
    check(criterion, scenario, ok, f"{body.get('code')} on {detail.get('field')}: {detail.get('message')}; state unchanged={state() == before}")


rpc("initialize", {"protocolVersion": "2025-06-18", "capabilities": {}, "clientInfo": {"name": "proof", "version": "1"}})
rpc("notifications/initialized", {}, notify=True)

tools = {t["name"]: t for t in rpc("tools/list", {})["tools"]}
schema = tools[BATCH]["inputSchema"]
(run / "input-schema.json").write_text(json.dumps(schema, indent=2))
check("contract 7.1", "tools/list advertises sections and section_ref",
      schema["properties"]["sections"]["maxItems"] == 50 and "section_ref" in schema["properties"]["entries"]["items"]["properties"],
      "sections (maxItems 50) and entries.section_ref present")

# AC1: profile-write.v1 8.1.
example = {
    "schema_version": 1, "idempotency_key": "import-2026-12-22-01",
    "sections": [{"ref": "talks", "title": "Conference Talks"}],
    "entries": [{"section_ref": "talks", "data": {
        "title": "Pipelines on a Budget", "organization": "Example Data Meetup", "startDate": "2024-05",
        "highlights": [{"text": "Presented to 80 engineers."}]}}],
}
_, before_entries, before_revisions = state()
is_error, first = call("AC1 PW 8.1", example)
body = json.loads(first)
_, entries, revisions = state()
section_id = body["sections"][0]["section_id"]
_, profile = call("get_profile", {"view": "full"}, tool="get_profile")
(run / "get-profile-after-8.1.json").write_text(json.dumps(json.loads(profile), indent=2))
stored = next(s for s in json.loads(profile)["sections"] if s.get("id") == section_id or s.get("section_id") == section_id)
ok = (not is_error and body["sections"][0]["ref"] == "talks" and body["sections"][0]["outcome"] == "created"
      and body["entries"][0]["section_id"] == section_id and stored["title"] == "Conference Talks"
      and len(stored["entries"]) == 1 and entries == before_entries + 1 and revisions == before_revisions + 1)
check("AC1", "PW 8.1 creates section and entry, ref maps to new ID, one revision", ok,
      f"slug {body['sections'][0]['slug']}, entry in new section, revisions {before_revisions}->{revisions}")

before = state()
_, again = call("AC1 replay with the same key", example)
check("AC1", "Repeating the key returns the same bytes", again == first and state() == before,
      f"bytes identical={again == first}, state unchanged={state() == before}")

example["idempotency_key"] = "import-2"
_, second = call("slug suffix on a repeat import", example)
check("PW 3.2", "Same title again gets a suffixed slug", json.loads(second)["sections"][0]["slug"] == "conference-talks-2",
      "slug " + json.loads(second)["sections"][0]["slug"])

# Rename, then AC2: stale rename.
rename = lambda version, title: {"schema_version": 1, "sections": [{"section_id": section_id, "expected_version": version, "title": title}]}
_, out = call("rename", rename(1, "Talks"))
got = json.loads(out)["sections"][0]
check("PW 3.2", "Rename changes title and version only", got["outcome"] == "updated" and got["version"] == 2 and got["slug"] == "conference-talks",
      f"outcome {got['outcome']}, version {got['version']}, slug {got['slug']}")
before = state()
_, out = call("equal title", rename(2, "Talks"))
got = json.loads(out)
check("PW 4.2", "Equal title is unchanged", got["sections"][0]["outcome"] == "unchanged" and got["revision"] is None and state() == before,
      f"outcome {got['sections'][0]['outcome']}, revision {got['revision']}")
refused("AC2", "Stale rename (PW 8.4) plus a new section and entry",
        {"schema_version": 1,
         "sections": [{"section_id": section_id, "expected_version": 1, "title": "Old"}, {"ref": "x", "title": "Never"}],
         "entries": [{"section_ref": "x", "data": {"title": "Never"}}]},
        "conflict", "sections.expected_version", "section changed since you loaded it")

# AC3: shape and duplicate refusals.
create = {"ref": "a", "title": "A"}
batch = lambda sections, entries=(): {"schema_version": 1, "sections": sections, "entries": list(entries)}
refused("AC3", "Undeclared section_ref", batch([create], [{"section_ref": "b", "data": {"title": "T"}}]), "invalid_input", "entries.section_ref")
refused("AC3", "Duplicate ref", batch([create, create]), "invalid_input", "sections.ref")
dup = {"section_id": section_id, "expected_version": 2, "title": "B"}
refused("AC3", "Duplicate section_id", batch([dup, dup]), "invalid_input", "sections.section_id")
refused("AC3", "Item with both section_id and ref", batch([{**dup, "ref": "a"}]), "invalid_input", "sections.ref")
refused("AC3", "Item with neither section_id nor ref", batch([{"title": "A"}]), "invalid_input", "sections.section_id")
refused("AC3", "Entry with both section_id and section_ref",
        batch([create], [{"section_id": section_id, "section_ref": "a", "data": {"title": "T"}}]), "invalid_input", "entries.section_ref")

# AC5: a later failure leaves no new section.
refused("AC5", "Bad date in the second entry after a valid new section and rename",
        batch([create, {"section_id": section_id, "expected_version": 2, "title": "Gone"}],
              [{"section_ref": "a", "data": {"title": "Good"}}, {"section_ref": "a", "data": {"title": "Bad", "startDate": "May 2024"}}]),
        "invalid_input", "entries.data.startDate")

# AC4: the cap.
live = sum(1 for s in state()[0] if s[4] is None)
_, out = call(f"fill from {live} to 50 live sections",
              batch([{"ref": f"f{i}", "title": "Filler"} for i in range(50 - live)]))
total = sum(1 for s in state()[0] if s[4] is None)
check("AC4", "Fill to 50 live sections in one batch", total == 50, counts())
refused("AC4", "Create at 50 live sections", batch([create]), "invalid_input", "sections.title", "a profile holds at most 50 sections")
_, out = call("rename at the cap", rename(2, "Speaking"))
got = json.loads(out)["sections"][0]
check("AC4", "Rename works at 50 live sections", got["outcome"] == "updated" and got["version"] == 3, f"outcome {got['outcome']}, version {got['version']}")

(run / "calls.log").write_text("\n".join(log), encoding="utf-8")
table = "| Criterion | Scenario | Observed | Status |\n|---|---|---|---|\n"
table += "".join(f"| {c} | {s} | {o} | {st} |\n" for c, s, st, o in results)
(run / "results.md").write_text(table, encoding="utf-8")
print(table)
print("passed", sum(r[2] == "pass" for r in results), "failed", sum(r[2] == "fail" for r in results))
