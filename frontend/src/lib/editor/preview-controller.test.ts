import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { createMemberClient } from '#lib/api/member-client.ts';
import {
  createPreviewController,
  previewProblemText,
  PREVIEW_DEBOUNCE_MS
} from './preview-controller.svelte.ts';
import type { PreviewBody, PreviewResult } from './request-builder.ts';

const account = vi.hoisted(() => ({ refused: false }));
vi.mock('#lib/api/refused.svelte.ts', () => ({
  isRefused: () => account.refused,
  leaveRefused: vi.fn(() => void (account.refused = true))
}));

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

let made: Blob[] = [];
let revoked: string[] = [];

beforeEach(() => {
  account.refused = false;
  made = [];
  revoked = [];
  vi.useFakeTimers();
  vi.spyOn(URL, 'createObjectURL').mockImplementation((blob) => {
    made.push(blob as Blob);
    return `blob:${made.length}`;
  });
  vi.spyOn(URL, 'revokeObjectURL').mockImplementation((url) => void revoked.push(url));
});
afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
});

const body = (title: string): PreviewResult => ({
  ok: true,
  body: {
    draft_id: 'd1',
    title,
    company: '',
    role: '',
    content: { basics: { refresh_contact: false, refresh_introduction: false }, sections: [] }
  }
});

function reply(status: number, value: unknown) {
  return new Response(JSON.stringify(value), {
    status,
    headers: { 'Content-Type': 'application/json' }
  });
}

const pages = (...svg: string[]) => reply(200, { pages: svg, page_count: svg.length });
const failure = (status: number, code: string, details: unknown[] = []) =>
  reply(status, { code, message: `message for ${code}`, details });

type Call = {
  body: PreviewBody;
  signal: AbortSignal;
  answer: (response: Response) => Promise<void>;
  fail: () => Promise<void>;
};

function setup(build: () => PreviewResult = () => body('built')) {
  const calls: Call[] = [];
  const customFetch = (async (request: Request) => {
    const sent = (await request.clone().json()) as PreviewBody;
    return new Promise<Response>((resolve, reject) => {
      calls.push({
        body: sent,
        signal: request.signal,
        answer: async (response) => {
          resolve(response);
          await settle();
        },
        fail: async () => {
          reject(new TypeError('offline'));
          await settle();
        }
      });
    });
  }) as typeof fetch;
  const onSourceConflict = vi.fn(async () => ['Work: Engineer'] as string[] | null);
  const onAnswer = vi.fn();
  const preview = createPreviewController({
    client: createMemberClient('member-1', customFetch),
    build,
    onSourceConflict,
    onAnswer
  });
  return { preview, calls, onSourceConflict, onAnswer };
}

// Lets the client's own promise chain run without moving the debounce clock far.
async function settle() {
  for (let i = 0; i < 10; i += 1) await vi.advanceTimersByTimeAsync(0);
}

async function open(title = 'A') {
  const s = setup();
  s.preview.update(body(title));
  s.preview.setActive(true);
  await settle();
  return s;
}

async function rendered() {
  const s = await open();
  await s.calls[0].answer(pages('<svg>1</svg>', '<svg>2</svg>'));
  return s;
}

async function edit(s: { preview: ReturnType<typeof setup>['preview'] }, title: string) {
  s.preview.update(body(title));
  await vi.advanceTimersByTimeAsync(PREVIEW_DEBOUNCE_MS);
  await settle();
}

