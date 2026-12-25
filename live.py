"""Live check of CHIT-100 against a throwaway server holding the fictional seed profile."""
import json, os, pathlib, secrets, subprocess, sys, time, urllib.request

repo, out = pathlib.Path(sys.argv[1]), pathlib.Path(sys.argv[2])
out.mkdir(parents=True, exist_ok=True)
data = out / "data"
exe = out / "chitragupta.exe"
base = "http://127.0.0.1:8177"
env = dict(os.environ, DATA_DIR=str(data), APP_BASE_URL=base, LISTEN_ADDR="127.0.0.1:8177", COOKIE_SECURE="false", ADMIN_USERNAME="proofadmin", ADMIN_PASSWORD=secrets.token_urlsafe(24))

subprocess.run(["go", "build", "-o", str(exe), "./cmd/chitragupta"], cwd=repo / "backend", check=True)
server = subprocess.Popen([str(exe)], env=env, stdout=open(out / "server.log", "w"), stderr=subprocess.STDOUT)


token = ""


def rpc(method, params):
    req = urllib.request.Request(base + "/mcp", data=json.dumps({"jsonrpc": "2.0", "id": 1, "method": method, "params": params}).encode(),
                                 headers={"Authorization": "Bearer " + token, "Content-Type": "application/json",
                                          "Accept": "application/json, text/event-stream"})
    body = urllib.request.urlopen(req, timeout=30).read().decode()
    if not body.lstrip().startswith("{"):
        body = [l[5:] for l in body.splitlines() if l.startswith("data:")][-1]
    return json.loads(body)["result"]


def tool(name, args):
    res = rpc("tools/call", {"name": name, "arguments": args})
    return json.loads(res["content"][0]["text"]), res.get("isError", False)


transcript, rows = [], []


def check(criterion, scenario, ok, observed):
    rows.append((criterion, scenario, "pass" if ok else "fail", observed))


