CREATE TABLE profile_checkpoints (
    revision_id TEXT NOT NULL REFERENCES profile_revisions(id),
    name        TEXT NOT NULL CHECK (length(name) >= 1),
    created_at  INTEGER NOT NULL,
    PRIMARY KEY (revision_id, name)
) STRICT;
