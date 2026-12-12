package auth_test

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func seedExpiredSessions(t *testing.T, db *pgxpool.Pool, other string) {
	t.Helper()
	_, err := db.Exec(t.Context(), `INSERT INTO sessions (token_hash, user_id, expires_at) SELECT lpad(n::text, 64, '0'), $1, now() - interval '1 hour' FROM generate_series(1, 1005) n`, other)
	if err != nil {
		t.Fatalf("seeding expired sessions: %v", err)
	}
}

func countExpired(t *testing.T, db *pgxpool.Pool) int {
	t.Helper()
	var expired int
	if err := db.QueryRow(t.Context(), "SELECT count(*) FROM sessions WHERE expires_at <= now()").Scan(&expired); err != nil {
		t.Fatalf("counting expired sessions: %v", err)
	}
	return expired
}

func countSessions(t *testing.T, db *pgxpool.Pool, owner string) int {
	t.Helper()
	var count int
	if err := db.QueryRow(t.Context(), "SELECT count(*) FROM sessions WHERE user_id = $1", owner).Scan(&count); err != nil {
		t.Fatalf("counting sessions: %v", err)
	}
	return count
}
