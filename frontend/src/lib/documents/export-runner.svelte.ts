import type { ApiClient } from '#lib/api/client.ts';
import { isRefused } from '#lib/api/refused.svelte.ts';
import { openDownload, requestExport, type ExportTarget } from './export.ts';

// One screen's PDF export: at most one at a time, and dropped once the member moves on.
export function createExportRunner(screen: {
  // Must come from createMemberClient, which acts on a refusal.
  client: () => ApiClient;
  keepPage: () => boolean;
  gate: () => unknown;
}) {
  let running = $state(false);
  let target = $state.raw<ExportTarget | null>(null);
  let error = $state<string | null>(null);
  // Bumped by cancel, so a late reply downloads nothing.
  let attempt = 0;

  async function send(next: ExportTarget, mine: number) {
    running = true;
    target = next;
    error = null;
    const result = await requestExport(next, screen.client());
    if (result.kind === 'refused') return;
    // A link answered after a refusal is never redeemed.
    if (mine !== attempt || isRefused()) return;
    running = false;
    if (result.kind === 'gate') await screen.gate();
    else if (result.kind === 'failed') error = result.message;
    else {
      target = null;
      openDownload(result.url, screen.keepPage());
    }
  }

  return {
    get running() {
      return running;
    },
    // The revision being exported, or whose export failed and can be tried again.
    get target() {
      return target;
    },
    get error() {
      return error;
    },
    // `prepare` names the revision to export, or null to export nothing.
    async run(
      prepare: (stopped: () => boolean) => ExportTarget | null | Promise<ExportTarget | null>
    ) {
      if (running) return;
      const mine = attempt;
      const stopped = () => mine !== attempt || isRefused();
      // Set before the first await, so a second click in the same tick sends nothing.
      running = true;
      target = null;
      error = null;
      const next = await prepare(stopped);
      if (stopped()) return;
      if (next) await send(next, mine);
      else running = false;
    },
    async retry() {
      if (!running && target) await send(target, attempt);
    },
    cancel() {
      attempt += 1;
      running = false;
      target = null;
      error = null;
    }
  };
}
