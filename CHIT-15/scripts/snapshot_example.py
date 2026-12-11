"""Throwaway generator for the profile-snapshot.v1 examples (not shipped).

Canonical form here is RFC 8785 restricted to what the examples use: ASCII keys,
strings, integers, booleans, objects and arrays. Python's sort_keys order equals
RFC 8785's UTF-16 order for ASCII keys, and its escaping matches for this data.
"""
import copy
import hashlib
import json
import sys

S_WORK = "01960a3e-8000-7a00-8000-000000000101"
S_EDU = "01960a3e-8000-7a00-8000-000000000102"
E_LIVE = "01960a3e-9000-7b00-8000-000000000201"
E_GONE = "01960a3e-9000-7b00-8000-000000000202"
H1 = "01960a3e-a000-7c00-8000-000000000301"
H2 = "01960a3e-a000-7c00-8000-000000000302"
SV = "01960a3e-b000-7d00-8000-000000000401"

# Stored rows, as Phase 4 would hold them (JSON columns already decoded).
basics_row = {
    "name": "Jordan Example",
    "title": "Data Engineer",
    "email": "jordan@example.com",
    "phone": "",
    "location_json": {"city": "Springfield", "countryCode": "US"},
    "links_json": [{"label": "Portfolio", "url": "https://example.com/jordan"}],
    "summary_variants_json": [
        {"id": SV, "name": "Default", "summary": "Builds reliable data pipelines for small teams."}
    ],
    "custom_json": {},
    "version": 4,
}
section_rows = [
    {"id": S_EDU, "slug": "education", "title": "Education", "entry_type": "education",
     "sort_order": 1, "is_hidden": 1, "is_custom": 0, "deleted_at": None},
    {"id": S_WORK, "slug": "work", "title": "Work", "entry_type": "work",
     "sort_order": 0, "is_hidden": 0, "is_custom": 0, "deleted_at": None},
]
entry_rows = [
    {"id": E_GONE, "section_id": S_WORK, "entry_type": "work",
     "data_json": {"name": "Sample Logistics", "position": "Analyst",
                   "startDate": "2019-06", "endDate": "2022-02"},
     "display_style": "compact", "is_featured": 0, "sort_order": 1, "version": 3,
     "deleted_at": 1765400000000, "updated_at": 1765400000000},
    {"id": E_LIVE, "section_id": S_WORK, "entry_type": "work",
     "data_json": {"name": "Example Robotics", "position": "Data Engineer",
                   "employment_type": "full_time", "startDate": "2022-03", "endDate": "",
                   "highlights": [
                       {"id": H1, "text": "Cut nightly batch time from 4 hours to 50 minutes."},
                       {"id": H2, "text": "Mentored two junior engineers."}],
                   "custom": {}},
     "display_style": "full", "is_featured": 0, "sort_order": 0, "version": 7,
     "deleted_at": None, "updated_at": 1765300000000},
]


def empty(v):
    return v is None or v == "" or v == [] or v == {}


def prune(obj):
    return {k: v for k, v in obj.items() if not empty(v)}


def snapshot(basics, sections, entries):
    b = prune({
        "name": basics["name"], "title": basics["title"], "email": basics["email"],
        "phone": basics["phone"], "location": basics["location_json"],
        "links": basics["links_json"],
        "summary_variants": [prune(v) for v in basics["summary_variants_json"]],
        "custom": basics["custom_json"],
    })
    out = []
    for s in sorted((s for s in sections if s["deleted_at"] is None),
                    key=lambda s: (s["sort_order"], s["id"])):
        live = [e for e in entries if e["section_id"] == s["id"] and e["deleted_at"] is None]
        out.append({
            "id": s["id"], "slug": s["slug"], "title": s["title"],
            "entry_type": s["entry_type"], "sort_order": s["sort_order"],
            "is_hidden": bool(s["is_hidden"]), "is_custom": bool(s["is_custom"]),
            "entries": [{
                "id": e["id"], "data": prune(e["data_json"]),
                "display_style": e["display_style"], "is_featured": bool(e["is_featured"]),
                "sort_order": e["sort_order"],
            } for e in sorted(live, key=lambda e: (e["sort_order"], e["id"]))],
        })
    return {"snapshot_schema_version": 1, "basics": b, "sections": out}


def canon(obj):
    return json.dumps(obj, sort_keys=True, separators=(",", ":"), ensure_ascii=False).encode("utf-8")


def sha(b):
    return hashlib.sha256(b).hexdigest()


def main():
    snap = snapshot(basics_row, section_rows, entry_rows)
    b = canon(snap)
    print("== Example A: full snapshot ==")
    print("pretty:")
    print(json.dumps(snap, sort_keys=True, indent=2, ensure_ascii=False))
    print("canonical:")
    print(b.decode())
    print("bytes:", len(b), "sha256:", sha(b))
    assert E_GONE not in b.decode(), "soft-deleted entry leaked"
    print("soft-deleted entry absent:", E_GONE not in b.decode())

    # Example B: two equivalent texts with reordered keys and different whitespace.
    if len(sys.argv) == 3:
        texts = [open(p, encoding="utf-8").read() for p in sys.argv[1:]]
    else:
        texts = []
    if texts:
        print("== Example B: reordered keys ==")
        outs = [canon(json.loads(t)) for t in texts]
        for i, o in enumerate(outs):
            print(f"input {i+1} canonical:", o.decode(), "sha256:", sha(o))
        print("equal bytes:", outs[0] == outs[1])

    # Example C: reordering highlights is a real change.
    moved = copy.deepcopy(entry_rows)
    moved[1]["data_json"]["highlights"].reverse()
    c = canon(snapshot(basics_row, section_rows, moved))
    print("== Example C: highlights reordered ==")
    print("sha256:", sha(c), "differs:", sha(c) != sha(b))

    # Example D: equal state read in a different row order gives the same bytes.
    d = canon(snapshot(basics_row, list(reversed(section_rows)), list(reversed(entry_rows))))
    print("== Example D: rows read in another order ==")
    print("equal bytes:", d == b)


main()