describe('scheduling', () => {
  it('previews at once when the editor opens and shows the pages as blob URLs', async () => {
    const s = await open();
    expect(s.preview.loading).toBe(true);
    await s.calls[0].answer(pages('<svg>1</svg>', '<svg>2</svg>'));

    expect(s.preview.pages).toEqual(['blob:1', 'blob:2']);
    expect(made.map((b) => b.type)).toEqual(['image/svg+xml', 'image/svg+xml']);
    expect(await made[0].text()).toBe('<svg>1</svg>');
    expect(s.preview.loading).toBe(false);
  });

  it('sends one request 300 ms after the last edit', async () => {
    const s = await rendered();
    s.preview.update(body('AB'));
    await vi.advanceTimersByTimeAsync(200);
    s.preview.update(body('ABC'));
    await vi.advanceTimersByTimeAsync(299);
    expect(s.calls).toHaveLength(1);
    await vi.advanceTimersByTimeAsync(1);
    await settle();

    expect(s.calls.map((c) => c.body.title)).toEqual(['A', 'ABC']);
  });

  it('sends nothing for an edit that does not change the request, or one undone in time', async () => {
    const s = await rendered();
    await edit(s, 'A');
    s.preview.update(body('AB'));
    await edit(s, 'A');

    expect(s.calls).toHaveLength(1);
  });

  it('sends nothing without a title, and asks for it until one is typed', async () => {
    const s = setup();
    s.preview.update({ ok: false, reason: 'untitled' });
    s.preview.setActive(true);
    await vi.advanceTimersByTimeAsync(1000);
    expect(s.calls).toHaveLength(0);
    expect(s.preview.blocked).toBe('untitled');

    await edit(s, 'Named');
    expect(s.preview.blocked).toBeNull();
    expect(s.calls.map((c) => c.body.title)).toEqual(['Named']);
  });

  it('keeps the pages but drops a waiting request when the draft stops being previewable', async () => {
    const s = await rendered();
    await edit(s, 'AB');
    s.preview.update({ ok: false, reason: 'missing', missing: ['content.basics.introduction'] });

    expect(s.calls[1].signal.aborted).toBe(true);
    await s.calls[1].answer(pages('<svg>late</svg>'));
    expect(s.preview.pages).toEqual(['blob:1', 'blob:2']);
    expect(s.preview.blocked).toBe('missing');
    expect(s.preview.loading).toBe(false);
  });

  it('pauses while closed and catches up when reopened', async () => {
    const s = await rendered();
    s.preview.update(body('AB'));
    s.preview.setActive(false);
    await vi.advanceTimersByTimeAsync(1000);
    await edit(s, 'ABC');
    expect(s.calls).toHaveLength(1);

    s.preview.setActive(true);
    await settle();
    expect(s.calls.map((c) => c.body.title)).toEqual(['A', 'ABC']);
  });

  it('cancels a request in flight on close and sends it again on reopen', async () => {
    const s = await open();
    s.preview.setActive(false);
    expect(s.calls[0].signal.aborted).toBe(true);
    s.preview.setActive(true);
    await settle();

    expect(s.calls).toHaveLength(2);
  });

  it('resends what is shown when undone while a newer request is out', async () => {
    const s = await rendered();
    await edit(s, 'AB');
    await edit(s, 'A');

    expect(s.calls.map((c) => c.body.title)).toEqual(['A', 'AB', 'A']);
  });

  it('ignores the reply to an older request', async () => {
    const s = await rendered();
    await edit(s, 'AB');
    await edit(s, 'ABC');
    await s.calls[2].answer(pages('<svg>new</svg>'));
    await s.calls[1].answer(pages('<svg>old</svg>'));

    expect(s.preview.pages).toEqual(['blob:3']);
    expect(made).toHaveLength(3);
  });
});

describe('blob URLs', () => {
  it('revokes the pages it replaces', async () => {
    const s = await rendered();
    await edit(s, 'AB');
    await s.calls[1].answer(pages('<svg>3</svg>'));

    expect(revoked).toEqual(['blob:1', 'blob:2']);
    expect(s.preview.pages).toEqual(['blob:3']);
  });

  it('revokes all of them and stops when destroyed', async () => {
    const s = await rendered();
    s.preview.update(body('AB'));
    s.preview.destroy();
    await vi.advanceTimersByTimeAsync(1000);

    expect(revoked).toEqual(['blob:1', 'blob:2']);
    expect(s.preview.pages).toEqual([]);
    expect(s.calls).toHaveLength(1);
  });
});

