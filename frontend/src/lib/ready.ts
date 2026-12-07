export interface ReadyStatus {
  status: string;
  buildVersion: string;
}

export function parseReadyStatus(value: unknown): ReadyStatus {
  if (typeof value !== 'object' || value === null) {
    throw new Error('ready response must be an object');
  }
  const record = value as Record<string, unknown>;
  if (typeof record.status !== 'string' || record.status.trim() === '') {
    throw new Error('ready response is missing status');
  }
  const buildVersion =
    typeof record.build_version === 'string' && record.build_version.trim() !== ''
      ? record.build_version
      : 'unknown';
  return {
    status: record.status,
    buildVersion
  };
}
