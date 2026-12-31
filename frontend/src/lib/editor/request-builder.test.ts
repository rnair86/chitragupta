import { describe, expect, it } from 'vitest';
import reorderOnly from '../../../../docs/contracts/fixtures/browser_documents/reorder-only.request.json' with { type: 'json' };
import {
  applyEdit,
  createDraft,
  openRevision,
  withExpectedVersion,
  type DraftState,
  type Edit
} from './draft-state.ts';
import {
  buildCarryPreviewRequest,
  buildPreviewRequest,
  buildSaveRequest,
  type PreviewBody,
  type SaveRequest
} from './request-builder.ts';
import {
  ANALYTICS,
  BATCH,
  DEFAULT_VARIANT,
  MENTOR,
  PLATFORM_VARIANT,
  ROBOTICS,
  SKILL,
  SKILLS,
  STREAMING,
  WORK,
  created,
  deleteEntry,
  liveEntry,
  overridden,
  profile
} from './fixtures.ts';

const open = (content = created(), operation: 'append' | 'copy' = 'append') =>
  openRevision({ operation, documentId: 'doc-1', version: 1, content, jdText: 'Old JD' });

const run = (state: DraftState, edits: Edit[], live = profile()) =>
  edits.reduce((next, edit) => applyEdit(next, edit, live), state);

function save(state: DraftState, live = profile()): SaveRequest {
  const result = buildSaveRequest(state, live, 'key-1');
  if (!result.ok) throw new Error(`missing ${result.missing.join(', ')}`);
  return result;
}

const work = (request: SaveRequest) => request.body.content.sections[0];
const firstEntry = (request: SaveRequest) => work(request).entries[0];

