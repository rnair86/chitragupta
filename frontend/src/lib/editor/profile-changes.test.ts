import { describe, expect, it } from 'vitest';
import { applyEdit, createDraft, openRevision, type Edit } from './draft-state.ts';
import { detectProfileChanges, resolveIntroduction } from './profile-changes.ts';
import {
  ANALYTICS,
  BATCH,
  DEFAULT_VARIANT,
  MENTOR,
  PLATFORM_VARIANT,
  ROBOTICS,
  SKILLS,
  STREAMING,
  WORK,
  created,
  deleteEntry,
  liveEntry,
  overridden,
  profile
} from './fixtures.ts';

const open = (content = created()) =>
  openRevision({ operation: 'append', documentId: 'doc-1', version: 1, content });

// The create fixture's work title and headline match the profile fixture.
const unchanged = () => detectProfileChanges(open(), profile());

describe('resolveIntroduction', () => {
  it('takes the variant headline, else basics.title', () => {
    const live = profile();

    expect(resolveIntroduction(live, PLATFORM_VARIANT)?.headline).toBe('Platform Data Engineer');
    expect(resolveIntroduction(live, DEFAULT_VARIANT)).toEqual({
      headline: 'Data Engineer',
      summary: 'Builds reliable data pipelines for small teams.'
    });
    expect(resolveIntroduction(live, undefined)).toEqual({ headline: 'Data Engineer' });
    expect(resolveIntroduction(live, 'gone')).toBeNull();
  });
});

