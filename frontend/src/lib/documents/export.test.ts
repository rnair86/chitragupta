import { describe, expect, it } from 'vitest';
import type { ApiError } from '#lib/api/client.ts';
import { formatExportError } from './export.ts';

const err = (code: string, details?: ApiError['details']): ApiError => ({
  code,
  message: 'server text that must not be shown',
  details
});

describe('formatExportError', () => {
  it('tells a rate limited member when to retry', () => {
    expect(formatExportError(429, err('rate_limited', [{ retry_after_s: 12 }]))).toBe(
      'Too many downloads. Try again in 12 seconds.'
    );
    expect(formatExportError(429, err('rate_limited', [{ retry_after_s: 1 }]))).toBe(
      'Too many downloads. Try again in 1 second.'
    );
    expect(formatExportError(429, err('rate_limited'))).toBe(
      'Too many downloads. Try again shortly.'
    );
  });

  it('tells a member the renderer is busy', () => {
    expect(formatExportError(503, err('busy', [{ retry_after_s: 7 }]))).toBe(
      'The PDF builder is busy. Try again in 7 seconds.'
    );
  });

  it('words each render failure category and falls back for an unknown one', () => {
    expect(formatExportError(500, err('render_failed', [{ category: 'timeout' }]))).toContain(
      'too long'
    );
    expect(formatExportError(500, err('render_failed', [{ category: 'brand_new' }]))).toBe(
      'The PDF could not be built for this revision. Try a different saved revision.'
    );
  });

  it('words every named render failure category', () => {
    for (const category of [
      'timeout',
      'memory_limit',
      'output_too_large',
      'template_error',
      'missing_binary'
    ]) {
      const message = formatExportError(500, err('render_failed', [{ category }]));
      expect(message, category).not.toBe(
        'The PDF could not be built for this revision. Try a different saved revision.'
      );
    }
  });

  it('never shows server text for other failures', () => {
    for (const status of [401, 403, 404, 500, 502]) {
      expect(formatExportError(status, err('internal_error'))).not.toContain('server text');
    }
  });
});

describe('formatExportError member conflict', () => {
  it('shows the account notice for a member-mismatch 409', () => {
    const error = {
      code: 'conflict',
      message: 'x',
      details: [{ field: 'member', message: 'x' }]
    } as ApiError;
    expect(formatExportError(409, error)).toBe(
      'The active account could not be confirmed. Reload and try again.'
    );
  });
});
