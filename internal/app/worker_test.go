package app_test

import (
	"io"
	"strings"
	"testing"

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
	db := testdb.New(t)
	_, err := db.ExecContext(t.Context(), `
		INSERT INTO users (id, email, name, password_hash)
		VALUES ('0193a4b8-0000-7000-8000-000000000001', 'worker@example.com', 'Worker Test', 'x');
		INSERT INTO sessions (token_hash, user_id, expires_at) VALUES
			(printf('%064x', 1), '0193a4b8-0000-7000-8000-000000000001', strftime('%Y-%m-%dT%H:%M:%fZ', 'now', '-1 hour')),
			(printf('%064x', 2), '0193a4b8-0000-7000-8000-000000000001', strftime('%Y-%m-%dT%H:%M:%fZ', 'now', '+1 hour'));`)
	if err != nil {
		t.Fatalf("seeding sessions: %v", err)
	}
	cfg := config.Load(func(string) string { return "" })
	w := app.NewWorker(logging.New(io.Discard, cfg.LogLevel, logging.JSON), cfg, db, nil)

	handled, err := w.RunDue(t.Context())
	if err != nil {
		t.Fatalf("RunDue: %v", err)
	}
	if handled != 1 {
		t.Fatalf("RunDue handled %d messages, want the one cleanup", handled)
	}
	var left int
	if err := db.QueryRowContext(t.Context(), "SELECT count(*) FROM queue_messages").Scan(&left); err != nil || left != 0 {
		t.Fatalf("messages left = %d, %v; want 0: a done message is deleted, and no dead letter stays", left, err)
	}
	var token string
	if err := db.QueryRowContext(t.Context(), "SELECT group_concat(token_hash) FROM sessions").Scan(&token); err != nil {
		t.Fatalf("reading sessions: %v", err)
	}
	if token != strings.Repeat("0", 63)+"2" {
		t.Errorf("sessions left = %q, want only the live session", token)
	}
	// The slot of this hour is spent.
	if handled, err := w.RunDue(t.Context()); err != nil || handled != 0 {
		t.Errorf("second RunDue handled %d messages, %v; want 0", handled, err)
	}
}
