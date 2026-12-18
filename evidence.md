# CHIT-64 verification

- Branch: rnair86/CHIT-64-local-pdf-export
- Fetched origin/main: e3975ae6830230d3b8795d4f977d5d563ae01045
- Verified local commit: 70322a2aef7573097504853d3a51a0d7a82a742d (clean). Tested patch SHA-256 B688DA0FA5DD381A4965F1CEF041D788CCA859726DED6783BEE7493CA3E4DE7D matches the committed diff.
- Native Windows, Go 1.27.4, Node 26.8.2 and pinned pnpm 12.27.0, plain HTTP on the documented loopback test hostname, freshly seeded synthetic data, Typst 0.15.1 and 25 pinned font files. E2E_IMAGE and BUNDLED_FONTS_DIR were unset for the after-fix runs.
- Focused run began at 21:12 UTC and the full run at 21:13 UTC on 2026-12-18. See [diagnosis](diagnosis.md) for the before-fix runs and green image CI.
- Verdict: Verified locally. Eight pass rows, zero fail rows. The results below are from the local run. GitHub CI is tracked on the pull request.

| Scenario | Expected | Observed | Evidence | Status |
|---|---|---|---|---|
| Download PDF, Chromium | Export the displayed revision, navigate to a signed URL and serve the same inline PDF on repeat export | Existing assertions passed | [focused](focused.log), [full](full.log) | pass |
| Download PDF, WebKit | Same behavior and assertions | Existing assertions passed | [focused](focused.log), [full](full.log) | pass |
| Other download cases | All existing cases pass in both browsers | 14 additional cases passed, for 16 focused passes | [focused](focused.log) | pass |
| Full e2e | Existing Chromium and WebKit suite passes | 133 passed, with the pre-existing WebKit skip for the shared seeded-account two-tab profile test | [full](full.log) | pass |
| Frontend checks | Type checks, lint, unit tests pass | Zero diagnostics, lint clean, 103 unit tests passed | [check](frontend-check.log), [lint](frontend-lint.log), [unit](frontend-unit.log) | pass |
| Backend race and vet | Pass with real Typst rendering enabled | go test -race ./... with CHITRAGUPTA_REQUIRE_TYPST=1 and go vet ./... exited 0 | [race](backend-race.log), [vet](backend-vet.log) | pass |
| Built-SPA CSP | CSP test passes with real built index required | CHITRAGUPTA_REQUIRE_WEB_DIST=1 go test ./internal/transport/http -run TestCSP -count=1 exited 0 after building the SPA | [build](built-spa.log), [CSP](built-spa-csp.log) | pass |
| Local review | No required findings on the tested commit | Low, two story points, single-pass reviewer mode. Both axes approved, floor guard clean | [review](review.md), [floor guard](floor-guard.log) | pass |

Commands from frontend: pnpm test:e2e e2e/download.spec.ts --workers=2 and pnpm test:e2e --workers=2. Baseline failure reproduced with the first command at the fetched base. The existing download spec and assertions are identical to the base.
