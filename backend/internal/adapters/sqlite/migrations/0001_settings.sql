-- "CHGP": marks the file as a Chitragupta database.
PRAGMA application_id = 0x43484750;

CREATE TABLE system_settings (
    key   TEXT NOT NULL PRIMARY KEY,
    value TEXT NOT NULL
) STRICT;
