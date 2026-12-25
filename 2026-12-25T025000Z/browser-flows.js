async () => {
  const profile = {
  "view": "full",
  "basics": {
    "name": "Jordan Example",
    "title": "Data Engineer",
    "email": "jordan@example.com",
    "phone": "+1 555 0100",
    "location": { "city": "Springfield", "region": "IL", "countryCode": "US" },
    "links": [{ "label": "Portfolio", "url": "https://example.com/jordan" }],
    "summary_variants": [
      {
        "id": "01960a3e-b000-7d00-8000-000000000401",
        "name": "Default",
        "summary": "Builds reliable data pipelines for small teams."
      },
      {
        "id": "01960a3e-b000-7d00-8000-000000000402",
        "name": "Platform",
        "headline": "Platform Data Engineer",
        "summary": "Designs streaming data platforms that product teams can trust."
      }
    ],
    "custom": { "monogram": "JE" },
    "version": 3
  },
  "sections": [
    {
      "id": "01960a3e-8000-7a00-8000-000000000101",
      "slug": "work",
      "title": "Work",
      "entry_type": "work",
      "sort_order": 0,
      "is_hidden": false,
      "is_custom": false,
      "entries": [
        {
          "id": "01960a3e-9000-7b00-8000-000000000201",
          "data": {
            "name": "Example Robotics",
            "position": "Data Engineer",
            "employment_type": "full_time",
            "location": "Springfield, IL",
            "startDate": "2022-03",
            "summary": "Led data platform reliability for telemetry pipelines.",
            "highlights": [
              { "id": "01960a3e-a000-7c00-8000-000000000301", "text": "Cut nightly batch time from 4 hours to 50 minutes." },
              { "id": "01960a3e-a000-7c00-8000-000000000302", "text": "Mentored two junior engineers." },
              { "id": "01960a3e-a000-7c00-8000-000000000303", "text": "Moved 40 telemetry feeds to a streaming pipeline with exactly-once delivery." }
            ]
          },
          "display_style": "full",
          "is_featured": false,
          "sort_order": 0,
          "version": 7,
          "updated_at": "2026-12-10T22:00:00Z"
        },
        {
          "id": "01960a3e-9000-7b00-8000-000000000203",
          "data": {
            "name": "Sample Analytics",
            "position": "Data Analyst",
            "employment_type": "full_time",
            "startDate": "2019-06",
            "endDate": "2022-02",
            "highlights": [
              { "id": "01960a3e-a000-7c00-8000-000000000304", "text": "Built the weekly revenue dashboard used by 12 teams." }
            ]
          },
          "display_style": "full",
          "is_featured": false,
          "sort_order": 1,
          "version": 2,
          "updated_at": "2026-12-10T22:00:00Z"
        }
      ]
    },
    {
      "id": "01960a3e-8000-7a00-8000-000000000102",
      "slug": "education",
      "title": "Education",
      "entry_type": "education",
      "sort_order": 1,
      "is_hidden": false,
      "is_custom": false,
      "entries": [
        {
          "id": "01960a3e-9000-7b00-8000-000000000204",
          "data": {
            "institution": "State University",
            "area": "Computer Science",
            "studyType": "BSc",
            "startDate": "2015-09",
            "endDate": "2019-05"
          },
          "display_style": "full",
          "is_featured": false,
          "sort_order": 0,
          "version": 1,
          "updated_at": "2026-12-10T22:00:00Z"
        }
      ]
    },
    {
      "id": "01960a3e-8000-7a00-8000-000000000104",
      "slug": "skills",
      "title": "Skills",
      "entry_type": "skill",
      "sort_order": 3,
      "is_hidden": false,
      "is_custom": false,
      "entries": [
        {
          "id": "01960a3e-9000-7b00-8000-000000000205",
          "data": {
            "name": "Data",
            "keywords": ["Python", "SQL", "Airflow", "Kafka"]
          },
          "display_style": "full",
          "is_featured": true,
          "sort_order": 0,
          "version": 1,
          "updated_at": "2026-12-10T22:00:00Z"
        }
      ]
    }
  ]
}
;
  const content = {
  "content_schema_version": 1,
  "document": {
    "title": "Acme Corp - Senior Data Engineer",
    "company": "Acme Corp",
    "role": "Senior Data Engineer"
  },
  "basics": {
    "name": "Jordan Example",
    "headline": "Platform Data Engineer",
    "email": "jordan@example.com",
    "phone": "+1 555 0100",
    "location": {
      "city": "Springfield",
      "region": "IL",
      "countryCode": "US"
    },
    "links": [
      {
        "label": "Portfolio",
        "url": "https://example.com/jordan"
      }
    ],
    "custom": {
      "monogram": "JE"
    },
    "summary_variant_id": "01960a3e-b000-7d00-8000-000000000402",
    "summary": "Designs streaming data platforms that product teams can trust."
  },
  "sections": [
    {
      "section_id": "01960a3e-8000-7a00-8000-000000000101",
      "slug": "work",
      "title": "Work",
      "entry_type": "work",
      "entries": [
        {
          "entry_id": "01960a3e-9000-7b00-8000-000000000201",
          "entry_version": 7,
          "display_style": "full",
          "is_featured": false,
          "data": {
            "name": "Example Robotics",
            "position": "Data Engineer",
            "employment_type": "full_time",
            "location": "Springfield, IL",
            "startDate": "2022-03",
            "summary": "Led data platform reliability for telemetry pipelines.",
            "highlights": [
              {
                "id": "01960a3e-a000-7c00-8000-000000000303",
                "text": "Moved 40 telemetry feeds to a streaming pipeline with exactly-once delivery."
              },
              {
                "id": "01960a3e-a000-7c00-8000-000000000301",
                "text": "Cut nightly batch time from 4 hours to 50 minutes."
              }
            ]
          }
        },
        {
          "entry_id": "01960a3e-9000-7b00-8000-000000000203",
          "entry_version": 2,
          "display_style": "full",
          "is_featured": false,
          "data": {
            "name": "Sample Analytics",
            "position": "Data Analyst",
            "employment_type": "full_time",
            "startDate": "2019-06",
            "endDate": "2022-02"
          }
        }
      ]
    },
    {
      "section_id": "01960a3e-8000-7a00-8000-000000000104",
      "slug": "skills",
      "title": "Skills",
      "entry_type": "skill",
      "entries": [
        {
          "entry_id": "01960a3e-9000-7b00-8000-000000000205",
          "entry_version": 1,
          "display_style": "full",
          "is_featured": true,
          "data": {
            "name": "Data",
            "keywords": [
              "Python",
              "SQL",
              "Airflow",
              "Kafka"
            ]
          }
        }
      ]
    }
  ]
}
;
  const override = {
  "content_schema_version": 1,
  "document": {
    "title": "Acme Corp - Principal Data Engineer",
    "company": "Acme Corp",
    "role": "Principal Data Engineer"
  },
  "basics": {
    "name": "Jordan Example",
    "headline": "Principal Data Engineer",
    "email": "jordan@example.com",
    "phone": "+1 555 0100",
    "location": {
      "city": "Springfield",
      "region": "IL",
      "countryCode": "US"
    },
    "links": [
      {
        "label": "Portfolio",
        "url": "https://example.com/jordan"
      }
    ],
    "custom": {
      "monogram": "JE"
    },
    "basics_version": 3,
    "summary_variant_id": "01960a3e-b000-7d00-8000-000000000402",
    "summary": "Designs streaming data platforms that product teams can trust.",
    "overrides": {
      "headline": "Principal Data Engineer"
    },
    "source": {
      "headline": "Platform Data Engineer"
    }
  },
  "sections": [
    {
      "section_id": "01960a3e-8000-7a00-8000-000000000101",
      "section_version": 1,
      "slug": "work",
      "title": "Experience",
      "entry_type": "work",
      "overrides": {
        "title": "Experience"
      },
      "source": {
        "title": "Work"
      },
      "entries": [
        {
          "entry_id": "01960a3e-9000-7b00-8000-000000000201",
          "entry_version": 7,
          "display_style": "full",
          "is_featured": false,
          "overrides": {
            "fields": {
              "position": "Staff Data Engineer"
            },
            "highlights": [
              {
                "id": "01960a3e-a000-7c00-8000-000000000301",
                "text": "Cut nightly batch runtime by 79% (4 hours to 50 minutes)."
              }
            ]
          },
          "source": {
            "fields": {
              "position": "Data Engineer"
            },
            "highlights": [
              {
                "id": "01960a3e-a000-7c00-8000-000000000301",
                "text": "Cut nightly batch time from 4 hours to 50 minutes."
              }
            ]
          },
          "data": {
            "name": "Example Robotics",
            "position": "Staff Data Engineer",
            "employment_type": "full_time",
            "location": "Springfield, IL",
            "startDate": "2022-03",
            "summary": "Led data platform reliability for telemetry pipelines.",
            "highlights": [
              {
                "id": "01960a3e-a000-7c00-8000-000000000303",
                "text": "Moved 40 telemetry feeds to a streaming pipeline with exactly-once delivery."
              },
              {
                "id": "01960a3e-a000-7c00-8000-000000000301",
                "text": "Cut nightly batch runtime by 79% (4 hours to 50 minutes)."
              }
            ]
          }
        },
        {
          "entry_id": "01960a3e-9000-7b00-8000-000000000203",
          "entry_version": 2,
          "display_style": "compact",
          "is_featured": false,
          "overrides": {
            "display_style": "compact"
          },
          "source": {
            "display_style": "full"
          },
          "data": {
            "name": "Sample Analytics",
            "position": "Data Analyst",
            "employment_type": "full_time",
            "startDate": "2019-06",
            "endDate": "2022-02"
          }
        }
      ]
    }
  ]
}
;
  const contractRequest = {
  "request_key": "req-reorder-01",
  "base_version": 1,
  "expected_version": 1,
  "title": "Acme Corp - Senior Data Engineer",
  "company": "Acme Corp",
  "role": "Senior Data Engineer",
  "content": {
    "basics": {
      "refresh_contact": false,
      "summary_variant_id": "01960a3e-b000-7d00-8000-000000000402",
      "refresh_introduction": false
    },
    "sections": [
      {
        "section_id": "01960a3e-8000-7a00-8000-000000000101",
        "refresh_title": false,
        "entries": [
          {
            "entry_id": "01960a3e-9000-7b00-8000-000000000203",
            "refresh": false
          },
          {
            "entry_id": "01960a3e-9000-7b00-8000-000000000201",
            "refresh": false
          }
        ]
      },
      {
        "section_id": "01960a3e-8000-7a00-8000-000000000104",
        "refresh_title": false,
        "entries": [
          {
            "entry_id": "01960a3e-9000-7b00-8000-000000000205",
            "refresh": false
          }
        ]
      }
    ]
  }
}
;
  profile.field_definitions = ['work','education','skill'].map(t => ({ entry_type: t, fields: t === 'skill' ? [] : [{ key: 'highlights', kind: 'highlights' }] }));
  const base = '/src/lib/editor/';
  const s = await import(base + 'draft-state.ts');
  const c = await import(base + 'profile-changes.ts');
  const r = await import(base + 'request-builder.ts');
  const WORK = '01960a3e-8000-7a00-8000-000000000101', ROBOTICS = '01960a3e-9000-7b00-8000-000000000201', ANALYTICS = '01960a3e-9000-7b00-8000-000000000203';
  const open = x => s.openRevision({ operation: 'append', documentId: 'doc-1', version: 1, content: structuredClone(x), jdText: 'Old JD' });
  const live = () => structuredClone(profile);
  const out = {};

  const moved = s.applyEdit(open(content), { type: 'move', sectionId: WORK, entryId: ANALYTICS, direction: 'up' }, live());
  const reorder = r.buildSaveRequest(moved, live(), contractRequest.request_key);
  const sorted = v => JSON.stringify(v, (k, x) => x && typeof x === 'object' && !Array.isArray(x) ? Object.fromEntries(Object.entries(x).sort()) : x);
  out.ac1_reorderMatchesContractFixture = sorted(reorder.body) === sorted(contractRequest);
  out.undo = { dirtyAfterMove: s.isDirty(moved), dirtyAfterUndo: s.isDirty(s.undo(moved)), generation: s.undo(moved).draftGeneration };

  const changedLive = live(); changedLive.sections[0].entries[0].data.position = 'Data Engineer II';
  const bumped = live(); bumped.sections.forEach(x => x.entries.forEach(e => e.version += 1));
  const all = structuredClone(override);
  all.sections[0].entries[0].data.highlights.push(profile.sections[0].entries[0].data.highlights[1]);
  all.sections[0].entries[1].data.highlights = profile.sections[0].entries[1].data.highlights;
  out.ac2_changedUnderOverride = c.detectProfileChanges(open(override), changedLive).filter(x => x.entryId === ROBOTICS).map(x => x.fields);
  out.ac2_versionBumpOnly = c.detectProfileChanges(open(all), bumped);

  const gone = live(); gone.sections[0].entries = gone.sections[0].entries.filter(e => e.id !== ROBOTICS);
  const o = open(override);
  const clear = { type: 'override', kind: 'field', entryId: ROBOTICS, key: 'position' };
  out.ac3 = { clearRefused: s.applyEdit(o, clear, gone) === o, editAllowed: s.applyEdit(o, { ...clear, value: 'Principal' }, gone).draft.sections[0].entries[0].fields.position };

  const stale = s.withExpectedVersion(s.applyEdit(open(content), { type: 'metadata', changes: { jdText: 'New JD' } }, live()), 2);
  const built = r.buildSaveRequest(stale, live(), 'key-stale');
  out.ac4 = { hasJdText: 'jd_text' in built.body, unsavedJdText: built.unsavedJdText, base: built.body.base_version, expected: built.body.expected_version };
  out.stateSurvivesJsonRoundTrip = JSON.stringify(JSON.parse(JSON.stringify(stale))) === JSON.stringify(stale);
  const later = live(); later.sections[0].entries[0].version += 1;
  const listed = x => c.detectProfileChanges(open(content), x).filter(y => y.entryId === ROBOTICS).map(y => y.highlightsNotInResume.map(id => id.slice(-3)));
  out.notInResume_versionUnchanged = listed(live());
  out.notInResume_versionMoved = listed(later);
  out.secureContext = window.isSecureContext;
  return out;
}