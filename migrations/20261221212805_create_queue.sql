-- The tables of the job queue. Only internal/platform/queue reads and
-- writes them.
--
-- A row is one message. A worker claims the due row with the oldest run_at
-- (FOR UPDATE SKIP LOCKED) and moves run_at forward by a lease, so a crash
-- makes the row due again. A done message is deleted. A failed message
-- gets a new run_at after a backoff. A dead letter keeps dead_at and
-- last_error for 7 days. An id never comes back, so a handler can send it
-- to another service as an idempotency key.
CREATE TABLE queue_messages (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    type       text NOT NULL CHECK (length(type) BETWEEN 1 AND 100),
    payload    jsonb NOT NULL,
    run_at     timestamptz NOT NULL DEFAULT now(),
    -- runs counts the started runs: also a run that a crash stopped.
    runs       integer NOT NULL DEFAULT 0 CHECK (runs >= 0),
    last_error text,
    dead_at    timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);

-- The workers claim the due messages in run_at order.
CREATE INDEX queue_messages_due_idx ON queue_messages (run_at, id) WHERE dead_at IS NULL;
-- The maintenance deletes the old dead letters.
CREATE INDEX queue_messages_dead_idx ON queue_messages (dead_at) WHERE dead_at IS NOT NULL;

-- A row keeps the last slot that a worker sent for a scheduled type. The
-- upsert sends each slot once.
CREATE TABLE queue_schedules (
    type      text PRIMARY KEY,
    last_slot timestamptz NOT NULL
);

-- An earlier version of the template ran its jobs on PgQue. A database of
-- that version still has the objects.
DROP SCHEMA IF EXISTS pgque CASCADE;
DROP TABLE IF EXISTS job_schedules, queue_batch_runs;
