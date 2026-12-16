from pathlib import Path
import os, re, subprocess
release = Path(".github/workflows/release.yml").read_text()
ci = Path(".github/workflows/ci.yml").read_text()
assert release.count("GHCR_TOKEN: $" + "{{ secrets.GITHUB_TOKEN }}") == 3
assert all("secrets." not in b for b in re.findall(r"^        run:.*(?:\n          .*?)*", release, re.M))
assert "docker login" not in ci and "packages: write" not in ci
blocks = re.findall(r"        run: \|\n((?:          .*\n)+)", release)
blocks = [b for b in blocks if "docker login" in b]
assert len(blocks) == 3
assert release.index("Check the GHCR package is public") < release.index("Tag the multi-arch manifest")
for job in ("build-amd64", "build-arm64"):
    section = re.split(r"\n  [a-z0-9-]+:\n", release.split("  " + job + ":\n")[1])[0]
    assert section.index("docker login") < section.index("- name: Smoke test")
    if job == "build-amd64":
        assert section.index("docker login") < section.index("uses: pnpm/action-setup")
preamble = r'''
export GHCR_TOKEN='sentinel $literal "quoted"'
export GITHUB_ACTOR=fixture REGISTRY=ghcr.io IMAGE_LOWER=ghcr.io/fixture/app VERSION=v1.2.3
export GITHUB_OUTPUT=/dev/null GITHUB_STEP_SUMMARY=/dev/null
docker() {
  case "$*" in
    "login ghcr.io --username fixture --password-stdin")
      printf '%s\n' login >&2
      IFS= read -r token
      [[ "$token" == 'sentinel $literal "quoted"' ]] || return 11
      [[ "$FAIL" != login ]] || return 12
      ;;
    "logout ghcr.io")
      printf '%s\n' logout >&2
      [[ "$FAIL" != logout ]] || return 13
      ;;
    "buildx build "*|"pull "*|"buildx imagetools create "*|"buildx imagetools inspect "*)
      [[ ! -v GHCR_TOKEN ]] || return 14
      case "$*" in
        "buildx build "*) phase=build ;;
        "pull "*) phase=pull ;;
        "buildx imagetools create "*) phase=create ;;
        *) phase=inspect
           printf '%s\n' linux/amd64
           printf '%020000d\n' 0
           if [[ "$FAIL" != missing ]]; then printf '%s\n' linux/arm64; fi ;;
      esac
      printf '%s\n' "$phase" >&2
      [[ "$FAIL" != "$phase" ]] || return 15
      ;;
    *) return 16 ;;
  esac
}
jq() { if [[ "$FAIL" == digest ]]; then printf '%s\n' null; else printf '%s\n' sha256:fixture; fi; }
'''
for i, block in enumerate(blocks):
    body = "\n".join(line[10:] for line in block.splitlines())
    body = re.sub(r"\$\{\{[^}]+\}\}", "fixture", body)
    phases = ["build", "digest", "pull"] if i < 2 else ["create", "inspect", "missing"]
    for fail in ["", "login", *phases, "logout"]:
        result = subprocess.run([r"C:\Program Files\Git\bin\bash.exe", "--noprofile", "--norc", "-eo", "pipefail"], input=preamble + "\nFAIL=" + fail + "\n" + body + "\n", text=True, capture_output=True)
        markers = [line for line in result.stderr.splitlines() if line in {"login","logout","build","pull","create","inspect"}]
        assert markers[0] == "login" and markers[-1] == "logout", (i, fail, result.stderr)
        assert (result.returncode == 0) == (fail == ""), (i, fail, result.returncode, result.stderr)
        assert "sentinel" not in result.stdout + result.stderr
        if fail == "login": assert markers == ["login", "logout"]
        if fail == "digest": assert "pull" not in markers
        if not fail: assert markers == (["login", "build", "pull", "logout"] if i < 2 else ["login","create", *["inspect"]*4,"logout"])
        print(f"PASS {['amd64 digest','arm64 digest','manifest'][i]}: {fail or 'successful'} path")
print("PASS release token isolation and unauthenticated CI")
