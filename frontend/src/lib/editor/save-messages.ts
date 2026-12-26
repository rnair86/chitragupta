export type Message = {
  kind: 'warning' | 'error';
  title: string;
  body: string;
  action?: { label: string; run: () => void };
  items?: string[];
};

export type SaveStatusInput = {
  exportVersion: number | null;
  dropCount: number;
  invalidShown: boolean;
  newerEdits: boolean;
  status: string;
  dirty: boolean;
};

export function saveStatusText({
  exportVersion,
  dropCount,
  invalidShown,
  newerEdits,
  status,
  dirty
}: SaveStatusInput): string {
  if (exportVersion !== null && dropCount === 0 && !invalidShown) {
    return `Saved as revision ${exportVersion}.${newerEdits ? ' Your newer edits are not saved yet.' : ''}`;
  }
  if (status) return status;
  if (dropCount > 0) return 'Resolve the deleted highlights to save.';
  if (invalidShown) return 'Fix the marked fields to save.';
  if (dirty) return 'You have unsaved changes.';
  return '';
}

export function savedStatus(version: number, leftOver: 'jdText' | 'edits' | null): string {
  if (leftOver === 'jdText') {
    return `Saved as revision ${version}. Your job description change is not saved yet.`;
  }
  if (leftOver === 'edits') {
    return `Saved as revision ${version}. Your newer edits are not saved yet.`;
  }
  return `Saved as revision ${version}.`;
}

export function compareUnreadMessage(run: () => void): Message {
  return {
    kind: 'warning',
    title: 'This resume changed elsewhere',
    body: 'Nothing was saved, and the newer revision could not be read.',
    action: { label: 'Try Again', run }
  };
}

export function compareReadyMessage(version: number, run: () => void): Message {
  return {
    kind: 'warning',
    title: 'This resume changed elsewhere',
    body: `Revision ${version} is newer than your draft, so nothing was saved.`,
    action: { label: 'Compare', run }
  };
}

export function readSavedFailedMessage(version: number, run: () => void): Message {
  return {
    kind: 'warning',
    title: `Saved as revision ${version}`,
    body: 'The saved revision could not be read back. Try again before saving more.',
    action: { label: 'Try Again', run }
  };
}

const RETAINED_BODY = {
  offline: 'Could not reach the server. Save again to send the same changes.',
  server: 'The server could not finish the save. Save again to send the same changes.',
  password: 'Change your password in another tab, then Save.'
} as const;

export function retainedSaveMessage(reason: keyof typeof RETAINED_BODY): Message {
  return { kind: 'warning', title: 'Save not confirmed', body: RETAINED_BODY[reason] };
}

export function missingUnitsMessage(names: string[]): Message {
  return {
    kind: 'warning',
    title: 'Not saved',
    body: `No longer in your profile: ${names.join(', ')}. Change or uncheck them, then Save.`
  };
}

export function profileConflictMessage(read: boolean, names: string[]): Message {
  return {
    kind: 'warning',
    title: 'Your profile changed',
    body: read
      ? 'Nothing was saved. Review these items, then Save again, or uncheck them.'
      : 'Nothing was saved, and your profile could not be reread. Save again to retry.',
    items: names
  };
}

export function rejectedSaveMessage(
  details: Array<{ name: string; message?: string }>,
  errorMessage: string | undefined,
  status: number
): Message {
  const text = details.map((d) => `${d.name}: ${d.message}`).join('. ');
  return {
    kind: 'error',
    title: 'Not saved',
    body: text || errorMessage || `The server refused the save (HTTP ${status}).`
  };
}

export function draftNotOpenedMessage(): Message {
  return {
    kind: 'warning',
    title: 'Draft not opened',
    body: 'It changed or was removed in another tab. Reload to see the current drafts.'
  };
}

export function movedInOtherTabMessage(): Message {
  return {
    kind: 'warning',
    title: 'An earlier save changed in another tab',
    body: 'Check Documents before saving this one, so it is not created twice.'
  };
}

export function unconfirmedSaveMessage(creating: boolean): Message {
  return {
    kind: 'warning',
    title: 'An earlier save was not confirmed',
    body: creating
      ? 'It may already be in Documents. Save to send the same changes again, or discard them.'
      : 'It may already be saved. Save to send the same changes again.'
  };
}
