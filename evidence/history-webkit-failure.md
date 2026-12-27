# Instructions

- Following Playwright test failed.
- Explain why, be concise, respect Playwright best practices.
- Provide a snippet of code with the fix, if possible.

# Test info

- Name: history.spec.ts >> reopening revalidates, hides held rows meanwhile, and shows a save from another tab
- Location: e2e\history.spec.ts:334:1

# Error details

```
Error: expect(received).toEqual(expected) // deep equality

- Expected  - 1
+ Received  + 3

- Array []
+ Array [
+   "error: Failed to load resource: Could not connect to server",
+ ]
```

# Page snapshot

```yaml
- generic [ref=f2e3]:
  - banner [ref=f2e4]:
    - generic [ref=f2e5]:
      - link "Chitragupta" [ref=f2e6]:
        - /url: ""
      - navigation "Primary" [ref=f2e9]:
        - link "Profile" [ref=f2e10]:
          - /url: ""
        - link "Documents" [ref=f2e11]:
          - /url: /documents
        - link "API Tokens" [ref=f2e12]:
          - /url: /tokens
      - generic [ref=f2e13]:
        - 'button "Color theme: System" [ref=f2e15] [cursor=pointer]'
        - button "hwebmy63tki34ihx" [ref=f2e20] [cursor=pointer]
  - main [ref=f2e24]:
    - generic [ref=f2e25]:
      - heading "Master Profile" [level=1] [ref=f2e26]
      - button "History" [ref=f2e27] [cursor=pointer]
      - dialog "Profile history" [ref=f2e28]:
        - generic [ref=f2e29]:
          - heading "Profile history" [level=2] [ref=f2e30]
          - button "Close" [active] [ref=f2e31] [cursor=pointer]
        - alert [ref=f2e33]:
          - generic [ref=f2e36]:
            - paragraph [ref=f2e37]: Account not confirmed
            - paragraph [ref=f2e38]: The active account could not be confirmed. Reload and try again.
          - button "Reload" [ref=f2e39] [cursor=pointer]
    - generic [ref=f2e40]:
      - complementary [ref=f2e41]:
        - navigation "Profile sections" [ref=f2e42]:
          - link "Basics" [ref=f2e43]:
            - /url: "#basics"
          - link "Work 0" [ref=f2e45]:
            - /url: "#section-work"
            - generic [ref=f2e46]: Work
            - generic [ref=f2e47]: "0"
          - link "Education 0" [ref=f2e48]:
            - /url: "#section-education"
            - generic [ref=f2e49]: Education
            - generic [ref=f2e50]: "0"
          - link "Projects 0" [ref=f2e51]:
            - /url: "#section-projects"
            - generic [ref=f2e52]: Projects
            - generic [ref=f2e53]: "0"
          - link "Skills 0" [ref=f2e54]:
            - /url: "#section-skills"
            - generic [ref=f2e55]: Skills
            - generic [ref=f2e56]: "0"
          - link "Certificates 0" [ref=f2e57]:
            - /url: "#section-certificates"
            - generic [ref=f2e58]: Certificates
            - generic [ref=f2e59]: "0"
          - link "Awards 0" [ref=f2e60]:
            - /url: "#section-awards"
            - generic [ref=f2e61]: Awards
            - generic [ref=f2e62]: "0"
          - link "Publications 0" [ref=f2e63]:
            - /url: "#section-publications"
            - generic [ref=f2e64]: Publications
            - generic [ref=f2e65]: "0"
          - link "Volunteer 0" [ref=f2e66]:
            - /url: "#section-volunteer"
            - generic [ref=f2e67]: Volunteer
            - generic [ref=f2e68]: "0"
          - link "Languages 0" [ref=f2e69]:
            - /url: "#section-languages"
            - generic [ref=f2e70]: Languages
            - generic [ref=f2e71]: "0"
          - link "Interests 0" [ref=f2e72]:
            - /url: "#section-interests"
            - generic [ref=f2e73]: Interests
            - generic [ref=f2e74]: "0"
      - generic [ref=f2e75]:
        - region "Basics" [ref=f2e76]:
          - generic [ref=f2e77]:
            - heading "Basics" [level=2] [ref=f2e78]
            - generic [ref=f2e79]:
              - generic [ref=f2e80]: v3
              - button "Edit Basics" [ref=f2e81] [cursor=pointer]
          - status
          - generic [ref=f2e82]:
            - term [ref=f2e83]: Name
            - definition [ref=f2e84]: Name 3
        - status [ref=f2e85]
        - region "Work" [ref=f2e86]:
          - generic [ref=f2e87]:
            - generic [ref=f2e88]:
              - heading "Work" [level=2] [ref=f2e89]
              - paragraph [ref=f2e90]: 0 entries
            - button "Add Work entry" [ref=f2e91] [cursor=pointer]: Add Entry
            - button "Actions for section Work" [ref=f2e94] [cursor=pointer]
          - status
          - paragraph [ref=f2e99]: No entries in Work yet. Use Add Entry to record one.
        - region "Education" [ref=f2e100]:
          - generic [ref=f2e101]:
            - generic [ref=f2e102]:
              - heading "Education" [level=2] [ref=f2e103]
              - paragraph [ref=f2e104]: 0 entries
            - button "Add Education entry" [ref=f2e105] [cursor=pointer]: Add Entry
            - button "Actions for section Education" [ref=f2e108] [cursor=pointer]
          - status
          - paragraph [ref=f2e113]: No entries in Education yet. Use Add Entry to record one.
        - region "Projects" [ref=f2e114]:
          - generic [ref=f2e115]:
            - generic [ref=f2e116]:
              - heading "Projects" [level=2] [ref=f2e117]
              - paragraph [ref=f2e118]: 0 entries
            - button "Add Projects entry" [ref=f2e119] [cursor=pointer]: Add Entry
            - button "Actions for section Projects" [ref=f2e122] [cursor=pointer]
          - status
          - paragraph [ref=f2e127]: No entries in Projects yet. Use Add Entry to record one.
        - region "Skills" [ref=f2e128]:
          - generic [ref=f2e129]:
            - generic [ref=f2e130]:
              - heading "Skills" [level=2] [ref=f2e131]
              - paragraph [ref=f2e132]: 0 entries
            - button "Add Skills entry" [ref=f2e133] [cursor=pointer]: Add Entry
            - button "Actions for section Skills" [ref=f2e136] [cursor=pointer]
          - status
          - paragraph [ref=f2e141]: No entries in Skills yet. Use Add Entry to record one.
        - region "Certificates" [ref=f2e142]:
          - generic [ref=f2e143]:
            - generic [ref=f2e144]:
              - heading "Certificates" [level=2] [ref=f2e145]
              - paragraph [ref=f2e146]: 0 entries
            - button "Add Certificates entry" [ref=f2e147] [cursor=pointer]: Add Entry
            - button "Actions for section Certificates" [ref=f2e150] [cursor=pointer]
          - status
          - paragraph [ref=f2e155]: No entries in Certificates yet. Use Add Entry to record one.
        - region "Awards" [ref=f2e156]:
          - generic [ref=f2e157]:
            - generic [ref=f2e158]:
              - heading "Awards" [level=2] [ref=f2e159]
              - paragraph [ref=f2e160]: 0 entries
            - button "Add Awards entry" [ref=f2e161] [cursor=pointer]: Add Entry
            - button "Actions for section Awards" [ref=f2e164] [cursor=pointer]
          - status
          - paragraph [ref=f2e169]: No entries in Awards yet. Use Add Entry to record one.
        - region "Publications" [ref=f2e170]:
          - generic [ref=f2e171]:
            - generic [ref=f2e172]:
              - heading "Publications" [level=2] [ref=f2e173]
              - paragraph [ref=f2e174]: 0 entries
            - button "Add Publications entry" [ref=f2e175] [cursor=pointer]: Add Entry
            - button "Actions for section Publications" [ref=f2e178] [cursor=pointer]
          - status
          - paragraph [ref=f2e183]: No entries in Publications yet. Use Add Entry to record one.
        - region "Volunteer" [ref=f2e184]:
          - generic [ref=f2e185]:
            - generic [ref=f2e186]:
              - heading "Volunteer" [level=2] [ref=f2e187]
              - paragraph [ref=f2e188]: 0 entries
            - button "Add Volunteer entry" [ref=f2e189] [cursor=pointer]: Add Entry
            - button "Actions for section Volunteer" [ref=f2e192] [cursor=pointer]
          - status
          - paragraph [ref=f2e197]: No entries in Volunteer yet. Use Add Entry to record one.
        - region "Languages" [ref=f2e198]:
          - generic [ref=f2e199]:
            - generic [ref=f2e200]:
              - heading "Languages" [level=2] [ref=f2e201]
              - paragraph [ref=f2e202]: 0 entries
            - button "Add Languages entry" [ref=f2e203] [cursor=pointer]: Add Entry
            - button "Actions for section Languages" [ref=f2e206] [cursor=pointer]
          - status
          - paragraph [ref=f2e211]: No entries in Languages yet. Use Add Entry to record one.
        - region "Interests" [ref=f2e212]:
          - generic [ref=f2e213]:
            - generic [ref=f2e214]:
              - heading "Interests" [level=2] [ref=f2e215]
              - paragraph [ref=f2e216]: 0 entries
            - button "Add Interests entry" [ref=f2e217] [cursor=pointer]: Add Entry
            - button "Actions for section Interests" [ref=f2e220] [cursor=pointer]
          - status
          - paragraph [ref=f2e225]: No entries in Interests yet. Use Add Entry to record one.
        - generic [ref=f2e226]:
          - status
          - button "Add Section" [ref=f2e227] [cursor=pointer]
```

