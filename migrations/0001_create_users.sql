-- The repository creates each id as a UUIDv7 in Go. Each timestamp is
-- text in database.TimeLayout. STRICT makes SQLite reject a value of the
-- wrong type.
CREATE TABLE users (
    id            TEXT PRIMARY KEY NOT NULL,
    email         TEXT NOT NULL CHECK (length(email) BETWEEN 3 AND 254),
    name          TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    password_hash TEXT NOT NULL,
    created_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    updated_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
) STRICT;

-- The user service lowercases each email before it writes or reads it.
-- The unique index is the backstop. SQLite lower() changes only ASCII
-- letters.
CREATE UNIQUE INDEX users_email_idx ON users (lower(email));
