# CHIT-105 verification evidence

## Verification context

### Run 2026-12-25T17:43Z
- Revision: `eb36a7b58e5908d55fc5a765b65edbc2aa3d4824` (clean)
- Environment: local throwaway instance built from that revision, plain HTTP at the test hostname `chitragupta.test`, empty data directory, fictional members and data only
- Execution: Playwright MCP, Chromium, 390x844 (desktop list at 1280x800). One scripted pass over all rows below; the CR2 scenario was run a second time to retake its screenshot
- Console: only the expected 401 from the signed-out session check, and one `ERR_FAILED` from the reply the CR1 step drops on purpose
- Artifacts: `run1/*.png`

## Results

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| AC1 | Create a resume | 201, the new resume opens | POST /api/v1/documents 201, detail page shown | run1/ac1-created.png | pass |
| AC2 | New Resume with an empty profile | Guidance and a Profile link, no editor | No editor; Open Profile links to /profile | run1/ac2-empty-profile.png | pass |
| AC3 | Copy a resume | New document, source unchanged, same sections | Copy 201; source response identical before and after; sections equal | run1/ac3-copy-form.png, run1/ac3-copied.png | pass |
| AC4 | Save without a title | Error shown, input kept, nothing sent | "Title is required.", company kept, 0 POSTs | run1/ac4-title-required.png | pass |
| SE1 | Hover New Resume | No API request | 0 requests | browser request log | pass |
| CR1 | Reply lost, Cancel, reopen, Save | Earlier save resumed, one document | Warning shown with the typed title; 1 document | run1/cr1-resumed.png | pass |
| CR2 | Type and press Save while the new resume is loading | Editor inert, one document, title unchanged | `inert` set, title unchanged, 1 document | run1/cr2-inert.png (layout only; `inert` read from the DOM) | pass |
| Layout | Documents list on desktop | New Resume visible, resumes listed | As expected | run1/list-desktop.png | pass |

Verdict: Verified. Passed 8, failed 0, not run 0.

## CR3 follow-up

### Run 2026-12-25T18:25Z
- Revision: `515fb3051ca3458dbcd22059f9e7aebd666b811c` (clean; `1a29435` cherry-picked onto `main` at `ba356e7`, same tree)
- Environment: local throwaway instance over plain HTTP at `chitragupta.test`, fictional data only
- Execution: Playwright MCP, Chromium, 390x844 and 1280x800, with the create request dropped or answered by a mocked 503 or member-mismatch 409. The instance binary was built from `1a29435` (identical tree)
- Before the fix: `run2/cr3-red-before-fix.log` (Discard missing on the first lost reply and again on the retry)

| Criterion | Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|---|
| CR3 | Resumed save is lost again | Discard still offered | Offered | run2/cr3-lost-again.png | pass |
| CR3 | Resumed save gets a 503 | Discard still offered | Offered | run2/cr3-server-error.png | pass |
| CR3 | Resumed save gets a member mismatch | Reload and Discard offered | Both, 44px high, no horizontal overflow | run2/cr3-member-mobile.png, run2/cr3-member-desktop.png | pass |
| CR3 | Discard, then reopen New Resume | Blank form, no notice | Blank title, 0 notices | browser script result | pass |
| Regression | Full Playwright suite | Only the known Windows-only failures | 291 passed, 1 skipped, 2 failed (`download.spec.ts`) | run2/e2e-full.log | pass |

Verdict: Verified. Passed 5, failed 0, not run 0.
