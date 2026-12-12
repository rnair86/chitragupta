#!/usr/bin/env bash
# Drives the CHIT-18 entry routes as a member would. Cookies stay in jar files and are never printed.
B=http://chitragupta.test:8091/api/v1
call() { # label method path jar [body]
  echo "### $1"
  echo "> $2 $3"
  [ -n "$5" ] && echo "> $5"
  if [ -n "$5" ]; then
    curl -s -b "$4" -X "$2" -H 'Content-Type: application/json' -d "$5" -w '\n< HTTP %{http_code}\n' "$B$3"
  else
    curl -s -b "$4" -X "$2" -w '\n< HTTP %{http_code}\n' "$B$3"
  fi
  echo
}
profile_entry() { curl -s -b m.jar $B/profile | python -c "import sys,json;p=json.load(sys.stdin);e=[e for s in p['sections'] if s['slug']=='projects' for e in s['entries']];print(json.dumps(e[0] if e else None))"; }
SEC=$(curl -s -b m.jar $B/profile | python -c "import sys,json;print([s['id'] for s in json.load(sys.stdin)['sections'] if s['slug']=='projects'][0])")

echo "## AC1 create, then edit highlights"
call "create project entry" POST /profile/sections/$SEC/entries m.jar '{"data":{"name":"Fictional Telemetry Kit","status":"active","startDate":"2024-01","highlights":[{"text":"Shipped a sensor dashboard."},{"text":"Wrote the install guide."}]}}'
E=$(profile_entry); ID=$(echo "$E" | python -c "import sys,json;print(json.load(sys.stdin)['id'])")
H1=$(echo "$E" | python -c "import sys,json;print(json.load(sys.stdin)['data']['highlights'][0]['id'])")
H2=$(echo "$E" | python -c "import sys,json;print(json.load(sys.stdin)['data']['highlights'][1]['id'])")
call "edit: reorder, change text, add one (v1)" PUT /profile/entries/$ID m.jar "{\"expected_version\":1,\"data\":{\"name\":\"Fictional Telemetry Kit\",\"status\":\"active\",\"startDate\":\"2024-01\",\"highlights\":[{\"id\":\"$H2\",\"text\":\"Wrote the install guide.\"},{\"id\":\"$H1\",\"text\":\"Shipped a sensor dashboard used by 3 teams.\"},{\"text\":\"Added CSV export.\"}]}}"
call "empty values in any shape are absent (identical data keeps v2)" PUT /profile/entries/$ID m.jar "{\"expected_version\":2,\"data\":{\"name\":\"Fictional Telemetry Kit\",\"status\":\"active\",\"startDate\":\"2024-01\",\"description\":[],\"url\":\"  \",\"keywords\":\"\",\"endDate\":null,\"highlights\":[{\"id\":\"$H2\",\"text\":\"Wrote the install guide.\"},{\"id\":\"$H1\",\"text\":\"Shipped a sensor dashboard used by 3 teams.\"},{\"id\":\"$(curl -s -b m.jar $B/profile | python -c "import sys,json;p=json.load(sys.stdin);print([e for s in p['sections'] if s['slug']=='projects' for e in s['entries']][0]['data']['highlights'][2]['id'])")\",\"text\":\"Added CSV export.\"}]}}"
echo "### reload: highlight IDs before were $H1 $H2"
profile_entry | python -m json.tool; echo

echo "## AC2 rejections commit nothing"
call "stale version (expected 1, live 2)" PUT /profile/entries/$ID m.jar '{"expected_version":1,"data":{"name":"Stale Write"}}'
call "unknown key" PUT /profile/entries/$ID m.jar '{"expected_version":2,"data":{"name":"X","salary":"1"}}'
call "invalid date" PUT /profile/entries/$ID m.jar '{"expected_version":2,"data":{"name":"X","startDate":"2024-02-30"}}'
call "invalid enum" PUT /profile/entries/$ID m.jar '{"expected_version":2,"data":{"name":"X","status":"paused"}}'
call "another user's entry (riley edits jordan's)" PUT /profile/entries/$ID r.jar '{"expected_version":2,"data":{"name":"Hijacked"}}'
call "another user's entry (riley deletes jordan's)" DELETE "/profile/entries/$ID?expected_version=2" r.jar
echo "### entry after all rejections (still v2, unchanged)"
profile_entry | python -c "import sys,json;e=json.load(sys.stdin);print('version',e['version'],'name',e['data']['name'])"; echo

echo "## AC3 soft-delete keeps revisions"
call "stale delete" DELETE "/profile/entries/$ID?expected_version=1" m.jar
call "delete" DELETE "/profile/entries/$ID?expected_version=2" m.jar
echo "### reload: projects entry after delete"; profile_entry; echo
call "second delete" DELETE "/profile/entries/$ID?expected_version=3" m.jar
echo "ENTRY_ID=$ID"
