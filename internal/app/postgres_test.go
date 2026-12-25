package app_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	driverModule = "github.com/jackc/pgx/v5"
	driverPrefix = "postgres"
)

// seedNotes inserts seededNotes notes for the user and returns the cursor
// of row 9,000, so the run can measure a deep page.
func seedNotes(t *testing.T, pool *pgxpool.Pool, email string) string {
	t.Helper()
	args := pgx.NamedArgs{"email": email, "count": seededNotes}
	_, err := pool.Exec(t.Context(), `
		INSERT INTO notes (user_id, text, created_at)
		SELECT u.id, 'Seeded note ' || g, now() - g * interval '1 second'
		FROM users u, generate_series(1, @count) AS g
		WHERE u.email = @email`, args)
	if err != nil {
		t.Fatalf("seeding notes: %v", err)
	}
	var createdAt time.Time
	var id string
	err = pool.QueryRow(t.Context(), `
		SELECT n.created_at, n.id FROM notes n JOIN users u ON u.id = n.user_id
		WHERE u.email = @email
		ORDER BY n.created_at DESC, n.id DESC
		OFFSET 9000 LIMIT 1`, args).Scan(&createdAt, &id)
	if err != nil {
		t.Fatalf("reading the deep cursor: %v", err)
	}
	return createdAt.UTC().Format(time.RFC3339Nano) + "_" + id
}

// The foreign key makes the second write fail after the password update.
func blockSessionDelete(t *testing.T, db *pgxpool.Pool) {
	t.Helper()
	_, err := db.Exec(t.Context(), `
		CREATE TABLE held_sessions (
			token_hash TEXT PRIMARY KEY REFERENCES sessions(token_hash) ON DELETE RESTRICT
		)`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(t.Context(), "INSERT INTO held_sessions SELECT token_hash FROM sessions"); err != nil {
		t.Fatal(err)
	}
}
