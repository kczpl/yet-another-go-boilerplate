package auth_test

import (
	"database/sql"
	"testing"
)

func seedExpiredSessions(t *testing.T, db *sql.DB, other string) {
	t.Helper()
	_, err := db.ExecContext(t.Context(), `
		WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 1005)
		INSERT INTO sessions (token_hash, user_id, expires_at)
		SELECT printf('%064x', i), @user_id, strftime('%Y-%m-%dT%H:%M:%fZ', 'now', '-1 hour') FROM n`,
		sql.Named("user_id", other))
	if err != nil {
		t.Fatalf("seeding expired sessions: %v", err)
	}
}

func countExpired(t *testing.T, db *sql.DB) int {
	t.Helper()
	var expired int
	if err := db.QueryRowContext(t.Context(), "SELECT count(*) FROM sessions WHERE expires_at <= strftime('%Y-%m-%dT%H:%M:%fZ', 'now')").Scan(&expired); err != nil {
		t.Fatalf("counting expired sessions: %v", err)
	}
	return expired
}

func countSessions(t *testing.T, db *sql.DB, owner string) int {
	t.Helper()
	var count int
	if err := db.QueryRowContext(t.Context(), "SELECT count(*) FROM sessions WHERE user_id = ?", owner).Scan(&count); err != nil {
		t.Fatalf("counting sessions: %v", err)
	}
	return count
}
