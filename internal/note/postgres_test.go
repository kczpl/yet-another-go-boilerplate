package note_test

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// seedNotes gives each note the same time to test the order by id.
func seedNotes(t *testing.T, db *pgxpool.Pool, userID string, n int, createdAt string) {
	t.Helper()
	_, err := db.Exec(t.Context(), `
		INSERT INTO notes (user_id, text, created_at)
		SELECT $1, i::text, $3::text::timestamptz FROM generate_series(1, $2::int) AS i`, userID, n, createdAt)
	if err != nil {
		t.Fatalf("seeding notes: %v", err)
	}
}
