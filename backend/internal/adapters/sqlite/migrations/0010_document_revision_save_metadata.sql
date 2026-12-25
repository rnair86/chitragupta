ALTER TABLE document_revisions ADD COLUMN request_key TEXT;
ALTER TABLE document_revisions ADD COLUMN request_hash TEXT;
ALTER TABLE document_revisions ADD COLUMN theme_overrides_json TEXT CHECK (theme_overrides_json IS NULL OR json_valid(theme_overrides_json));

CREATE INDEX document_revisions_request_key ON document_revisions(request_key) WHERE request_key IS NOT NULL;