describe('failures', () => {
  it.each([
    ['busy', failure(503, 'busy', [{ retry_after_s: 5 }]), 'The preview is busy. Retry shortly.'],
    ['a failed render', failure(500, 'render_failed'), 'message for render_failed'],
    [
      'invalid input',
      failure(400, 'invalid_input', [{ field: 'title', message: 'is too long' }]),
      'title: is too long'
    ]
  ])('keeps the last pages on %s and retries', async (_name, response, message) => {
    const s = await rendered();
    await edit(s, 'AB');
    await s.calls[1].answer(response);

    expect(s.preview.pages).toEqual(['blob:1', 'blob:2']);
    expect(s.preview.problem).toEqual({ body: message });
    expect(revoked).toEqual([]);

    s.preview.retry();
    await settle();
    expect(s.calls[2].body.title).toBe('AB');
    await s.calls[2].answer(pages('<svg>ok</svg>'));
    expect(s.preview.problem).toBeNull();
  });

  it('keeps the last pages when the server cannot be reached', async () => {
    const s = await rendered();
    await edit(s, 'AB');
    await s.calls[1].fail();

    expect(s.preview.pages).toEqual(['blob:1', 'blob:2']);
    expect(s.preview.problem).toEqual({ body: 'Could not reach the server.' });
    expect(s.preview.loading).toBe(false);
  });

  it('retries the same request after a failure even if the draft was not changed', async () => {
    const s = await rendered();
    await edit(s, 'AB');
    await s.calls[1].fail();
    await edit(s, 'A');

    expect(s.calls.map((c) => c.body.title)).toEqual(['A', 'AB', 'A']);
  });

  it('ignores a superseded reply', async () => {
    const s = await rendered();
    await edit(s, 'AB');
    await s.calls[1].answer(failure(409, 'conflict', [{ field: 'draft_id' }]));

    expect(s.preview.problem).toBeNull();
    expect(s.preview.pages).toEqual(['blob:1', 'blob:2']);
    expect(s.onSourceConflict).not.toHaveBeenCalled();
  });

  it('reports a draft id the server rejects as invalid', async () => {
    const s = await rendered();
    await edit(s, 'AB');
    await s.calls[1].answer(
      failure(400, 'invalid_input', [{ field: 'draft_id', message: 'is not valid' }])
    );

    expect(s.preview.problem).toEqual({ body: 'draft_id: is not valid' });
  });

  it('rereads the profile on a source conflict and retries with what it read', async () => {
    let current = 'AB';
    const s = setup(() => body(current));
    s.preview.update(body('A'));
    s.preview.setActive(true);
    await settle();
    await s.calls[0].answer(pages('<svg>1</svg>'));
    await edit(s, 'AB');
    s.onSourceConflict.mockImplementation(async () => {
      current = 'AB fresh';
      // The editor's effect passes the new body on while the profile is being read.
      s.preview.update(body(current));
      return ['Work: Engineer'];
    });
    await s.calls[1].answer(
      failure(409, 'conflict', [{ field: 'content.sections[0].entries[0]' }])
    );
    await vi.advanceTimersByTimeAsync(1000);

    expect(s.onSourceConflict).toHaveBeenCalledWith(
      ['content.sections[0].entries[0]'],
      s.calls[1].body
    );
    expect(s.calls).toHaveLength(2);
    expect(s.preview.pages).toEqual(['blob:1']);
    expect(s.preview.problem).toEqual({
      body: 'Your profile changed. Review these items, then retry.',
      items: ['Work: Engineer']
    });

    s.preview.retry();
    await settle();
    expect(s.calls[2].body.title).toBe('AB fresh');
  });

  it('says so when the profile could not be reread', async () => {
    const s = await rendered();
    s.onSourceConflict.mockResolvedValue(null);
    await edit(s, 'AB');
    await s.calls[1].answer(failure(409, 'conflict', [{ field: 'content.basics.contact' }]));

    expect(s.preview.problem).toEqual({
      body: 'Your profile changed and could not be reread. Retry to read it again.'
    });
  });

  it('empties itself when the member is refused while the profile is reread', async () => {
    const s = await rendered();
    s.onSourceConflict.mockImplementation(async () => {
      account.refused = true;
      return null;
    });
    await edit(s, 'AB');
    await s.calls[1].answer(failure(409, 'conflict', [{ field: 'content.basics.contact' }]));

    expect(s.preview.pages).toEqual([]);
    expect(s.preview.problem).toBeNull();
  });

  it('empties itself when the member is refused', async () => {
    const s = await rendered();
    await edit(s, 'AB');
    await s.calls[1].answer(failure(409, 'conflict', [{ field: 'member' }]));

    expect(account.refused).toBe(true);
    expect(s.preview.pages).toEqual([]);
    expect(revoked).toEqual(['blob:1', 'blob:2']);
    expect(s.preview.problem).toBeNull();
    expect(s.onSourceConflict).not.toHaveBeenCalled();
  });

  it('reports the resolved theme, default theme and template version of a full answer', async () => {
    const s = await open();
    const theme = {
      theme_version: 1,
      page: { paper: 'a4', margins_mm: { top: 14, right: 15, bottom: 14, left: 15 } },
      fonts: { body: 'Inter', heading: 'Lora', size_pt: 10 },
      colors: { text: '#111111', accent: '#222222' },
      layout: { company_grouping: true }
    };
    const defaults = {
      ...theme,
      page: { ...theme.page, paper: 'us-letter' },
      colors: { text: '#000000', accent: '#333333' }
    };
    await s.calls[0].answer(
      reply(200, {
        pages: ['<svg/>'],
        page_count: 1,
        theme,
        template_default_theme: defaults,
        template: { id: 't1', builtin_key: 'resume-classic', name: 'Classic', version: 2 }
      })
    );

    expect(s.onAnswer).toHaveBeenCalledWith({
      theme,
      templateDefaultTheme: defaults,
      templateVersion: 2
    });
  });

  it('formats preview failures shared with the template comparison dialog', () => {
    expect(previewProblemText(503, undefined)).toBe('The preview is busy. Retry shortly.');
    expect(
      previewProblemText(409, {
        code: 'conflict',
        message: 'superseded',
        details: [{ field: 'draft_id', message: 'superseded' }]
      })
    ).toBe('The preview was replaced by a newer request. Retry.');
    expect(
      previewProblemText(400, {
        code: 'invalid_input',
        message: 'invalid',
        details: [{ field: 'title', message: 'is required' }]
      })
    ).toBe('title: is required');
    expect(previewProblemText(500, undefined)).toBe(
      'The server could not make a preview (HTTP 500).'
    );
  });
});
