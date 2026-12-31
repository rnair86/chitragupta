# CHIT-127 verification

Revision 3fd9bcd82dc029687c4392963b38b936124362d2 (clean). Windows 11, local server built from this branch at http://chitragupta.test:8090 (plain HTTP), fictional data only.

| Criterion | Scenario | Expected | Observed | Status |
|---|---|---|---|---|
| AC1 | Change paper, margin, body and heading font, size, text and accent color | Preview re-renders after each | Preview image changed after each | pass |
| AC1 | Change company grouping | Preview re-renders with the new theme | Preview request carried company_grouping true; this profile has no company entries, so pages look the same | pass (request only) |
| AC1 | Save, then read the revision back | Overrides persisted on the new revision | GET returned exactly the chosen overrides; values shown again after reload | pass |
| AC2 | Reset one control, save | Template default restored, key removed | Accent reverted; saved overrides had no accent | pass |
| AC2 | Reset All, save | Request sends {} | Request body theme_overrides {}; stored {} | pass |
| AC3 | Saved font missing from GET /fonts (response filtered in the browser) | Flagged, draft kept, another pickable | Panel opened with "Lato (unavailable)"; typed title kept; flag cleared on picking Inter | pass |
| Edge | Out-of-range margin, non-color text | Clamped; flagged and not applied | 99 became 40; error shown, cleared by Reset | pass |
| Edge | Phone width 390px | 44px targets, no sideways scroll | All panel targets at least 44x44 | pass |

Verdict: Verified. Real iOS Safari not tested.
