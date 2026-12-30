# CHIT-123 proof

### Run 2026-12-30 (run2, current)
- Revision: 354e772171629845489158b5b2fbf43bdd733ddb (clean)
- Image built from that tree: sha256:8eee83f3a40c5369b06e6e91c8f304fed4250b3f813849475ce4f01f411cc89b (run2/revision.txt)
- Environment: local Docker (Linux, real sandbox-exec and Typst), 127.0.0.1:18123, seeded fictional data
- Execution: docker build; sh run.sh; python -I proof.py run2; go test -v -run Preview ./internal/app ./internal/transport/http
- Artifacts: run2/ (proof.log, response captures, preview-page-1.svg, export.pdf, preview-tests.log)
- The earlier run/ (pre-commit tree) is superseded.
- preview-tests.log was rerun at 3beeaf64fd186221cc6c14992382c9314e2e95f5; that commit changes only backend/internal/app/preview_test.go, so the live results still apply.

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| AC1 | Preview a new draft | 200 {pages,page_count,theme,template}, no-store | 200, 1 page, resume-classic v1, a4 override applied | run2/proof.log, preview-new.txt | pass |
| AC1 | No SQLite writes by the preview (session not due for renewal) | every row of every table identical after 4 previews | identical (content hashes via `chitragupta backup`) | run2/proof.log | pass |
| AC1 | Save and export parity, new draft | export page count equals preview | 1 = 1 | run2/proof.log, export.pdf | pass |
| AC1 | Saved-revision base, including NULL theme_overrides: identical template inputs to a copy save and export | same source, data.json, theme.json | TestPreviewResumeOfASavedRevision, all six cases | run2/preview-tests.log (test, fake renderer) | pass |
| AC1 | Slot held through the write, 30 s deadline | 503 while two responses are stalled; deadline 30 s | TestPreviewRouteHoldsItsSlotWhileWriting | run2/preview-tests.log (test, stalled writer) | pass |
| AC2 | document_id alone / template_version alone / jd_text / unknown font | 400 invalid_input on the field | as expected | run2/proof.log | pass |
| AC3 | stale source / superseded draft_id / concurrent drafts | 409 / 409 draft_id / 503 busy with Retry-After | as expected; next preview 200 | run2/proof.log | pass |
| AC4 | anonymous / cross-origin / member mismatch / admin / password-gated | 401 / 403 / 409 member / 403 / 403 | as expected | run2/proof.log | pass |

Note: the shared session guard may renew sessions.expires_at on any session route (rest-routes.md section 1); this is not a preview write and was not exercised.

Verdict: Verified.
