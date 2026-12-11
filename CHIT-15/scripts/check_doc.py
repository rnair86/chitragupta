"""Check the examples in profile-snapshot.v1.md against the bytes and hashes it prints."""
import hashlib
import json
import re
import sys

doc = open(sys.argv[1], encoding="utf-8").read()
blocks = re.findall(r"```(json|text)\n(.*?)\n```", doc, re.S)
jsons = [b for k, b in blocks if k == "json"]
texts = [b for k, b in blocks if k == "text"]
# Order in the doc: 5.1 pretty, 5.2 input A, 5.2 input B (JSON); 5.1 bytes, 5.1 hash, 5.2 bytes, 5.2 hash, 5.3 hash (text).
pretty, a, b = jsons[-3:]
line51, hash51, line52, hash52, hash53 = texts


def canon(t):
    return json.dumps(json.loads(t), sort_keys=True, separators=(",", ":"), ensure_ascii=False).encode()


def h(x):
    return x.split("= ")[1].strip()


c51 = canon(pretty)
print("5.1 pretty -> printed bytes:", c51 == line51.encode())
print("5.1 printed bytes are canonical:", canon(line51) == line51.encode())
print("5.1 byte count:", len(line51.encode()))
print("5.1 hash matches:", hashlib.sha256(line51.encode()).hexdigest() == h(hash51))
print("5.1 soft-deleted id absent:", "000000000202" not in line51)
ca, cb = canon(a), canon(b)
print("5.2 A == B:", ca == cb)
print("5.2 A == printed bytes:", ca == line52.encode())
print("5.2 hash matches:", hashlib.sha256(line52.encode()).hexdigest() == h(hash52))
print("5.2 entry equals entry in 5.1:", json.loads(line52) == json.loads(line51)["sections"][0]["entries"][0])
snap = json.loads(line51)
hl = snap["sections"][0]["entries"][0]["data"]["highlights"]
hl.reverse()
c53 = canon(json.dumps(snap))
print("5.3 hash matches:", hashlib.sha256(c53).hexdigest() == h(hash53))
