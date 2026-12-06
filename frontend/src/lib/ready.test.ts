import { describe, expect, it } from 'vitest';
import { parseReadyStatus } from './ready';

describe('parseReadyStatus', () => {
  it('parses a valid ready payload', () => {
    expect(parseReadyStatus({ status: 'ok', build_version: 'v0.1.0' })).toEqual({
      status: 'ok',
      buildVersion: 'v0.1.0'
    });
  });

  it('defaults missing build_version to unknown', () => {
    expect(parseReadyStatus({ status: 'degraded' })).toEqual({
      status: 'degraded',
      buildVersion: 'unknown'
    });
  });

  it('rejects non-objects and missing status', () => {
    expect(() => parseReadyStatus(null)).toThrow('ready response must be an object');
    expect(() => parseReadyStatus({})).toThrow('ready response is missing status');
    expect(() => parseReadyStatus({ status: '   ' })).toThrow('ready response is missing status');
  });
});
