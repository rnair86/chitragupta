# CHIT-18 proof: add, edit, and remove profile entries

Collected against a local build of commit `290b6e5` (branch `feat/CHIT-18-profile-entries`) on a throwaway data directory with fictional members `jordan` and `riley`. No real personal data. Cookies stayed in jar files and are not included.

| File | What it shows |
|---|---|
| `entry-routes-api.log` | Requests and responses for create, highlight edit (reorder, text change, add), empty values, the 409 / 400 / 404 rejections, and soft delete. Made by `proof.sh`. |
| `entry-revisions-after-delete.log` | Read-only SQLite query after the delete: the entry row is soft-deleted and the earlier revisions still hold it with its highlights. |
| `backend-entry-tests.log` | Verbose results of the entry-related Go tests (domain, sqlite, app, http). |
| `backend-full-suite.log` | `go test ./...` and `go vet ./...` |
| `frontend-gate.log` | `pnpm check`, `pnpm lint`, `pnpm test` |
| `frontend-e2e.log` | `pnpm test:e2e --workers=2`: 62 passed (Chromium and WebKit) at `e2395de` |
| `screenshots/` | Entry list (desktop, mobile), editor, validation, 409 conflict (light, dark, mobile), and delete dialog, recaptured at `e2395de` after the UI polish and its review fixes. |
