package user_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

func setUpdateTime(t *testing.T, db *pgxpool.Pool, id string, at time.Time) {
	t.Helper()
	if _, err := db.Exec(t.Context(), "UPDATE users SET updated_at = $1 WHERE id = $2", at, id); err != nil {
		t.Fatalf("setting updated_at: %v", err)
	}
}
