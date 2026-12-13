CREATE TABLE template_sources (
    hash   TEXT NOT NULL PRIMARY KEY CHECK (length(hash) = 64 AND hash NOT GLOB '*[^0-9a-f]*'),
    source TEXT NOT NULL
) STRICT;

CREATE TABLE templates (
    id            TEXT NOT NULL PRIMARY KEY,
    builtin_key   TEXT UNIQUE,
    owner_user_id TEXT REFERENCES users(id),
    kind          TEXT NOT NULL CHECK (kind IN ('resume', 'cover_letter')),
    name          TEXT NOT NULL,
    visibility    TEXT NOT NULL CHECK (visibility IN ('private', 'shared')),
    hidden_at     INTEGER,
    CHECK (builtin_key IS NULL OR owner_user_id IS NULL)
) STRICT;

CREATE INDEX templates_owner ON templates(owner_user_id);

CREATE TABLE template_versions (
    template_id        TEXT NOT NULL REFERENCES templates(id),
    version            INTEGER NOT NULL CHECK (version >= 1),
    source_hash        TEXT NOT NULL REFERENCES template_sources(hash),
    default_theme_json TEXT NOT NULL CHECK (json_valid(default_theme_json)),
    compile_check      TEXT,
    created_at         INTEGER NOT NULL,
    PRIMARY KEY (template_id, version)
) STRICT;

CREATE TABLE documents (
    id                   TEXT NOT NULL PRIMARY KEY,
    user_id              TEXT NOT NULL REFERENCES users(id),
    kind                 TEXT NOT NULL CHECK (kind IN ('resume', 'cover_letter')),
    title                TEXT NOT NULL,
    company              TEXT NOT NULL DEFAULT '',
    role                 TEXT NOT NULL DEFAULT '',
    jd_text              TEXT NOT NULL DEFAULT '',
    template_id          TEXT NOT NULL,
    template_version     INTEGER NOT NULL,
    theme_overrides_json TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(theme_overrides_json)),
    version              INTEGER NOT NULL CHECK (version >= 1),
    updated_at           INTEGER NOT NULL,
    FOREIGN KEY (template_id, template_version) REFERENCES template_versions(template_id, version)
) STRICT;

CREATE INDEX documents_user_updated ON documents(user_id, updated_at, id);

CREATE TABLE document_revisions (
    id                         TEXT NOT NULL PRIMARY KEY,
    document_id                TEXT NOT NULL REFERENCES documents(id),
    version                    INTEGER NOT NULL CHECK (version >= 1),
    content_json               TEXT NOT NULL CHECK (json_valid(content_json)),
    content_schema_version     INTEGER NOT NULL CHECK (content_schema_version >= 1),
    template_id                TEXT NOT NULL,
    template_version           INTEGER NOT NULL,
    theme_snapshot_json        TEXT NOT NULL CHECK (json_valid(theme_snapshot_json)),
    source_profile_revision_id TEXT,
    created_by                 TEXT NOT NULL CHECK (created_by IN ('user', 'agent')),
    api_token_id               TEXT,
    created_at                 INTEGER NOT NULL,
    UNIQUE (document_id, version),
    FOREIGN KEY (template_id, template_version) REFERENCES template_versions(template_id, version)
) STRICT;

CREATE TABLE idempotency_keys (
    api_token_id TEXT NOT NULL REFERENCES api_tokens(id),
    key          TEXT NOT NULL,
    tool         TEXT NOT NULL,
    request_hash TEXT NOT NULL,
    response     TEXT NOT NULL,
    created_at   INTEGER NOT NULL,
    PRIMARY KEY (api_token_id, key)
) STRICT;

CREATE INDEX idempotency_keys_created_at ON idempotency_keys(created_at);
