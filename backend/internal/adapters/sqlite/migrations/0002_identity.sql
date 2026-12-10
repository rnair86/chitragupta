CREATE TABLE users (
    id                   TEXT NOT NULL PRIMARY KEY,
    username             TEXT NOT NULL UNIQUE,
    password_hash        TEXT NOT NULL,
    role                 TEXT NOT NULL CHECK (role IN ('admin', 'user')),
    must_change_password INTEGER NOT NULL DEFAULT 0 CHECK (must_change_password IN (0, 1)),
    disabled_at          INTEGER,
    can_edit_templates   INTEGER NOT NULL DEFAULT 0 CHECK (can_edit_templates IN (0, 1)),
    created_at           INTEGER NOT NULL
) STRICT;

CREATE UNIQUE INDEX users_single_admin ON users(role) WHERE role = 'admin';

CREATE TABLE sessions (
    id         TEXT NOT NULL PRIMARY KEY,
    user_id    TEXT NOT NULL REFERENCES users(id),
    token_hash TEXT NOT NULL UNIQUE,
    expires_at INTEGER NOT NULL,
    created_at INTEGER NOT NULL
) STRICT;

CREATE INDEX sessions_expires_at ON sessions(expires_at);
CREATE INDEX sessions_user_id ON sessions(user_id);
