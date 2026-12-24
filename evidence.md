# CHIT-78 evidence
Revision 8c08aeb30b3631c7a315c342f8e91ae81a51a449 (clean). Local Windows, throwaway server over plain HTTP, fictional data, Playwright.
Live run: Playwright MCP against http://chitragupta.test:8097. Mobile = 390x844.

| Criterion | Expected | Observed | Status |
|---|---|---|---|
| Groups with keywords | name heading, level, keyword list | h3 per group, list "<name> keywords"; markup-like keyword shown as text | pass |
| Featured first and labelled | featured listed first with visible text | Databases, Cloud platforms (Featured), then Languages, Tools | pass |
| No empty label or list | nothing for missing level/keywords | Cloud platforms and Tools show no level and no list | pass |
| Mobile edit and delete, 44px | works, targets >= 44px | Edit 76x44, Delete 93x44; edit saved (v2, still Featured), delete removed the group; scrollWidth 375 <= 390 | pass |
