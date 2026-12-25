#!/bin/sh
set -e
P="<proof-dir>"
REPO="<repo-root>"
export DATA_DIR="$P/data/$$" APP_BASE_URL=http://127.0.0.1:8097 LISTEN_ADDR=127.0.0.1:8097
export ADMIN_USERNAME=proof-admin ADMIN_PASSWORD="proof-throwaway-$$-password"
mkdir -p "$DATA_DIR"
"$P/scripts/chitragupta.exe" > "$P/${RUN:-run1}/server.log" 2>&1 &
SERVER=$!
trap 'kill $SERVER 2>/dev/null' EXIT
for i in $(seq 1 60); do curl -sf http://127.0.0.1:8097/ready >/dev/null 2>&1 && break; sleep 0.5; done
PW=$("$P/scripts/chitragupta.exe" seed)
cd "$P/scripts"
python -I proof.py "$APP_BASE_URL" "$DATA_DIR" "$REPO/docs/contracts/fixtures" "$PW" | tee "$P/${RUN:-run1}/proof.log"