describe('append', () => {
  it('sends a reorder-only save exactly as the contract fixture does', () => {
    const state = run(open(), [
      { type: 'move', sectionId: WORK, entryId: ANALYTICS, direction: 'up' }
    ]);

    const result = buildSaveRequest(state, profile(), reorderOnly.request_key);

    expect(result).toEqual({
      ok: true,
      operation: 'append',
      documentId: 'doc-1',
      body: reorderOnly,
      unsavedJdText: false
    });
  });

  it('sends jd_text only when it changed', () => {
    const state = run(open(), [{ type: 'metadata', changes: { jdText: 'New JD' } }]);

    expect(save(open()).body).not.toHaveProperty('jd_text');
    expect(save(state).body.jd_text).toBe('New JD');
    expect(save(state).unsavedJdText).toBe(false);
  });

  it('omits jd_text from a stale save and reports the unsaved change', () => {
    const state = withExpectedVersion(
      run(open(), [{ type: 'metadata', changes: { jdText: 'New JD' } }]),
      2
    );
    const request = save(state);

    expect(request.body).toMatchObject({ base_version: 1, expected_version: 2 });
    expect(request.body).not.toHaveProperty('jd_text');
    expect(request.unsavedJdText).toBe(true);
    expect(save(withExpectedVersion(open(), 2)).unsavedJdText).toBe(false);
  });

  it('expects the live values of every unit marked for refresh', () => {
    const state = run(open(), [
      { type: 'refresh', unit: 'contact' },
      { type: 'refresh', unit: 'introduction' },
      { type: 'refresh', unit: 'title', sectionId: WORK },
      { type: 'refresh', unit: 'entry', entryId: ROBOTICS }
    ]);
    const request = save(state);
    const { basics } = request.body.content;
    const live = profile();

    expect(basics.expected_contact).toEqual({
      name: live.basics.name,
      email: live.basics.email,
      phone: live.basics.phone,
      location: live.basics.location,
      links: live.basics.links,
      custom: live.basics.custom
    });
    expect(basics.expected_introduction).toEqual({
      headline: 'Platform Data Engineer',
      summary: 'Designs streaming data platforms that product teams can trust.'
    });
    expect(work(request)).toMatchObject({
      refresh_title: true,
      expected_section_title: 'Work'
    });
    expect(firstEntry(request)).toEqual({
      entry_id: ROBOTICS,
      refresh: true,
      expected_entry: {
        display_style: 'full',
        is_featured: false,
        data: liveEntry(live, ROBOTICS).data
      },
      highlight_ids: [STREAMING, BATCH]
    });
  });

  it('refreshes a unit whose override was cleared and keeps the other overrides', () => {
    const state = run(open(overridden()), [
      { type: 'override', kind: 'field', entryId: ROBOTICS, key: 'position' },
      { type: 'override', kind: 'title', sectionId: WORK },
      { type: 'override', kind: 'headline' }
    ]);
    const request = save(state);

    expect(request.body.content.basics.refresh_introduction).toBe(true);
    expect(request.body.content.basics).not.toHaveProperty('headline_override');
    expect(work(request).refresh_title).toBe(true);
    expect(work(request)).not.toHaveProperty('title_override');
    expect(firstEntry(request).refresh).toBe(true);
    expect(firstEntry(request)).not.toHaveProperty('field_overrides');
    expect(firstEntry(request).highlight_overrides).toEqual([
      { id: BATCH, text: 'Cut nightly batch runtime by 79% (4 hours to 50 minutes).' }
    ]);
  });

  it('carries overrides without asking for a refresh', () => {
    const request = save(open(overridden()));

    expect(request.body.content.basics).toEqual({
      refresh_contact: false,
      summary_variant_id: PLATFORM_VARIANT,
      refresh_introduction: false,
      headline_override: 'Principal Data Engineer'
    });
    expect(work(request)).toMatchObject({ refresh_title: false, title_override: 'Experience' });
    expect(firstEntry(request)).toEqual({
      entry_id: ROBOTICS,
      refresh: false,
      field_overrides: { position: 'Staff Data Engineer' },
      highlight_overrides: [
        { id: BATCH, text: 'Cut nightly batch runtime by 79% (4 hours to 50 minutes).' }
      ]
    });
    expect(work(request).entries[1]).toEqual({
      entry_id: ANALYTICS,
      refresh: false,
      display_style: 'compact'
    });
  });

  it('lists carried highlights once their selection or order changes', () => {
    const state = run(open(), [
      {
        type: 'move',
        sectionId: WORK,
        entryId: ROBOTICS,
        highlightId: BATCH,
        direction: 'up'
      }
    ]);

    expect(firstEntry(save(state))).toEqual({
      entry_id: ROBOTICS,
      refresh: false,
      highlight_ids: [BATCH, STREAMING]
    });
  });

  it('deselects an overridden highlight of a deleted entry without a refresh', () => {
    const live = deleteEntry(profile(), ROBOTICS);
    const state = run(
      open(overridden()),
      [{ type: 'toggle', sectionId: WORK, entryId: ROBOTICS, highlightId: BATCH, on: false }],
      live
    );

    const sent = firstEntry(save(state, live));

    expect(sent).toMatchObject({ refresh: false, highlight_ids: [STREAMING] });
    expect(sent).not.toHaveProperty('highlight_overrides');
    expect(sent).not.toHaveProperty('expected_entry');
  });

  it('leaves out rows toggled off', () => {
    const state = run(open(), [{ type: 'toggle', sectionId: WORK, entryId: ROBOTICS, on: false }]);

    expect(work(save(state)).entries.map((e) => e.entry_id)).toEqual([ANALYTICS]);
    const none = run(state, [
      { type: 'toggle', sectionId: WORK, on: false },
      { type: 'toggle', sectionId: SKILLS, on: false }
    ]);
    expect(save(none).body.content.sections).toEqual([]);
  });

  it('drops highlights deleted from a refreshed entry', () => {
    const live = profile();
    liveEntry(live, ROBOTICS).data.highlights = [{ id: STREAMING, text: 'Kept' }];
    const state = run(
      open(overridden()),
      [{ type: 'override', kind: 'field', entryId: ROBOTICS, key: 'position' }],
      live
    );

    expect(firstEntry(save(state, live))).toMatchObject({
      refresh: true,
      highlight_ids: [STREAMING]
    });
    expect(firstEntry(save(state, live))).not.toHaveProperty('highlight_overrides');
  });

  it('refreshes the Introduction for another variant', () => {
    const state = run(open(), [{ type: 'summaryVariant', id: DEFAULT_VARIANT }]);

    expect(save(state).body.content.basics).toMatchObject({
      summary_variant_id: DEFAULT_VARIANT,
      refresh_introduction: true,
      expected_introduction: { headline: 'Data Engineer' }
    });
  });

  it('names the units whose source is gone instead of building a request', () => {
    const state = run(open(), [
      { type: 'refresh', unit: 'introduction' },
      { type: 'refresh', unit: 'title', sectionId: WORK },
      { type: 'refresh', unit: 'entry', entryId: ROBOTICS }
    ]);
    const entryGone = deleteEntry(profile(), ROBOTICS);
    entryGone.basics.summary_variants = [];
    const sectionGone = profile();
    sectionGone.sections = [];

    expect(buildSaveRequest(state, entryGone, 'key-1')).toEqual({
      ok: false,
      missing: ['content.basics.introduction', 'content.sections[0].entries[0]']
    });
    expect(buildSaveRequest(state, sectionGone, 'key-1')).toMatchObject({
      ok: false,
      missing: ['content.sections[0].title', 'content.sections[0].entries[0]']
    });
  });

  it('keeps carried units whose source is gone', () => {
    const live = profile();
    live.sections = [];
    live.basics.summary_variants = [];

    expect(buildSaveRequest(open(), live, 'key-1').ok).toBe(true);
  });
});

