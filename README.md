# CHIT-17 proof: save profile basics with revision history

Branch under test: `feat/CHIT-17-profile-basics-revisions`. Server run locally on 127.0.0.1 with a fresh data directory and the fictional member `jordan`.

- `put-profile-basics.log`: REST calls and responses (first save, identical save, stale save, validation, admin) plus a read-only count of revision rows.
- `server-requests.log`: the server's request log lines for those calls. No profile text is logged.
- `proof.sh`: the script that produced the log (passwords redacted).
- `screenshots/`: the Basics editor in each state, from the final code (Chromium, 1280px and 390px).
