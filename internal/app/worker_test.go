package app_test

import (
	"io"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/kczpl/yet-another-go-boilerplate/internal/app"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/config"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/logging"
	"github.com/kczpl/yet-another-go-boilerplate/internal/testdb"
)

// TestWorkerDeletesExpiredSessions runs the worker as cmd/api wires it.
// The hourly schedule sends the session cleanup, the auth handler runs
// it, and the cleanup keeps the live session.
func TestWorkerDeletesExpiredSessions(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	_, err := pool.Exec(t.Context(), `
		WITH u AS (
			INSERT INTO users (email, name, password_hash)
			VALUES ('worker@example.com', 'Worker Test', 'x')
			RETURNING id
		)
		INSERT INTO sessions (token_hash, user_id, expires_at)
		SELECT repeat('a', 64), id, now() - interval '1 hour' FROM u
		UNION ALL
		SELECT repeat('b', 64), id, now() + interval '1 hour' FROM u`)
	if err != nil {
		t.Fatalf("seeding sessions: %v", err)
	}
	cfg := config.Load(func(string) string { return "" })
	w := app.NewWorker(logging.New(io.Discard, cfg.LogLevel, logging.JSON), cfg, pool, nil)

	handled, err := w.RunDue(t.Context())
	if err != nil {
		t.Fatalf("RunDue: %v", err)
	}
	if handled != 1 {
		t.Fatalf("RunDue handled %d messages, want the one cleanup", handled)
	}
	var messages int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM queue_messages").Scan(&messages); err != nil || messages != 0 {
		t.Fatalf("messages left = %d, %v; want 0: a done message is deleted, and no dead letter stays", messages, err)
	}
	rows, _ := pool.Query(t.Context(), "SELECT token_hash FROM sessions")
	left, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatalf("reading sessions: %v", err)
	}
	if len(left) != 1 || left[0] != strings.Repeat("b", 64) {
		t.Errorf("sessions left = %v, want only the live session", left)
	}
	// The slot of this hour is spent.
	if handled, err := w.RunDue(t.Context()); err != nil || handled != 0 {
		t.Errorf("second RunDue handled %d messages, %v; want 0", handled, err)
	}
}
