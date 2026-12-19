ALTER TABLE profile_sections ADD COLUMN version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1);
