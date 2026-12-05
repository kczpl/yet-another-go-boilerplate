package queue

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/database"
)

// send adds a message that is due at once and returns its id.
func send(ctx context.Context, db DB, typ string, payload []byte) (int64, error) {
	res, err := db.ExecContext(ctx,
		"INSERT INTO queue_messages (type, payload) VALUES (@type, @payload)",
		sql.Named("type", typ),
		sql.Named("payload", string(payload)))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// claim takes the due message with the oldest run time. It moves run_at
// to the end of the lease and counts the run, in one statement, so a
// second worker cannot take the same message. It returns false when no
// message is due.
func claim(ctx context.Context, db *sql.DB, now time.Time, lease time.Duration) (Message, bool, error) {
	var msg Message
	var payload string
	var runs int
	err := db.QueryRowContext(ctx, `
		UPDATE queue_messages
		SET run_at = @lease_end, runs = runs + 1
		WHERE id = (
			SELECT id FROM queue_messages
			WHERE dead_at IS NULL AND run_at <= @now
			ORDER BY run_at, id
			LIMIT 1
		)
		RETURNING id, type, payload, runs, created_at`,
		sql.Named("now", database.FormatTime(now)),
		sql.Named("lease_end", database.FormatTime(now.Add(lease))),
	).Scan(&msg.ID, &msg.Type, &payload, &runs, database.ScanTime(&msg.CreatedAt))
	if errors.Is(err, sql.ErrNoRows) {
		return Message{}, false, nil
	}
	if err != nil {
		return Message{}, false, err
	}
	msg.Payload = json.RawMessage(payload)
	msg.Retries = runs - 1
	return msg, true, nil
}

// store writes the result of a run of the message id:
//   - done: it deletes the message.
//   - stopped: the message is due at once, and the run does not count.
//   - dead: the message keeps dead_at and the error.
//   - failed: the message is due again after the delay.
func store(ctx context.Context, db *sql.DB, id int64, r result, now time.Time) error {
	var err error
	switch {
	case r.err == nil:
		_, err = db.ExecContext(ctx, "DELETE FROM queue_messages WHERE id = @id", sql.Named("id", id))
	case r.stopped:
		_, err = db.ExecContext(ctx, `
			UPDATE queue_messages SET run_at = @now, runs = runs - 1 WHERE id = @id`,
			sql.Named("id", id),
			sql.Named("now", database.FormatTime(now)))
	case r.dead:
		_, err = db.ExecContext(ctx, `
			UPDATE queue_messages SET dead_at = @now, last_error = @error WHERE id = @id`,
			sql.Named("id", id),
			sql.Named("now", database.FormatTime(now)),
			sql.Named("error", errorText(r.err)))
	default:
		_, err = db.ExecContext(ctx, `
			UPDATE queue_messages SET run_at = @run_at, last_error = @error WHERE id = @id`,
			sql.Named("id", id),
			sql.Named("run_at", database.FormatTime(now.Add(r.delay))),
			sql.Named("error", errorText(r.err)))
	}
	return err
}

// sendSlot records slot as the last slot of typ and sends the message, in
// one transaction. The upsert changes the row only for a newer slot, so
// each slot goes out once, also when two processes share the database.
// The message is due at now. It returns true when it sent a message.
func sendSlot(ctx context.Context, db *sql.DB, typ string, slot, now time.Time, payload []byte) (bool, error) {
	claimed := false
	err := database.WithTx(ctx, db, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `
			INSERT INTO queue_schedules (type, last_slot) VALUES (@type, @slot)
			ON CONFLICT (type) DO UPDATE SET last_slot = excluded.last_slot
			WHERE queue_schedules.last_slot < excluded.last_slot`,
			sql.Named("type", typ),
			sql.Named("slot", database.FormatTime(slot)))
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil || n == 0 {
			return err
		}
		claimed = true
		_, err = tx.ExecContext(ctx, `
			INSERT INTO queue_messages (type, payload, run_at) VALUES (@type, @payload, @run_at)`,
			sql.Named("type", typ),
			sql.Named("payload", string(payload)),
			sql.Named("run_at", database.FormatTime(now)))
		return err
	})
	return claimed && err == nil, err
}

// purgeDead deletes the dead letters that died before cutoff.
func purgeDead(ctx context.Context, db *sql.DB, cutoff time.Time) error {
	_, err := db.ExecContext(ctx,
		"DELETE FROM queue_messages WHERE dead_at < @cutoff",
		sql.Named("cutoff", database.FormatTime(cutoff)))
	return err
}
