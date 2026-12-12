CREATE TABLE profile_basics (
    user_id               TEXT NOT NULL PRIMARY KEY REFERENCES users(id),
    name                  TEXT NOT NULL DEFAULT '',
    title                 TEXT NOT NULL DEFAULT '',
    email                 TEXT NOT NULL DEFAULT '',
    phone                 TEXT NOT NULL DEFAULT '',
    location_json         TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(location_json)),
    links_json            TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(links_json)),
    summary_variants_json TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(summary_variants_json)),
    custom_json           TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(custom_json)),
    version               INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1)
) STRICT;

CREATE TABLE profile_sections (
    id         TEXT NOT NULL PRIMARY KEY,
    user_id    TEXT NOT NULL REFERENCES users(id),
    slug       TEXT NOT NULL,
    title      TEXT NOT NULL,
    entry_type TEXT NOT NULL CHECK (entry_type IN (
        'work', 'education', 'project', 'skill',
        'certificate', 'award', 'publication', 'volunteer', 'language', 'interest', 'generic'
    )),
    sort_order INTEGER NOT NULL DEFAULT 0,
    is_hidden  INTEGER NOT NULL DEFAULT 0 CHECK (is_hidden IN (0, 1)),
    is_custom  INTEGER NOT NULL DEFAULT 0 CHECK (is_custom IN (0, 1)),
    deleted_at INTEGER,
    UNIQUE (id, user_id, entry_type)
) STRICT;

CREATE UNIQUE INDEX profile_sections_user_slug
    ON profile_sections(user_id, slug)
    WHERE deleted_at IS NULL;

CREATE INDEX profile_sections_user_order
    ON profile_sections(user_id, sort_order, id);

CREATE TABLE profile_entries (
    id            TEXT NOT NULL PRIMARY KEY,
    user_id       TEXT NOT NULL REFERENCES users(id),
    section_id    TEXT NOT NULL,
    entry_type    TEXT NOT NULL CHECK (entry_type IN (
        'work', 'education', 'project', 'skill',
        'certificate', 'award', 'publication', 'volunteer', 'language', 'interest', 'generic'
    )),
    data_json     TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(data_json)),
    display_style TEXT NOT NULL DEFAULT 'full',
    is_featured   INTEGER NOT NULL DEFAULT 0 CHECK (is_featured IN (0, 1)),
    sort_order    INTEGER NOT NULL DEFAULT 0,
    version       INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
    deleted_at    INTEGER,
    updated_at    INTEGER NOT NULL,
    FOREIGN KEY (section_id, user_id, entry_type) REFERENCES profile_sections(id, user_id, entry_type)
) STRICT;

CREATE INDEX profile_entries_user_section_order
    ON profile_entries(user_id, section_id, sort_order, id);

CREATE TABLE profile_revisions (
    id                      TEXT NOT NULL PRIMARY KEY,
    user_id                 TEXT NOT NULL REFERENCES users(id),
    version                 INTEGER NOT NULL CHECK (version >= 1),
    snapshot_json           TEXT NOT NULL CHECK (json_valid(snapshot_json)),
    snapshot_schema_version INTEGER NOT NULL CHECK (snapshot_schema_version >= 1),
    content_hash            TEXT NOT NULL CHECK (length(content_hash) = 64 AND content_hash NOT GLOB '*[^0-9a-f]*'),
    created_by              TEXT NOT NULL CHECK (created_by IN ('user', 'agent', 'system')),
    api_token_id            TEXT,
    change_summary          TEXT NOT NULL DEFAULT '',
    created_at              INTEGER NOT NULL,
    UNIQUE (user_id, version)
) STRICT;

CREATE INDEX profile_revisions_user_version
    ON profile_revisions(user_id, version);
