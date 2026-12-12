-- The migrator checks all foreign keys before the commit. Copy each
-- table with its rowids. The session cap uses them to order equal times.
-- Use IS for each time check. An invalid time can give a NULL result.
CREATE TABLE users_new (
    id            TEXT PRIMARY KEY NOT NULL,
    email         TEXT NOT NULL CHECK (length(email) BETWEEN 3 AND 254 AND instr(email, char(0)) = 0),
    name          TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 100 AND instr(name, char(0)) = 0),
    password_hash TEXT NOT NULL CHECK (password_hash <> ''),
    created_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    CONSTRAINT users_id_v7 CHECK (
        id GLOB '????????-????-7???-[89ab]???-????????????'
        AND id NOT GLOB '*[^0-9a-f-]*' AND length(replace(id, '-', '')) = 32 AND instr(id, char(0)) = 0
    ),
    CONSTRAINT users_email_bytes CHECK (length(CAST(email AS BLOB)) <= 254),
    CONSTRAINT users_name_present CHECK (trim(name, char(32, 9, 10, 13, 12, 11)) <> ''),
    CHECK (strftime('%Y-%m-%dT%H:%M:%fZ', created_at, '+0 seconds') IS created_at),
    CHECK (strftime('%Y-%m-%dT%H:%M:%fZ', updated_at, '+0 seconds') IS updated_at)
) STRICT;

INSERT INTO users_new (rowid, id, email, name, password_hash, created_at, updated_at)
    SELECT rowid, id, email, name, password_hash, created_at, updated_at FROM users;
DROP TABLE users;
ALTER TABLE users_new RENAME TO users;
CREATE UNIQUE INDEX users_email_idx ON users (lower(email));

CREATE TABLE notes_new (
    id         TEXT PRIMARY KEY NOT NULL,
    user_id    TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    text       TEXT NOT NULL CHECK (length(text) BETWEEN 1 AND 10000 AND instr(text, char(0)) = 0),
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    CONSTRAINT notes_id_v7 CHECK (
        id GLOB '????????-????-7???-[89ab]???-????????????'
        AND id NOT GLOB '*[^0-9a-f-]*' AND length(replace(id, '-', '')) = 32 AND instr(id, char(0)) = 0
    ),
    CONSTRAINT notes_text_present CHECK (trim(text, char(32, 9, 10, 13, 12, 11)) <> ''),
    CHECK (strftime('%Y-%m-%dT%H:%M:%fZ', created_at, '+0 seconds') IS created_at),
    CHECK (strftime('%Y-%m-%dT%H:%M:%fZ', updated_at, '+0 seconds') IS updated_at)
) STRICT;

INSERT INTO notes_new (rowid, id, user_id, text, created_at, updated_at)
    SELECT rowid, id, user_id, text, created_at, updated_at FROM notes;
DROP TABLE notes;
ALTER TABLE notes_new RENAME TO notes;
CREATE INDEX notes_user_id_idx ON notes (user_id, created_at DESC, id DESC);

CREATE TABLE sessions_new (
    token_hash TEXT PRIMARY KEY NOT NULL,
    user_id    TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    expires_at TEXT NOT NULL,
    CONSTRAINT sessions_token_hash_hex CHECK (
        length(token_hash) = 64 AND token_hash NOT GLOB '*[^0-9a-f]*' AND instr(token_hash, char(0)) = 0
    ),
    CHECK (strftime('%Y-%m-%dT%H:%M:%fZ', created_at, '+0 seconds') IS created_at),
    CHECK (strftime('%Y-%m-%dT%H:%M:%fZ', expires_at, '+0 seconds') IS expires_at)
) STRICT;

INSERT INTO sessions_new (rowid, token_hash, user_id, created_at, expires_at)
    SELECT rowid, token_hash, user_id, created_at, expires_at FROM sessions;
DROP TABLE sessions;
ALTER TABLE sessions_new RENAME TO sessions;
CREATE INDEX sessions_user_id_idx ON sessions (user_id);
CREATE INDEX sessions_expires_at_idx ON sessions (expires_at);