describe('create and copy', () => {
  it('resolves every unit of a new resume from the live profile', () => {
    const state = createDraft(profile(), { title: 'New', jdText: 'JD' });
    const request = save(state);

    expect(request.operation).toBe('create');
    expect(request.documentId).toBeNull();
    expect(request.body).toMatchObject({ request_key: 'key-1', title: 'New', jd_text: 'JD' });
    expect(request.body).not.toHaveProperty('base_version');
    expect(request.body).not.toHaveProperty('expected_version');
    expect(request.body.content.basics).toMatchObject({
      refresh_contact: true,
      refresh_introduction: true,
      expected_introduction: { headline: 'Data Engineer' }
    });
    expect(work(request).refresh_title).toBe(true);
    expect(firstEntry(request).highlight_ids).toEqual([BATCH, MENTOR, STREAMING]);
    const skill = request.body.content.sections.at(-1)!.entries[0];
    expect(skill.refresh).toBe(true);
    expect(skill).not.toHaveProperty('highlight_ids');
  });

  it('leaves an empty jd_text out of a new resume', () => {
    expect(save(createDraft(profile(), { title: 'New' })).body).not.toHaveProperty('jd_text');
  });

  it('copies from the base version of the source document', () => {
    const request = save(open(created(), 'copy'));

    expect(request).toMatchObject({ operation: 'copy', documentId: 'doc-1' });
    expect(request.body).toMatchObject({ base_version: 1, jd_text: 'Old JD' });
    expect(request.body).not.toHaveProperty('expected_version');
  });

  it('sends is_featured and field overrides of a new entry', () => {
    const state = run(createDraft(profile()), [
      { type: 'override', kind: 'is_featured', entryId: SKILL, value: false },
      { type: 'override', kind: 'field', entryId: ROBOTICS, key: 'url', value: '' },
      { type: 'override', kind: 'summary', value: '' }
    ]);
    const request = save(state);

    expect(request.body.content.basics.summary_override).toBe('');
    expect(firstEntry(request).field_overrides).toEqual({ url: '' });
    expect(request.body.content.sections.at(-1)!.entries[0].is_featured).toBe(false);
  });
});

describe('theme, template version and preview', () => {
  const themed = (operation: 'append' | 'copy' = 'append') =>
    openRevision({
      operation,
      documentId: 'doc-1',
      version: 1,
      content: created(),
      themeOverrides: { fonts: { size_pt: 10 } },
      templateVersion: 1
    });
  const changes: Edit[] = [
    { type: 'themeOverride', field: 'colors.accent', value: '#1e3a5f' },
    { type: 'templateVersion', version: 2 }
  ];

  function preview(state: DraftState, opts?: { templateVersion?: number }): PreviewBody {
    const result = buildPreviewRequest(state, profile(), 'draft-1', opts);
    if (!result.ok) throw new Error(result.reason);
    return result.body;
  }

  it('leaves both out while the draft keeps what the revision has', () => {
    for (const body of [save(themed()).body, preview(themed())]) {
      expect(body).not.toHaveProperty('theme_overrides');
      expect(body).not.toHaveProperty('template_version');
    }
  });

  it.each(['append', 'copy'] as const)('sends the changes of an %s to both routes', (operation) => {
    const state = run(themed(operation), changes);
    const expected = {
      theme_overrides: { fonts: { size_pt: 10 }, colors: { accent: '#1e3a5f' } },
      template_version: 2
    };

    expect(save(state).body).toMatchObject(expected);
    expect(preview(state)).toMatchObject(expected);
  });

  it('previews the same content the save sends, with the draft id and no job description', () => {
    const state = run(themed(), [...changes, { type: 'metadata', changes: { jdText: 'New JD' } }]);
    const body = preview(state);

    expect(body).toMatchObject({ draft_id: 'draft-1', document_id: 'doc-1', base_version: 1 });
    expect(body).not.toHaveProperty('jd_text');
    expect(body.content).toEqual(save(state).body.content);
  });

  it('sends {} once every override is cleared', () => {
    const state = run(themed(), [{ type: 'resetAllThemeOverrides' }]);

    expect(save(state).body.theme_overrides).toEqual({});
    expect(preview(state).theme_overrides).toEqual({});
  });

  it('names the source document of a copy', () => {
    expect(preview(themed('copy'))).toMatchObject({ document_id: 'doc-1', base_version: 1 });
  });

  it('previews another template version without changing the draft', () => {
    expect(preview(themed(), { templateVersion: 3 }).template_version).toBe(3);
  });

  it('previews a new resume with its overrides but no document or template version', () => {
    const state = run(createDraft(profile(), { title: 'New' }), [
      { type: 'themeOverride', field: 'page.paper', value: 'a4' }
    ]);
    const body = preview(state, { templateVersion: 3 });

    expect(body.theme_overrides).toEqual({ page: { paper: 'a4' } });
    expect(body).not.toHaveProperty('document_id');
    expect(body).not.toHaveProperty('base_version');
    expect(body).not.toHaveProperty('template_version');
    expect(save(state).body.theme_overrides).toEqual({ page: { paper: 'a4' } });
  });

  it('refuses a draft with no title', () => {
    const state = createDraft(profile(), { title: '  ' });

    expect(buildPreviewRequest(state, profile(), 'draft-1')).toEqual({
      ok: false,
      reason: 'untitled'
    });
  });

  it('refuses a draft whose live source is gone', () => {
    const state = createDraft(profile(), { title: 'New' });
    const result = buildPreviewRequest(state, deleteEntry(profile(), ROBOTICS), 'draft-1');

    expect(result).toEqual({
      ok: false,
      reason: 'missing',
      missing: ['content.sections[0].entries[0]']
    });
  });
});

