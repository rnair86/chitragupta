import { afterAll, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { createMemberClient } from './member-client.ts';
import { leaveRefused } from './refused.svelte.ts';

vi.mock('./refused.svelte.ts', () => ({ leaveRefused: vi.fn() }));

const memberId = '01960a3e-7c1b-7d2a-8f4e-3b9c5a1d2e61';
const refusalBody = (field: string) => ({
  code: 'conflict',
  message: 'no',
  details: [{ field, message: 'no' }]
});

// The client's URLs are relative, which only a browser can resolve.
beforeAll(() => {
  const Native = Request;
  vi.stubGlobal(
    'Request',
    class extends Native {
      constructor(input: string, init?: RequestInit) {
        super(new URL(input, 'http://chitragupta.test'), init);
      }
    }
  );
});
afterAll(() => vi.unstubAllGlobals());
beforeEach(() => vi.mocked(leaveRefused).mockClear());

function send(status: number, body: string) {
  const sent: Request[] = [];
  const customFetch: typeof fetch = async (input) => {
    sent.push(input as Request);
    return new Response(body, { status, headers: { 'Content-Type': 'application/json' } });
  };
  return { sent, reply: createMemberClient(memberId, customFetch).GET('/api/v1/profile') };
}

describe('createMemberClient', () => {
  it.each([
    ['an ended session', 401, JSON.stringify({ code: 'unauthorized', message: 'no' })],
    ['an ended session with no JSON', 401, 'gone'],
    ['another account', 409, JSON.stringify(refusalBody('member'))]
  ])('leaves on %s', async (_, status, body) => {
    const { reply } = send(status, body);
    const { response } = await reply;
    expect(response.status).toBe(status);
    expect(leaveRefused).toHaveBeenCalledTimes(1);
  });

  it.each([
    ['another 409', 409, refusalBody('expected_version')],
    ['the password gate', 403, refusalBody('must_change_password')],
    ['a missing document', 404, { code: 'not_found', message: 'no' }],
    ['a server failure', 500, { code: 'internal', message: 'no' }]
  ])('hands the caller %s unread', async (_, status, body) => {
    const { error } = await send(status, JSON.stringify(body)).reply;
    expect(error).toEqual(body);
    expect(leaveRefused).not.toHaveBeenCalled();
  });

  it('ignores a 409 that is not JSON', async () => {
    const { error } = await send(409, '<html>busy</html>').reply;
    expect(error).toBe('<html>busy</html>');
    expect(leaveRefused).not.toHaveBeenCalled();
  });

  it('hands the caller a successful reply and names the member', async () => {
    const { sent, reply } = send(200, JSON.stringify({ basics: null }));
    const { data } = await reply;
    expect(data).toEqual({ basics: null });
    expect(sent[0].headers.get('X-Chitragupta-Member')).toBe(memberId);
    expect(leaveRefused).not.toHaveBeenCalled();
  });
});
