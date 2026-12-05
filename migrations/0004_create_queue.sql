-- The tables of the job queue. Only internal/platform/queue reads and
-- writes them.
--
-- A row is one message. The worker takes the due row with the oldest
-- run_at and moves run_at forward by a lease, so a crash makes the row
-- due again. A done message is deleted. A failed message gets a new
-- run_at after a backoff. A dead letter keeps dead_at and last_error for
-- 7 days. AUTOINCREMENT never gives an id a second time, so a handler can
-- send the id to another service as an idempotency key.
CREATE TABLE queue_messages (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    type       TEXT NOT NULL CHECK (length(type) BETWEEN 1 AND 100),
    payload    TEXT NOT NULL CHECK (json_valid(payload)),
    run_at     TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
    -- runs counts the started runs: also a run that a crash stopped.
    runs       INTEGER NOT NULL DEFAULT 0 CHECK (runs >= 0),
    last_error TEXT,
    dead_at    TEXT,
    created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
) STRICT;

-- The worker reads the due messages in run_at order.
CREATE INDEX queue_messages_due_idx ON queue_messages (run_at, id) WHERE dead_at IS NULL;
-- The maintenance deletes the old dead letters.
CREATE INDEX queue_messages_dead_idx ON queue_messages (dead_at) WHERE dead_at IS NOT NULL;

-- A row keeps the last slot that a worker sent for a scheduled type. The
-- upsert sends each slot once.
CREATE TABLE queue_schedules (
    type      TEXT PRIMARY KEY NOT NULL,
    last_slot TEXT NOT NULL
) STRICT;