# Test source

```ts
  41  |     naturalWidth: img.naturalWidth
  42  |   }));
  43  |   expect(new URL(src).origin).toBe(new URL(page.url()).origin);
  44  |   expect(new URL(src).pathname).toBe('/android-chrome-192x192.png');
  45  |   expect(naturalWidth).toBe(192);
  46  |   const box = await logo.boundingBox();
  47  |   expect(box).not.toBeNull();
  48  |   expect(box!.width).toBe(28);
  49  |   expect(box!.height).toBe(28);
  50  |   const response = await page.request.get(src);
  51  |   expect(response.status()).toBe(200);
  52  |   expect(response.headers()['content-type']).toContain('image/png');
  53  | }
  54  | 
  55  | export function getBaseURL(): string {
  56  |   const url = process.env.E2E_BASE_URL;
  57  |   if (!url) {
  58  |     throw new Error('E2E_BASE_URL was not set by globalSetup');
  59  |   }
  60  |   return url;
  61  | }
  62  | 
  63  | // The signed-in member, for direct API calls that the SPA client does not make.
  64  | export async function memberHeaders(page: Page): Promise<Record<string, string>> {
  65  |   const response = await page.request.get(`${getBaseURL()}/api/v1/auth/me`);
  66  |   expect(response.status()).toBe(200);
  67  |   const { id } = (await response.json()) as { id: string };
  68  |   return { 'X-Chitragupta-Member': id };
  69  | }
  70  | 
  71  | const memberExempt = new Set(['/api/v1/auth/me', '/api/v1/auth/login', '/api/v1/auth/logout']);
  72  | 
  73  | export interface BrowserGuards {
  74  |   assertClean: () => void;
  75  | }
  76  | 
  77  | export interface BrowserGuardOptions {
  78  |   allowedConsoleErrors?: RegExp[];
  79  | }
  80  | 
  81  | export async function attachBrowserGuards(
  82  |   page: Page,
  83  |   expectedOrigin: string,
  84  |   options: BrowserGuardOptions = {}
  85  | ): Promise<BrowserGuards> {
  86  |   const consoleIssues: string[] = [];
  87  |   const pageErrors: string[] = [];
  88  |   const cspViolations: string[] = [];
  89  |   const externalRequests: string[] = [];
  90  |   const requestsWithoutMember: string[] = [];
  91  |   const allowedConsoleErrors = options.allowedConsoleErrors ?? [];
  92  | 
  93  |   page.on('console', (msg) => {
  94  |     const type = msg.type();
  95  |     const text = msg.text();
  96  |     if (type === 'warning' && /content security policy|csp/i.test(text)) {
  97  |       consoleIssues.push(`${type}: ${text}`);
  98  |       return;
  99  |     }
  100 |     if (type === 'error' && !allowedConsoleErrors.some((pattern) => pattern.test(text))) {
  101 |       consoleIssues.push(`${type}: ${text}`);
  102 |     }
  103 |   });
  104 |   page.on('pageerror', (err) => {
  105 |     pageErrors.push(err.message);
  106 |   });
  107 |   page.on('request', (req) => {
  108 |     const reqURL = req.url();
  109 |     if (/^(https?|wss?):\/\//i.test(reqURL)) {
  110 |       const origin = new URL(reqURL).origin;
  111 |       if (origin !== expectedOrigin) {
  112 |         externalRequests.push(`${req.method()} ${reqURL}`);
  113 |       }
  114 |       const { pathname } = new URL(reqURL);
  115 |       if (
  116 |         pathname.startsWith('/api/v1/') &&
  117 |         !memberExempt.has(pathname) &&
  118 |         !req.headers()['x-chitragupta-member']
  119 |       ) {
  120 |         requestsWithoutMember.push(`${req.method()} ${pathname}`);
  121 |       }
  122 |     }
  123 |   });
  124 | 
  125 |   await page.exposeFunction('__recordCspViolation', (detail: string) => {
  126 |     cspViolations.push(detail);
  127 |   });
  128 |   await page.addInitScript(() => {
  129 |     window.addEventListener('securitypolicyviolation', (event) => {
  130 |       const record = (window as unknown as { __recordCspViolation?: (detail: string) => void })
  131 |         .__recordCspViolation;
  132 |       if (!record) {
  133 |         throw new Error('__recordCspViolation binding is missing');
  134 |       }
  135 |       record(`${event.effectiveDirective}: ${event.blockedURI}`);
  136 |     });
  137 |   });
  138 | 
  139 |   return {
  140 |     assertClean() {
> 141 |       expect(consoleIssues).toEqual([]);
      |                             ^ Error: expect(received).toEqual(expected) // deep equality
  142 |       expect(pageErrors).toEqual([]);
  143 |       expect(cspViolations).toEqual([]);
  144 |       expect(externalRequests).toEqual([]);
  145 |       expect(requestsWithoutMember).toEqual([]);
  146 |     }
  147 |   };
  148 | }
  149 | 
  150 | export function assertCSPHeader(header: string | undefined): void {
  151 |   expect(header).toBeDefined();
  152 |   const directives = new Map<string, string[]>();
  153 |   for (const part of header!.split(';')) {
  154 |     const tokens = part.trim().split(/\s+/).filter(Boolean);
  155 |     if (tokens.length > 0) {
  156 |       directives.set(tokens[0], tokens.slice(1));
  157 |     }
  158 |   }
  159 |   expect(directives.get('default-src')).toEqual(["'self'"]);
  160 |   expect(directives.get('base-uri')).toEqual(["'none'"]);
  161 |   expect(directives.get('frame-ancestors')).toEqual(["'none'"]);
  162 |   expect(directives.get('script-src')).not.toContain("'unsafe-inline'");
  163 |   expect(directives.get('script-src')).not.toContain("'unsafe-eval'");
  164 | }
  165 | 
  166 | export const adminUsername = process.env.ADMIN_USERNAME || 'e2eadmin';
  167 | export const adminPassword = process.env.ADMIN_PASSWORD || 'e2e-test-password-123';
  168 | 
  169 | export async function signIn(page: Page, baseURL: string, username: string, password: string) {
  170 |   await page.goto(`${baseURL}/login`);
  171 |   await page.getByLabel('Username').fill(username);
  172 |   await page.getByLabel('Password').fill(password);
  173 |   await page.getByRole('button', { name: 'Sign In' }).click();
  174 | }
  175 | 
  176 | export async function enrollActiveMember(
  177 |   page: Page,
  178 |   baseURL: string,
  179 |   username: string,
  180 |   newPassword: string
  181 | ) {
  182 |   await signIn(page, baseURL, adminUsername, adminPassword);
  183 |   await expect(page).toHaveURL(`${baseURL}/admin`);
  184 | 
  185 |   await page.getByLabel('Username').fill(username);
  186 |   await page.getByRole('button', { name: 'Create User' }).click();
  187 |   const field = page.getByLabel('Temporary password');
  188 |   await expect(field).toBeVisible();
  189 |   const tempPassword = await field.inputValue();
  190 | 
  191 |   await page.getByTestId('user-menu-button').click();
  192 |   await page.getByRole('menuitem', { name: 'Sign Out' }).click();
  193 |   await expect(page).toHaveURL(`${baseURL}/login`);
  194 | 
  195 |   await signIn(page, baseURL, username, tempPassword);
  196 |   await expect(page).toHaveURL(`${baseURL}/change-password`);
  197 |   await page.getByLabel('Current Password', { exact: true }).fill(tempPassword);
  198 |   await page.getByLabel('New Password', { exact: true }).fill(newPassword);
  199 |   await page.getByLabel('Confirm New Password').fill(newPassword);
  200 |   await page.getByRole('button', { name: 'Change Password' }).click();
  201 |   await expect(page).toHaveURL(`${baseURL}/profile`);
  202 |   await expectBrandLogo(page);
  203 | }
  204 | 
```