package queue

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// All times of a message come from the clock of the database, because the
// workers can run on different hosts.

// errLeaseLost means that the message of a finished run is gone, or that
// another worker claimed it after the end of the lease.
var errLeaseLost = errors.New("the worker lost the lease of the message")

// send adds a message that is due at once and returns its id.
func send(ctx context.Context, db DB, typ string, payload []byte) (int64, error) {
	var id int64
	err := db.QueryRow(ctx, `
		INSERT INTO queue_messages (type, payload) VALUES (@type, @payload::jsonb)
		RETURNING id`,
		pgx.NamedArgs{"type": typ, "payload": string(payload)}).Scan(&id)
	return id, err
}

// claim takes the due message with the oldest run time. It moves run_at
// to the end of the lease and counts the run, in one statement. SKIP
// LOCKED passes over a row that another worker claims at this moment, so
// the workers do not wait for each other. It returns false when no message
// is due.
func claim(ctx context.Context, db *pgxpool.Pool, lease time.Duration) (Message, bool, error) {
	var msg Message
	var payload []byte
	err := db.QueryRow(ctx, `
		UPDATE queue_messages
		SET run_at = now() + @lease, runs = runs + 1
		WHERE id = (
			SELECT id FROM queue_messages
			WHERE dead_at IS NULL AND run_at <= now()
			ORDER BY run_at, id
			LIMIT 1
			FOR UPDATE SKIP LOCKED
		)
		RETURNING id, type, payload, runs - 1, created_at`,
		pgx.NamedArgs{"lease": lease},
	).Scan(&msg.ID, &msg.Type, &payload, &msg.Retries, &msg.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Message{}, false, nil
	}
	if err != nil {
		return Message{}, false, err
	}
	msg.Payload = payload
	return msg, true, nil
}

// store writes the result of a run of msg:
//   - done: it deletes the message.
//   - stopped: the message is due at once, and the run does not count.
//   - dead: the message keeps dead_at and the error.
//   - failed: the message is due again after the delay.
//
// The number of the run is a part of each condition. A handler that ran
// past its lease then cannot change the run of another worker.
func store(ctx context.Context, db *pgxpool.Pool, msg Message, r result) error {
	args := pgx.NamedArgs{"id": msg.ID, "run": msg.Retries + 1}
	if r.err != nil {
		args["error"] = errorText(r.err)
	}
	var tag pgconn.CommandTag
	var err error
	switch {
	case r.err == nil:
		tag, err = db.Exec(ctx, "DELETE FROM queue_messages WHERE id = @id AND runs = @run", args)
	case r.stopped:
		tag, err = db.Exec(ctx, `
			UPDATE queue_messages SET run_at = now(), runs = runs - 1 WHERE id = @id AND runs = @run`, args)
	case r.dead:
		tag, err = db.Exec(ctx, `
			UPDATE queue_messages SET dead_at = now(), last_error = @error WHERE id = @id AND runs = @run`, args)
	default:
		args["delay"] = r.delay
		tag, err = db.Exec(ctx, `
			UPDATE queue_messages SET run_at = now() + @delay, last_error = @error WHERE id = @id AND runs = @run`, args)
	}
	if err == nil && tag.RowsAffected() == 0 {
		err = errLeaseLost
	}
	return err
}

// sendSlot records slot as the last slot of typ and sends the message, in
// one statement. The upsert changes the row only for a newer slot, so each
// slot goes out once, also when many workers run. It returns true when it
// sent a message.
func sendSlot(ctx context.Context, db *pgxpool.Pool, typ string, slot time.Time, payload []byte) (bool, error) {
	tag, err := db.Exec(ctx, `
		WITH claimed AS (
			INSERT INTO queue_schedules (type, last_slot) VALUES (@type, @slot)
			ON CONFLICT (type) DO UPDATE SET last_slot = excluded.last_slot
			WHERE queue_schedules.last_slot < excluded.last_slot
			RETURNING type
		)
		INSERT INTO queue_messages (type, payload) SELECT type, @payload::jsonb FROM claimed`,
		pgx.NamedArgs{"type": typ, "slot": slot, "payload": string(payload)})
	return tag.RowsAffected() == 1, err
}

// purgeDead deletes the dead letters that are older than keep.
func purgeDead(ctx context.Context, db *pgxpool.Pool, keep time.Duration) error {
	_, err := db.Exec(ctx, "DELETE FROM queue_messages WHERE dead_at < now() - @keep::interval",
		pgx.NamedArgs{"keep": keep})
	return err
}
