// Schedules the live preview of the draft on screen (rest-routes.md 11.1) and holds its pages as
// blob URLs. It keeps the last good pages whatever goes wrong after them.
import type { ApiClient, ApiError } from '#lib/api/client.ts';
import { isRefused } from '#lib/api/refused.svelte.ts';
import type { components, paths } from '#lib/api/schema.d.ts';
import type { Theme } from './draft-state.ts';
import { isSourceConflict } from './editor-view.ts';
import type { PreviewBody, PreviewResult } from './request-builder.ts';

export const PREVIEW_DEBOUNCE_MS = 300;

type ApiPreviewBody =
  paths['/api/v1/documents/preview']['post']['requestBody']['content']['application/json'];

export type PreviewProblem = { body: string; items?: string[] };
export type PreviewBlock = Extract<PreviewResult, { ok: false }>['reason'];
export type PreviewAnswer = {
  theme: Theme;
  templateDefaultTheme: Theme;
  templateVersion: number;
};

export type PreviewControllerDeps = {
  // Must come from createMemberClient for the draft's owner; it acts on a refusal.
  client: ApiClient;
  build: () => PreviewResult;
  // Rereads the profile and names what changed. Null if it could not be read.
  onSourceConflict: (fields: string[], body: PreviewBody) => Promise<string[] | null>;
  // The resolved and default themes of a successful preview, when the server sent them.
  onAnswer?: (answer: PreviewAnswer) => void;
};

export function previewProblemText(status: number, error: ApiError | undefined): string {
  if (status === 503) return 'The preview is busy. Retry shortly.';
  const detail = error?.details?.[0];
  if (status === 409 && detail?.field === 'draft_id') {
    return 'The preview was replaced by a newer request. Retry.';
  }
  if (status === 400 && detail?.field && detail.message) {
    return `${detail.field}: ${detail.message}`;
  }
  return error?.message || `The server could not make a preview (HTTP ${status}).`;
}

export function themeFromResolved(shape: components['schemas']['ResolvedThemeShape']): Theme {
  return {
    theme_version: 1,
    page: {
      paper: shape.page.paper,
      margins_mm: { ...shape.page.margins_mm }
    },
    fonts: { ...shape.fonts },
    colors: { ...shape.colors },
    layout: { ...shape.layout }
  };
}

export function createPreviewController(deps: PreviewControllerDeps) {
  let pages = $state.raw<string[]>([]);
  let problem = $state.raw<PreviewProblem | null>(null);
  let blocked = $state<PreviewBlock | null>(null);
  let loading = $state(false);

  // The draft's request as it stands, and the one the pages on screen were made from.
  let body: PreviewBody | null = null;
  let key: string | null = null;
  let shownKey: string | null = null;
  let active = false;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let running: AbortController | null = null;
  // Set while a conflict is handled, so the profile it rereads is not previewed before Retry.
  let held = false;

  function cancel() {
    clearTimeout(timer);
    running?.abort();
    running = null;
    loading = false;
  }

  function show(svg: string[]) {
    const old = pages;
    pages = svg.map((page) => URL.createObjectURL(new Blob([page], { type: 'image/svg+xml' })));
    for (const url of old) URL.revokeObjectURL(url);
  }

  async function send() {
    clearTimeout(timer);
    if (!active || !body) return;
    const sent = body;
    const sentKey = key;
    // A newer request replaces an older one on the server too, which cancels it there.
    running?.abort();
    const call = new AbortController();
    running = call;
    loading = true;
    try {
      const { data, error, response } = await deps.client.POST('/api/v1/documents/preview', {
        // The spec types content as a free object.
        body: sent as unknown as ApiPreviewBody,
        signal: call.signal
      });
      if (running !== call) return;
      if (isRefused()) return show([]);
      if (data) {
        show(data.pages ?? []);
        shownKey = sentKey;
        problem = null;
        if (deps.onAnswer && data.theme && data.template_default_theme && data.template) {
          deps.onAnswer({
            theme: themeFromResolved(data.theme),
            templateDefaultTheme: themeFromResolved(data.template_default_theme),
            templateVersion: data.template.version
          });
        }
      } else if (isSourceConflict(response.status, error)) {
        const fields = error!.details!.flatMap((d) => d.field ?? []);
        held = true;
        const names = await deps.onSourceConflict(fields, sent).finally(() => (held = false));
        if (running !== call) return;
        if (isRefused()) return show([]);
        // Taken as the draft's request without sending it: the member reviews, then retries.
        adopt(deps.build());
        problem = names
          ? { body: 'Your profile changed. Review these items, then retry.', items: names }
          : { body: 'Your profile changed and could not be reread. Retry to read it again.' };
      } else if (response.status !== 409 || error?.details?.[0]?.field !== 'draft_id') {
        // A 409 on draft_id only says a newer preview replaced this one.
        problem = { body: previewProblemText(response.status, error) };
      }
    } catch {
      if (running !== call) return;
      if (isRefused()) return show([]);
      problem = { body: 'Could not reach the server.' };
    }
    running = null;
    loading = false;
  }

  // Records the draft's request. True if it is a different one that can be sent.
  function adopt(result: PreviewResult): boolean {
    blocked = result.ok ? null : result.reason;
    body = result.ok ? result.body : null;
    const next = body ? JSON.stringify(body) : null;
    const changed = next !== key;
    key = next;
    return changed && next !== null;
  }

  function update(result: PreviewResult) {
    const changed = adopt(result);
    if (!body) return cancel();
    if (!changed || held) return;
    clearTimeout(timer);
    // Undone back to what is shown, with nothing newer on its way.
    if (key === shownKey && !running && !problem) return;
    if (active) timer = setTimeout(() => void send(), PREVIEW_DEBOUNCE_MS);
  }

  function setActive(open: boolean) {
    if (open === active) return;
    active = open;
    if (!open) cancel();
    else if (key !== shownKey) void send();
  }

  function destroy() {
    active = false;
    cancel();
    show([]);
  }

  return {
    get pages() {
      return pages;
    },
    get problem() {
      return problem;
    },
    get blocked() {
      return blocked;
    },
    get loading() {
      return loading;
    },
    update,
    setActive,
    retry: () => void send(),
    destroy
  };
}
