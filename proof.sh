#!/usr/bin/env bash
set -u
B=http://127.0.0.1:8091/api/v1; O="Origin: http://127.0.0.1:8091"; J="Content-Type: application/json"
A=$(mktemp); M=$(mktemp)
call() { # jar method path body label
  echo "### $5"; echo "> $2 $3"; [ -n "$4" ] && echo "> $4"
  out=$(curl -s -b "$1" -c "$1" -H "$O" -H "$J" -X "$2" "$B$3" ${4:+-d "$4"} -w '\n< HTTP %{http_code}')
  echo "$out" | sed -E 's/"temporary_password":"[^"]+"/"temporary_password":"[REDACTED]"/'; echo
}
curl -s -c $A -H "$O" -H "$J" -d '{"username":"proofadmin","password":"[REDACTED]"}' $B/auth/login >/dev/null
TMP=$(curl -s -b $A -H "$O" -H "$J" -d '{"username":"jordan"}' $B/admin/users | sed -E 's/.*"temporary_password":"([^"]+)".*/\1/')
curl -s -c $M -H "$O" -H "$J" -d "{\"username\":\"jordan\",\"password\":\"$TMP\"}" $B/auth/login >/dev/null
curl -s -b $M -c $M -H "$O" -H "$J" -d "{\"current_password\":\"$TMP\",\"new_password\":\"[REDACTED]\"}" $B/auth/change-password >/dev/null
BODY='"name":"Jordan Example","title":"Data Engineer","email":"jordan@example.com","phone":"","location":{"city":"Springfield","countryCode":"us"},"links":[{"label":"Portfolio","url":"https://example.com/jordan"}],"summary_variants":[{"name":"Default","headline":"Builds pipelines","summary":"First.\n\nSecond."}],"custom":{"seeking":"Senior roles","monogram":"JE"}'
call $M PUT /profile/basics "{\"expected_version\":0,$BODY}" "AC1: first save -> 200, version 1"
VID=$(curl -s -b $M $B/profile | python -c 'import json,sys; print(json.load(sys.stdin)["basics"]["summary_variants"][0]["id"])')
BODY2=${BODY/\"name\":\"Default\"/\"id\":\"$VID\",\"name\":\"Default\"}
call $M PUT /profile/basics "{\"expected_version\":1,$BODY2}" "AC2: identical save -> 200, still version 1"
call $M PUT /profile/basics "{\"expected_version\":0,$BODY2}" "AC3: stale expected_version -> 409 conflict"
call $M GET /profile "" "Reload: basics unchanged by the stale save"
call $M PUT /profile/basics "{\"expected_version\":1,\"name\":\"Jordan\",\"title\":\"\",\"email\":\"\",\"phone\":\"\",\"location\":{},\"links\":[{\"label\":\"Files\",\"url\":\"ftp://x.example\"}],\"summary_variants\":[],\"custom\":{}}" "Validation: field + index envelope -> 400"
call $A PUT /profile/basics "{\"expected_version\":0,$BODY}" "Admin -> 403"
rm -f $A $M
