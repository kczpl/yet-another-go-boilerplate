package app_test

import (
	"database/sql"
	"testing"
	"time"

	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/database"
)

const (
	driverModule = "modernc.org/sqlite"
	driverPrefix = "sqlite"
)

// seedNotes inserts seededNotes notes for the user and returns the cursor
// of row 9,000, so the run can measure a deep page. SQLite has no
// generate_series, so a recursive CTE counts the rows. The ids have the
// form of a UUID, because the cursor of the HTTP layer checks it.
func seedNotes(t *testing.T, db *sql.DB, email string) string {
	t.Helper()
	_, err := db.ExecContext(t.Context(), `
		WITH RECURSIVE seq(g) AS (SELECT 1 UNION ALL SELECT g + 1 FROM seq WHERE g < @count)
		INSERT INTO notes (id, user_id, text, created_at)
		SELECT printf('%08x-0000-7000-8000-%012x', g, g), u.id, 'Seeded note ' || g,
		       strftime('%Y-%m-%dT%H:%M:%fZ', 'now', '-' || g || ' seconds')
		FROM users u, seq
		WHERE u.email = @email`, sql.Named("count", seededNotes), sql.Named("email", email))
	if err != nil {
		t.Fatalf("seeding notes: %v", err)
	}
	var createdAt time.Time
	var id string
	err = db.QueryRowContext(t.Context(), `
		SELECT n.created_at, n.id FROM notes n JOIN users u ON u.id = n.user_id
		WHERE u.email = @email
		ORDER BY n.created_at DESC, n.id DESC
		LIMIT 1 OFFSET 9000`, sql.Named("email", email)).Scan(database.ScanTime(&createdAt), &id)
	if err != nil {
		t.Fatalf("reading the deep cursor: %v", err)
	}
	return createdAt.UTC().Format(time.RFC3339Nano) + "_" + id
}

// The foreign key makes the second write fail after the password update.
func blockSessionDelete(t *testing.T, db *sql.DB) {
	t.Helper()
	_, err := db.ExecContext(t.Context(), `
		CREATE TABLE held_sessions (
			token_hash TEXT PRIMARY KEY REFERENCES sessions(token_hash) ON DELETE RESTRICT
		)`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), "INSERT INTO held_sessions SELECT token_hash FROM sessions"); err != nil {
		t.Fatal(err)
	}
}
