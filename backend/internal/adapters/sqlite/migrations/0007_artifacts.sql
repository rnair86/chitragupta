CREATE TABLE document_artifacts (
    document_revision_id TEXT NOT NULL REFERENCES document_revisions(id),
    format               TEXT NOT NULL CHECK (format = 'pdf'),
    bytes                BLOB NOT NULL,
    sha256               TEXT NOT NULL CHECK (length(sha256) = 64 AND sha256 NOT GLOB '*[^0-9a-f]*'),
    size_bytes           INTEGER NOT NULL CHECK (size_bytes >= 1),
    typst_version        TEXT NOT NULL,
    font_fingerprint     TEXT NOT NULL,
    created_at           INTEGER NOT NULL,
    PRIMARY KEY (document_revision_id, format)
) STRICT;
