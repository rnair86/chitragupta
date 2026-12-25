// Test data: the contract fixtures, shaped as GET /profile and a stored revision answer them.
import type { ProfileData } from '#lib/api/client.ts';
import profileFixture from '../../../../docs/contracts/fixtures/profile.json' with { type: 'json' };
import createFixture from '../../../../docs/contracts/fixtures/resume-content.v1/create.json' with { type: 'json' };
import overrideFixture from '../../../../docs/contracts/fixtures/resume-content.v1/override.json' with { type: 'json' };
import type { ResumeContent } from './draft-state.ts';

export const WORK = '01960a3e-8000-7a00-8000-000000000101';
export const EDUCATION = '01960a3e-8000-7a00-8000-000000000102';
export const SKILLS = '01960a3e-8000-7a00-8000-000000000104';
export const ROBOTICS = '01960a3e-9000-7b00-8000-000000000201';
export const ANALYTICS = '01960a3e-9000-7b00-8000-000000000203';
export const DEGREE = '01960a3e-9000-7b00-8000-000000000204';
export const SKILL = '01960a3e-9000-7b00-8000-000000000205';
export const BATCH = '01960a3e-a000-7c00-8000-000000000301';
export const MENTOR = '01960a3e-a000-7c00-8000-000000000302';
export const STREAMING = '01960a3e-a000-7c00-8000-000000000303';
export const PLATFORM_VARIANT = '01960a3e-b000-7d00-8000-000000000402';
export const DEFAULT_VARIANT = '01960a3e-b000-7d00-8000-000000000401';

const highlightTypes = ['work', 'education'];

export function profile(): ProfileData {
  const data = structuredClone(profileFixture) as unknown as ProfileData;
  data.field_definitions = ['work', 'education', 'skill'].map((entry_type) => ({
    entry_type,
    fields: highlightTypes.includes(entry_type)
      ? [{ key: 'highlights', kind: 'highlights', label: 'Highlights', required: false }]
      : []
  }));
  return data;
}

export function liveEntry(data: ProfileData, id: string) {
  return data.sections.flatMap((s) => s.entries).find((e) => e.id === id)!;
}

export function deleteEntry(data: ProfileData, id: string): ProfileData {
  for (const section of data.sections) {
    section.entries = section.entries.filter((e) => e.id !== id);
  }
  return data;
}

export const created = () => structuredClone(createFixture) as unknown as ResumeContent;
export const overridden = () => structuredClone(overrideFixture) as unknown as ResumeContent;