describe('detectProfileChanges', () => {
  it('lists a highlight left off the revision only once the entry version moves', () => {
    expect(unchanged()).toEqual([]);

    const live = profile();
    liveEntry(live, ROBOTICS).version += 1;
    expect(detectProfileChanges(open(), live)).toEqual([
      {
        unit: 'entry',
        sectionId: WORK,
        entryId: ROBOTICS,
        removed: false,
        fields: [],
        changedHighlights: [],
        highlightsNotInResume: [MENTOR],
        removedHighlights: []
      }
    ]);
  });

  it('lists a new highlight and a left-off one alike, again after later edits', () => {
    const fresh = '01960a3e-a000-7c00-8000-000000000399';
    const live = profile();
    const entry = liveEntry(live, ROBOTICS);
    (entry.data.highlights as object[]).push({ id: fresh, text: 'Written since the save' });
    entry.version += 1;
    const listed = [{ entryId: ROBOTICS, highlightsNotInResume: [MENTOR, fresh] }];
    expect(detectProfileChanges(open(), live)).toMatchObject(listed);

    entry.version += 1;
    expect(detectProfileChanges(open(), live)).toMatchObject(listed);
  });

  it('reports profile text that changed under an override', () => {
    const live = profile();
    live.basics.title = 'Ignored while the variant has a headline';
    live.sections[0].title = 'Employment';
    liveEntry(live, ROBOTICS).data.position = 'Data Engineer II';
    live.basics.summary_variants[1].headline = 'New headline';

    expect(detectProfileChanges(open(overridden()), live)).toMatchObject([
      { unit: 'introduction', fields: ['headline'] },
      { unit: 'title', sectionId: WORK, removed: false },
      { unit: 'entry', entryId: ROBOTICS, fields: ['position'] }
    ]);
  });

  it('stays quiet when an overridden entry only had its version bumped', () => {
    const content = overridden();
    // The entry carries every live highlight, so none can look newly added.
    content.sections[0].entries[0].data.highlights = [
      ...(content.sections[0].entries[0].data.highlights as object[]),
      { id: MENTOR, text: 'Mentored two junior engineers.' }
    ];
    const live = profile();
    liveEntry(live, ROBOTICS).version += 5;
    liveEntry(live, ANALYTICS).version += 1;
    content.sections[0].entries[1].data.highlights = liveEntry(live, ANALYTICS).data.highlights;
    live.sections[0].version += 1;
    live.basics.version += 1;

    expect(detectProfileChanges(open(content), live)).toEqual([]);
  });

  it('treats an absent field and an empty one as the same', () => {
    const content = overridden();
    content.sections[0].entries[0].source!.fields!.url = '';
    content.sections[0].entries[0].data.url = 'https://example.com';
    content.sections[0].entries[0].overrides!.fields!.url = 'https://example.com';
    const live = profile();
    liveEntry(live, ROBOTICS).data.url = undefined;
    live.basics.custom = { monogram: 'JE' };

    expect(detectProfileChanges(open(content), live)).toEqual([]);
  });

  it('reports changed contact details', () => {
    const live = profile();
    live.basics.email = 'new@example.com';
    live.basics.links = [];

    expect(detectProfileChanges(open(), live)).toEqual([
      { unit: 'contact', fields: ['email', 'links'] }
    ]);
  });

  it('follows an inherited headline to basics.title', () => {
    const content = created();
    content.basics.summary_variant_id = undefined;
    content.basics.summary = undefined;
    content.basics.headline = 'Data Engineer';
    const live = profile();
    expect(detectProfileChanges(open(content), live)).toEqual([]);

    live.basics.title = 'Staff Engineer';
    expect(detectProfileChanges(open(content), live)).toEqual([
      { unit: 'introduction', removed: false, fields: ['headline'] }
    ]);
  });

  it('reports a changed summary under an overridden one', () => {
    const content = overridden();
    content.basics.overrides = { summary: 'Mine' };
    content.basics.source = {
      summary: 'Designs streaming data platforms that product teams can trust.'
    };
    content.basics.headline = 'Platform Data Engineer';
    content.basics.summary = 'Mine';
    const live = profile();
    live.basics.summary_variants[1].summary = 'Different';

    expect(detectProfileChanges(open(content), live)).toContainEqual({
      unit: 'introduction',
      removed: false,
      fields: ['summary']
    });
  });

  it('marks deleted sources as removed', () => {
    const live = deleteEntry(profile(), ANALYTICS);
    live.sections = live.sections.filter((s) => s.id !== SKILLS);
    live.basics.summary_variants = [];

    expect(detectProfileChanges(open(), live)).toMatchObject([
      { unit: 'introduction', removed: true },
      { unit: 'entry', entryId: ANALYTICS, removed: true },
      { unit: 'title', sectionId: SKILLS, removed: true },
      { unit: 'entry', removed: true }
    ]);
  });

  it('reports highlights edited or deleted in the live entry', () => {
    const live = profile();
    liveEntry(live, ROBOTICS).data.highlights = [{ id: STREAMING, text: 'Reworded' }];

    expect(detectProfileChanges(open(), live)).toMatchObject([
      { entryId: ROBOTICS, changedHighlights: [STREAMING], removedHighlights: [BATCH] }
    ]);
  });

  it('reports display style and featured changes', () => {
    const live = profile();
    liveEntry(live, ROBOTICS).display_style = 'compact';
    liveEntry(live, '01960a3e-9000-7b00-8000-000000000205').is_featured = false;

    expect(detectProfileChanges(open(), live)).toMatchObject([
      { entryId: ROBOTICS, fields: ['display_style'] },
      { fields: ['is_featured'] }
    ]);
  });

  it('skips units that a save resolves live anyway, and rows toggled off', () => {
    const live = profile();
    live.basics.email = 'new@example.com';
    live.sections[0].title = 'Employment';
    live.basics.summary_variants[1].summary = 'Different';
    liveEntry(live, ROBOTICS).data.position = 'Changed';
    liveEntry(live, ANALYTICS).data.position = 'Changed';
    const edits: Edit[] = [
      { type: 'refresh', unit: 'contact' },
      { type: 'refresh', unit: 'introduction' },
      { type: 'refresh', unit: 'title', sectionId: WORK },
      { type: 'refresh', unit: 'entry', entryId: ROBOTICS },
      { type: 'toggle', sectionId: WORK, entryId: ANALYTICS, on: false }
    ];
    const state = edits.reduce((s, e) => applyEdit(s, e, live), open());

    expect(detectProfileChanges(state, live)).toEqual([]);
  });

  it('has nothing to compare for a new resume until a source disappears', () => {
    const state = createDraft(profile());
    expect(detectProfileChanges(state, profile())).toEqual([]);

    expect(detectProfileChanges(state, deleteEntry(profile(), ROBOTICS))).toMatchObject([
      { unit: 'entry', entryId: ROBOTICS, removed: true }
    ]);
  });
});
