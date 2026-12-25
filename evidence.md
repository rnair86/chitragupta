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
