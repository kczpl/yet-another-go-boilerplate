package note_test

import (
	"database/sql"
	"strconv"
	"testing"
	"uuid"
)

// seedNotes inserts n notes of userID directly. All of them get the same
// createdAt.
func seedNotes(t *testing.T, db *sql.DB, userID string, n int, createdAt string) {
	t.Helper()
	for i := range n {
		_, err := db.ExecContext(t.Context(), `
			INSERT INTO notes (id, user_id, text, created_at)
			VALUES (@id, @user_id, @text, @created_at)`,
			sql.Named("id", uuid.NewV7().String()),
			sql.Named("user_id", userID),
			sql.Named("text", strconv.Itoa(i)),
			sql.Named("created_at", createdAt))
		if err != nil {
			t.Fatalf("seeding notes: %v", err)
		}
	}
}
