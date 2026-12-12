package app_test

import (
	"errors"
	"strings"
	"testing"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/kczpl/yet-another-go-boilerplate/internal/testdb"
)

// TestSchemaChecks writes directly to the database. A service must not
// hide a missing constraint from this test.
func TestSchemaChecks(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx := t.Context()
	_, err := db.ExecContext(ctx, `
		INSERT INTO users (id, email, name, password_hash) VALUES ('0190a7e0-0000-7000-8000-000000000001', 'a@example.com', 'A', 'x');
		INSERT INTO notes (id, user_id, text) SELECT '0190a7e0-0000-7000-8000-000000000002', id, 'note' FROM users;
		INSERT INTO sessions (token_hash, user_id, expires_at) SELECT printf('%064x', 1), id, created_at FROM users`)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		query string
		value string
	}{
		{"UPDATE users SET id = ?", "0190a7e0-0000-4000-8000-000000000000"},
		{"UPDATE notes SET id = ?", "0190a7e0-0000-7000-0000-000000000000"},
		{"UPDATE notes SET id = ?", "0190a7e0-0000-7000-8000-00000000000-"},
		{"UPDATE notes SET id = ?", "0190A7E0-0000-7000-8000-000000000000"},
		{"UPDATE notes SET text = ?", "text\x00hidden"},
		{"UPDATE notes SET created_at = ?", "2026-02-30T00:00:00.000Z"},
		{"UPDATE notes SET updated_at = ?", "2026-02-01T00:00:00Z"},
		{"UPDATE users SET name = ?", " \t\n"},
		{"UPDATE users SET password_hash = ?", ""},
		{"UPDATE users SET email = ?", strings.Repeat("ą", 126) + "@ab"},
		{"UPDATE notes SET text = ?", " \t\n"},
		{"UPDATE notes SET text = ?", strings.Repeat("ą", 10001)},
		{"UPDATE sessions SET token_hash = ?", "ab"},
		{"UPDATE sessions SET token_hash = ?", strings.Repeat("g", 64)},
		{"UPDATE sessions SET expires_at = ?", "infinity"},
	} {
		_, err := db.ExecContext(ctx, tt.query, tt.value)
		if e, ok := errors.AsType[*sqlite.Error](err); !ok || e.Code() != sqlite3.SQLITE_CONSTRAINT_CHECK {
			t.Errorf("%s: got %v, want a CHECK violation", tt.query, err)
		}
	}
	if _, err := db.ExecContext(ctx, "DELETE FROM users"); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := db.QueryRowContext(ctx, "SELECT (SELECT count(*) FROM notes) + (SELECT count(*) FROM sessions)").Scan(&left); err != nil || left != 0 {
		t.Errorf("rows after owner deletion = %d, %v, want 0", left, err)
	}
}
