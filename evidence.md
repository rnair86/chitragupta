# CHIT-89 evidence

### Run 2026-12-24T02:26Z
- Revision: `fded27dad6407fd724bad405daf96c7d8e2b4265` (clean)
- Environment: local, Windows 11; built SPA embedded in the Go server over plain HTTP at a non-localhost hostname; fresh database with the fictional seed profile
- Execution: Playwright-driven Chromium at 390x844, then 1280x900; `pnpm test:e2e e2e/sections.spec.ts --workers=2`
