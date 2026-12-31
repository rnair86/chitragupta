// Saves the seeded member's example resume the way an agent does: a documents:write token over MCP.
// The token stays in this function and is never logged.

export interface SeededResume {
  id: string;
  firstTitle: string;
  latestTitle: string;
}

export interface AuthSession {
  id: string;
  cookieValue: string;
}

export const seededJobText =
  'Acme Corp is hiring.\n\n<img src="x" onerror="window.__jobTextRan = true"> <b>not bold</b>';

interface ProfileSection {
  id: string;
  slug: string;
  entries: { id: string }[];
}

export async function postJSON(url: string, headers: Record<string, string>, body: unknown) {
  const response = await fetch(url, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json', ...headers },
    body: JSON.stringify(body),
    signal: AbortSignal.timeout(10_000)
  });
  if (!response.ok) throw new Error(`POST ${new URL(url).pathname} returned ${response.status}`);
  return response;
}

export async function loginSession(
  baseURL: string,
  username: string,
  password: string
): Promise<AuthSession> {
  const origin = new URL(baseURL).origin;
  const login = await postJSON(
    `${baseURL}/api/v1/auth/login`,
    { Origin: origin },
    { username, password }
  );
  const rawCookie = login.headers
    .getSetCookie()
    .map((value) => value.split(';')[0])
    .find((pair) => pair.startsWith('chitragupta_session='));
  if (!rawCookie) throw new Error('POST /api/v1/auth/login returned no session cookie');
  const cookieValue = rawCookie.slice('chitragupta_session='.length);
  const { id } = (await login.json()) as { id: string };
  return { id, cookieValue };
}

async function callTool<T>(
  baseURL: string,
  token: string,
  name: string,
  args: unknown
): Promise<T> {
  const response = await postJSON(
    `${baseURL}/mcp`,
    { Authorization: `Bearer ${token}`, Accept: 'application/json, text/event-stream' },
    { jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name, arguments: args } }
  );
  const reply = (await response.json()) as {
    result?: { isError?: boolean; structuredContent: T };
    error?: { message: string };
  };
  if (!reply.result || reply.result.isError) {
    throw new Error(`${name} failed: ${reply.error?.message ?? 'tool error'}`);
  }
  return reply.result.structuredContent;
}

export async function seedResume(
  baseURL: string,
  password: string
): Promise<{ resume: SeededResume; demoSession: AuthSession }> {
  const origin = { Origin: new URL(baseURL).origin };
  const demoSession = await loginSession(baseURL, 'demo', password);
  const created = await postJSON(
    `${baseURL}/api/v1/tokens`,
    {
      ...origin,
      Cookie: `chitragupta_session=${demoSession.cookieValue}`,
      'X-Chitragupta-Member': demoSession.id
    },
    { name: 'E2E Tailoring', scopes: ['documents:write'] }
  );
  const { plaintext } = (await created.json()) as { plaintext: string };

  const profile = await callTool<{ sections: ProfileSection[] }>(
    baseURL,
    plaintext,
    'get_profile',
    {}
  );
  const sections = ['work', 'skills', 'education'].map((slug) => {
    const section = profile.sections.find((item) => item.slug === slug);
    if (!section?.entries.length) throw new Error(`the seed profile has no ${slug} entry`);
    return { section_id: section.id, entries: section.entries.map(({ id }) => ({ entry_id: id })) };
  });

  const firstTitle = 'Acme Corp - Data Engineer';
  const latestTitle = 'Acme Corp - Senior Data Engineer';
  const save = (args: Record<string, unknown>) =>
    callTool<{ document: { id: string; version: number } }>(baseURL, plaintext, 'save_resume', {
      schema_version: 1,
      content: { sections },
      ...args
    });
  // The first revision leaves the last section out, so the two revisions read differently.
  const first = await save({
    content: { sections: sections.slice(0, 2) },
    title: firstTitle,
    company: 'Acme Corp',
    role: 'Data Engineer',
    jd_text: seededJobText
  });
  await save({ document_id: first.document.id, expected_version: 1, title: latestTitle });

  return {
    resume: { id: first.document.id, firstTitle, latestTitle },
    demoSession
  };
}
