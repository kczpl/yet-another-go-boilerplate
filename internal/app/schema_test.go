package app_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/kczpl/yet-another-go-boilerplate/internal/testdb"
)

// TestSchemaChecks writes directly to the database. A service must not
// hide a missing constraint from this test.
func TestSchemaChecks(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := t.Context()
	_, err := db.Exec(ctx, `
		INSERT INTO users (email, name, password_hash) VALUES ('a@example.com', 'A', 'x');
		INSERT INTO notes (user_id, text) SELECT id, 'note' FROM users;
		INSERT INTO sessions (token_hash, user_id, expires_at) SELECT repeat('a', 64), id, now() FROM users`)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		query string
		value string
	}{
		{"UPDATE users SET id = $1", "0190a7e0-0000-4000-8000-000000000000"},
		{"UPDATE notes SET id = $1", "0190a7e0-0000-7000-0000-000000000000"},
		{"UPDATE users SET name = $1", " \t\n"},
		{"UPDATE users SET password_hash = $1", ""},
		{"UPDATE users SET email = $1", strings.Repeat("ą", 126) + "@ab"},
		{"UPDATE notes SET text = $1", " \t\n"},
		{"UPDATE notes SET text = $1", strings.Repeat("ą", 10001)},
		{"UPDATE sessions SET token_hash = $1", "ab"},
		{"UPDATE sessions SET token_hash = $1", strings.Repeat("g", 64)},
		{"UPDATE sessions SET expires_at = $1::text::timestamptz", "infinity"},
	} {
		_, err := db.Exec(ctx, tt.query, tt.value)
		if pgErr, ok := errors.AsType[*pgconn.PgError](err); !ok || pgErr.Code != "23514" {
			t.Errorf("%s: got %v, want a CHECK violation", tt.query, err)
		}
	}
	if _, err := db.Exec(ctx, "DELETE FROM users"); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := db.QueryRow(ctx, "SELECT (SELECT count(*) FROM notes) + (SELECT count(*) FROM sessions)").Scan(&left); err != nil || left != 0 {
		t.Errorf("rows after owner deletion = %d, %v, want 0", left, err)
	}
}