describe('carry-only preview of a saved revision', () => {
  const content = overridden();

  it('carries the revision without any refresh or profile dependency', () => {
    const body = buildCarryPreviewRequest(content, 'doc-1', 2, 'draft-1');

    expect(body).toEqual({
      draft_id: 'draft-1',
      document_id: 'doc-1',
      base_version: 2,
      title: 'Acme Corp - Principal Data Engineer',
      company: 'Acme Corp',
      role: 'Principal Data Engineer',
      content: {
        basics: {
          refresh_contact: false,
          refresh_introduction: false,
          summary_variant_id: PLATFORM_VARIANT,
          headline_override: 'Principal Data Engineer'
        },
        sections: [
          {
            section_id: WORK,
            refresh_title: false,
            title_override: 'Experience',
            entries: [
              {
                entry_id: ROBOTICS,
                refresh: false,
                field_overrides: { position: 'Staff Data Engineer' },
                highlight_overrides: [
                  {
                    id: BATCH,
                    text: 'Cut nightly batch runtime by 79% (4 hours to 50 minutes).'
                  }
                ]
              },
              {
                entry_id: ANALYTICS,
                refresh: false,
                display_style: 'compact'
              }
            ]
          }
        ]
      }
    });
  });

  it('names another template version only when asked', () => {
    expect(
      buildCarryPreviewRequest(content, 'doc-1', 2, 'draft-1', { templateVersion: 3 })
    ).toMatchObject({ template_version: 3 });
    expect(buildCarryPreviewRequest(content, 'doc-1', 2, 'draft-1')).not.toHaveProperty(
      'template_version'
    );
  });

  it('copies overrides without sharing their objects', () => {
    const body = buildCarryPreviewRequest(content, 'doc-1', 1, 'draft-1');
    const fields = body.content.sections[0].entries[0].field_overrides!;
    const highlights = body.content.sections[0].entries[0].highlight_overrides!;
    expect(fields).not.toBe(content.sections[0].entries[0].overrides!.fields);
    expect(highlights).not.toBe(content.sections[0].entries[0].overrides!.highlights);
    expect(highlights[0]).not.toBe(content.sections[0].entries[0].overrides!.highlights![0]);
  });

  it('carries a summary override and omits it when absent', () => {
    const withSummary = structuredClone(content);
    withSummary.basics.overrides = {
      ...withSummary.basics.overrides,
      summary: 'A tailored summary.'
    };
    expect(
      buildCarryPreviewRequest(withSummary, 'doc-1', 1, 'draft-1').content.basics.summary_override
    ).toBe('A tailored summary.');
    expect(
      buildCarryPreviewRequest(content, 'doc-1', 1, 'draft-1').content.basics
    ).not.toHaveProperty('summary_override');
  });

  it('carries both is_featured override values and omits it when absent', () => {
    const withTrue = structuredClone(content);
    withTrue.sections[0].entries[0].overrides = {
      ...withTrue.sections[0].entries[0].overrides,
      is_featured: true
    };
    expect(
      buildCarryPreviewRequest(withTrue, 'doc-1', 1, 'draft-1').content.sections[0].entries[0]
    ).toMatchObject({ is_featured: true });

    const withFalse = structuredClone(content);
    withFalse.sections[0].entries[0].overrides = {
      ...withFalse.sections[0].entries[0].overrides,
      is_featured: false
    };
    expect(
      buildCarryPreviewRequest(withFalse, 'doc-1', 1, 'draft-1').content.sections[0].entries[0]
    ).toMatchObject({ is_featured: false });

    expect(
      buildCarryPreviewRequest(content, 'doc-1', 1, 'draft-1').content.sections[0].entries[0]
    ).not.toHaveProperty('is_featured');
  });
});
