# CHIT-98 verification evidence

## Verification Context

### Run 2026-12-25T02:50:00Z
- Revision: `f6ad3b2f698af55042aedfc667214ecee9dc1ed4` (clean)
- Environment: local, Windows 11, Node 26.8.2, Vite dev server on 127.0.0.1; no real backend (Phase 10 routes do not exist yet). Fictional fixture data only.
- Execution: `pnpm check`, `pnpm lint`, `pnpm test --coverage`, `pnpm build`, `vitest run src/lib/editor`; the modules imported in a browser through the dev server by `browser-flows.js`.
- Artifacts: `gate.log`, `editor-tests.log`, `browser-flows.js`, `browser-flows.json`
- `e2e-summary-at-56e7ee1.log` is from the previous revision. The later commit changes only the contract and the unbundled `lib/editor` modules; CI reruns the suite on the PR head.

## Evidence

| Criterion | Scenario | Expected | Observed | Status |
|---|---|---|---|---|
| AC1 | Reorder entries, no refresh or edit | `refresh*` false, no `expected_*` | Body equals `reorder-only.request.json` | pass |
| AC2 | Profile text changed under an override | Change reported | `position` reported | pass |
| AC2 | Only entry versions bumped | No text change reported | Nothing reported for an entry holding every live highlight | pass |
| AC2 (SP1 decision) | Version unchanged, then moved, with a highlight left off | Nothing, then listed as not in this resume | `[]`, then `...302` | pass |
| AC3 | Clear or edit an override on a deleted entry | Clear refused, edit allowed | Same state returned; edit applied | pass |
| AC4 | Stale save with changed `jd_text` | Omitted and reported unsaved | No `jd_text`, `unsavedJdText: true` | pass |
| Regression | Existing end-to-end suite (at 56e7ee1) | Passes | 256 passed, 1 skipped, 3 failed: `download.spec.ts` on both browsers (known local Windows failure) and `history.spec.ts:1111` once (6/6 on rerun) | pass with noted local failures |

Not covered: UI, rendering, accessibility, mobile (there is no UI), the production bundle (the app does not import these modules yet), and a real server.