try:
    for _ in range(100):
        try:
            urllib.request.urlopen(base + "/healthz", timeout=1)
            break
        except urllib.error.HTTPError:
            break
        except OSError:
            time.sleep(0.1)
    time.sleep(1)

    subprocess.run([str(exe), "seed"], env=env, check=True, capture_output=True)
    made = subprocess.run([str(exe), "admin", "create-token", "demo", "--scopes", "read,documents:write"],
                          env=env, check=True, capture_output=True, text=True)
    token = made.stdout.strip().splitlines()[-1]

    profile, _ = tool("get_profile", {})
    (out / "profile.json").write_text(json.dumps(profile, indent=2), encoding="utf-8")
    sections = {s["slug"]: s for s in profile["sections"]}
    work_section, skill_section = sections["work"], sections["skills"]
    work = work_section["entries"][0]
    edu_section = sections["education"]
    edu = edu_section["entries"][0]
    skill = skill_section["entries"][0]
    h1 = work["data"]["highlights"][0]

    def args(entry_extra=None, section=work_section, entry=work, content_extra=None, section_extra=None, **top):
        return {"schema_version": 1, "title": "Live check", **top, "content": {**(content_extra or {}), "sections": [
            {"section_id": section["id"], **(section_extra or {}), "entries": [{"entry_id": entry["id"], **(entry_extra or {})}]}]}}

    def save(label, a):
        result, is_error = tool("save_resume", a)
        transcript.append({"label": label, "arguments": a, "isError": is_error, "result": result})
        return result, is_error

    def document(doc_id):
        got, _ = tool("get_document", {"document_id": doc_id})
        transcript.append({"label": "get_document", "content": got["revision"]["content"]})
        return got["revision"]["content"]

    a = args(entry_extra={"highlight_ids": [h1["id"]], "display_style": "compact",
                          "field_overrides": {"position": "Overridden Position", "location": "Remote"},
                          "highlight_overrides": [{"id": h1["id"], "text": "Overridden highlight."}]},
             content_extra={"headline_override": "Overridden Headline", "summary_override": "Overridden summary."},
             section_extra={"title_override": "Overridden Section"})
    a["content"]["sections"].append({"section_id": skill_section["id"], "entries": [{"entry_id": skill["id"], "is_featured": True}]})
    a["content"]["sections"].append({"section_id": edu_section["id"], "entries": [{"entry_id": edu["id"], "field_overrides": {"area": ""}}]})
    created, is_error = save("all seven overrides", a)
    content = document(created["document"]["id"]) if not is_error else None
    if content:
        b, s, e, k = content["basics"], content["sections"][0], content["sections"][0]["entries"][0], content["sections"][1]["entries"][0]
        check("AC1", "headline, summary and section title are frozen as overridden",
              (b["headline"], b["summary"], s["title"]) == ("Overridden Headline", "Overridden summary.", "Overridden Section"),
              f"{b['headline']!r} / {b['summary']!r} / {s['title']!r}")
        check("AC1", "source holds the pre-override profile values",
              b["source"] == {"headline": profile["basics"]["title"], "summary": ""} and s["source"]["title"] == work_section["title"]
              and e["source"]["fields"] == {"position": work["data"]["position"], "location": ""}
              and e["source"]["highlights"] == [h1] and e["source"]["display_style"] == work["display_style"]
              and k["source"]["is_featured"] == skill["is_featured"],
              json.dumps({"basics": b["source"], "section": s["source"], "entry": e["source"], "skill": k["source"]}))
        check("AC1", "entry data carries the overrides, order and optional removal",
              e["data"]["position"] == "Overridden Position" and e["data"]["location"] == "Remote" and e["display_style"] == "compact"
              and [h["text"] for h in e["data"]["highlights"]] == ["Overridden highlight."] and k["is_featured"] is True,
              json.dumps(e["data"]["highlights"]))
        ed = content["sections"][2]["entries"][0]
        check("edge", "empty field override removes an optional field and keeps its source",
              "area" not in ed["data"] and ed["source"]["fields"] == {"area": edu["data"]["area"]}, json.dumps(ed["data"]))
        check("AC1", "source versions match the profile rows",
              (b["basics_version"], e["entry_version"]) == (profile["basics"]["version"], work["version"]) and s["section_version"] >= 1,
              f"basics_version={b['basics_version']} section_version={s['section_version']} entry_version={e['entry_version']}")
    else:
        check("AC1", "save with all seven overrides", False, json.dumps(created))

    blank, is_error = save("empty headline and summary", args(content_extra={"headline_override": "", "summary_override": ""}))
    b = document(blank["document"]["id"])["basics"]
    check("edge", "empty headline and summary overrides blank the values", b["headline"] == "" and "summary" not in b and b["overrides"] == {"headline": "", "summary": ""}, json.dumps({k: b.get(k) for k in ("headline", "summary", "overrides", "source")}))

    def rejected(criterion, scenario, a, code, field):
        result, is_error = save(scenario, a)
        err = result.get("error", {})
        got = (err.get("code"), err.get("details", [{}])[0].get("field"))
        check(criterion, scenario, is_error and got == (code, field), f"{got[0]} {got[1]}: {err.get('details', [{}])[0].get('message')}")

    at = "content.sections[0].entries[0]."
    rejected("AC2", "display_style on a skill entry", args({"display_style": "full"}, skill_section, skill), "invalid_input", at + "display_style")
    rejected("AC2", "is_featured on a work entry", args({"is_featured": True}), "invalid_input", at + "is_featured")
    rejected("AC2", "empty value on a required field", args({"field_overrides": {"position": ""}}), "invalid_input", at + "field_overrides.position")
    rejected("AC2", "highlight override outside the selection", args({"highlight_ids": [], "highlight_overrides": [{"id": h1["id"], "text": "x"}]}), "invalid_input", at + "highlight_overrides[0].id")
    rejected("AC3", "theme_overrides", args(theme_overrides={}), "unsupported_field", "theme_overrides")
    rejected("AC4", "duplicate highlight_overrides id", args({"highlight_overrides": [{"id": h1["id"], "text": "a"}, {"id": h1["id"], "text": "b"}]}), "invalid_input", at + "highlight_overrides[1].id")
    # Step 5 answers before step 7 looks the document up.
    rejected("AC4", "duplicate id is reported before the target lookup", args({"highlight_overrides": [{"id": h1["id"], "text": "a"}] * 2}, base_document_id=work["id"]), "invalid_input", at + "highlight_overrides[1].id")

    after, _ = tool("get_profile", {})
    check("edge", "saving overrides leaves the profile unchanged", after == profile, "get_profile is identical before and after")

    tools = {t["name"]: t for t in rpc("tools/list", {})["tools"]}
    schema = json.dumps(tools["save_resume"]["inputSchema"])
    check("docs", "advertised schema no longer says Phase 10 is rejected", "Phase 10" not in schema and "Phase 11" in schema, "no 'Phase 10' text; theme_overrides still marked Phase 11")
finally:
    server.terminate()
    server.wait(timeout=10)

(out / "transcript.json").write_text(json.dumps(transcript, indent=2), encoding="utf-8")
table = "| Criterion | Scenario | Status | Observed |\n|---|---|---|---|\n" + "".join(f"| {c} | {s} | {st} | {o.replace('|', '/')} |\n" for c, s, st, o in rows)
(out / "results.md").write_text(table, encoding="utf-8")
print(table)
