# CHIT-28 proof, commit 3a8c327

- `image-sandbox.log`: the shipped binary's `sandbox-exec` with real Typst 0.15.1 in the built image (linux/amd64).
- `image-proof.sh`: the script that produced it.
- `linux-amd64-tests.log`: `CHITRAGUPTA_REQUIRE_TYPST=1 go test -race -count=1 -v` for the adapter, sandbox and template packages.
