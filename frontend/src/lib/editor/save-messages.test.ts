import { describe, expect, it, vi } from 'vitest';
import {
  compareReadyMessage,
  compareUnreadMessage,
  draftNotOpenedMessage,
  missingUnitsMessage,
  movedInOtherTabMessage,
  profileConflictMessage,
  readSavedFailedMessage,
  rejectedSaveMessage,
  retainedSaveMessage,
  savedStatus,
  saveStatusText,
  unconfirmedSaveMessage,
  type SaveStatusInput
} from './save-messages.ts';

const baseStatus: SaveStatusInput = {
  exportVersion: null,
  dropCount: 0,
  invalidShown: false,
  newerEdits: false,
  status: '',
  dirty: false
};

describe('saveStatusText', () => {
  it.each<[string, Partial<SaveStatusInput>, string]>([
    [
      'export v3, newer edits, status Saving…, no drops, nothing invalid',
      { exportVersion: 3, newerEdits: true, status: 'Saving…' },
      'Saved as revision 3. Your newer edits are not saved yet.'
    ],
    [
      'export v3, no newer edits, no drops, nothing invalid',
      { exportVersion: 3 },
      'Saved as revision 3.'
    ],
    [
      'export v3, one drop, empty status',
      { exportVersion: 3, dropCount: 1 },
      'Resolve the deleted highlights to save.'
    ],
    [
      'export v3, one drop, status Saving…',
      { exportVersion: 3, dropCount: 1, status: 'Saving…' },
      'Saving…'
    ],
    [
      'export v3, invalid shown, empty status',
      { exportVersion: 3, invalidShown: true },
      'Fix the marked fields to save.'
    ],
    [
      'export v3, invalid shown, status Saving…',
      { exportVersion: 3, invalidShown: true, status: 'Saving…' },
      'Saving…'
    ],
    [
      'no export, drops and invalid shown, empty status',
      { dropCount: 1, invalidShown: true },
      'Resolve the deleted highlights to save.'
    ],
    ['no export, dirty only', { dirty: true }, 'You have unsaved changes.'],
    ['nothing set', {}, '']
  ])('%s', (_label, overrides, expected) => {
    expect(saveStatusText({ ...baseStatus, ...overrides })).toBe(expected);
  });
});

describe('savedStatus', () => {
  it.each<[string, 'jdText' | 'edits' | null, string]>([
    ['jdText', 'jdText', 'Saved as revision 4. Your job description change is not saved yet.'],
    ['edits', 'edits', 'Saved as revision 4. Your newer edits are not saved yet.'],
    ['null', null, 'Saved as revision 4.']
  ])('%s', (_label, leftOver, expected) => {
    expect(savedStatus(4, leftOver)).toBe(expected);
  });
});

describe('notice builders', () => {
  it('builds compareUnreadMessage', () => {
    const run = vi.fn();
    const message = compareUnreadMessage(run);
    expect(message).toEqual({
      kind: 'warning',
      title: 'This resume changed elsewhere',
      body: 'Nothing was saved, and the newer revision could not be read.',
      action: { label: 'Try Again', run }
    });
    message.action?.run();
    expect(run).toHaveBeenCalledTimes(1);
  });

  it('builds compareReadyMessage', () => {
    const run = vi.fn();
    const message = compareReadyMessage(5, run);
    expect(message).toEqual({
      kind: 'warning',
      title: 'This resume changed elsewhere',
      body: 'Revision 5 is newer than your draft, so nothing was saved.',
      action: { label: 'Compare', run }
    });
    message.action?.run();
    expect(run).toHaveBeenCalledTimes(1);
  });

  it('builds readSavedFailedMessage', () => {
    const run = vi.fn();
    const message = readSavedFailedMessage(6, run);
    expect(message).toEqual({
      kind: 'warning',
      title: 'Saved as revision 6',
      body: 'The saved revision could not be read back. Try again before saving more.',
      action: { label: 'Try Again', run }
    });
    message.action?.run();
    expect(run).toHaveBeenCalledTimes(1);
  });

  it.each<[Parameters<typeof retainedSaveMessage>[0], string]>([
    ['offline', 'Could not reach the server. Save again to send the same changes.'],
    ['server', 'The server could not finish the save. Save again to send the same changes.'],
    ['password', 'Change your password in another tab, then Save.']
  ])('builds retainedSaveMessage for %s', (reason, body) => {
    expect(retainedSaveMessage(reason)).toEqual({
      kind: 'warning',
      title: 'Save not confirmed',
      body
    });
  });

  it('builds missingUnitsMessage', () => {
    expect(missingUnitsMessage(['Work: Acme', 'Skills: Go'])).toEqual({
      kind: 'warning',
      title: 'Not saved',
      body: 'No longer in your profile: Work: Acme, Skills: Go. Change or uncheck them, then Save.'
    });
  });

  it('builds profileConflictMessage when profile was read', () => {
    expect(profileConflictMessage(true, ['Work: Acme'])).toEqual({
      kind: 'warning',
      title: 'Your profile changed',
      body: 'Nothing was saved. Review these items, then Save again, or uncheck them.',
      items: ['Work: Acme']
    });
  });

  it('builds profileConflictMessage when profile was not read', () => {
    expect(profileConflictMessage(false, ['Work: Acme'])).toEqual({
      kind: 'warning',
      title: 'Your profile changed',
      body: 'Nothing was saved, and your profile could not be reread. Save again to retry.',
      items: ['Work: Acme']
    });
  });

  it('builds rejectedSaveMessage with details, fallback message, and HTTP status fallback', () => {
    expect(
      rejectedSaveMessage(
        [
          { name: 'Title', message: 'is required' },
          { name: 'Skills', message: 'too long' }
        ],
        'Server message',
        422
      )
    ).toEqual({
      kind: 'error',
      title: 'Not saved',
      body: 'Title: is required. Skills: too long'
    });

    expect(rejectedSaveMessage([], 'Server message', 422)).toEqual({
      kind: 'error',
      title: 'Not saved',
      body: 'Server message'
    });

    expect(rejectedSaveMessage([], undefined, 500)).toEqual({
      kind: 'error',
      title: 'Not saved',
      body: 'The server refused the save (HTTP 500).'
    });
  });

  it('builds initial notices', () => {
    expect(draftNotOpenedMessage()).toEqual({
      kind: 'warning',
      title: 'Draft not opened',
      body: 'It changed or was removed in another tab. Reload to see the current drafts.'
    });

    expect(movedInOtherTabMessage()).toEqual({
      kind: 'warning',
      title: 'An earlier save changed in another tab',
      body: 'Check Documents before saving this one, so it is not created twice.'
    });

    expect(unconfirmedSaveMessage(true)).toEqual({
      kind: 'warning',
      title: 'An earlier save was not confirmed',
      body: 'It may already be in Documents. Save to send the same changes again, or discard them.'
    });

    expect(unconfirmedSaveMessage(false)).toEqual({
      kind: 'warning',
      title: 'An earlier save was not confirmed',
      body: 'It may already be saved. Save to send the same changes again.'
    });
  });
});
