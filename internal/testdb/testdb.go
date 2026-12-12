// Package testdb gives each test its own SQLite database.
//
// New creates a database file in the temporary directory of the test and
// applies the migrations. The test owns the file and can commit freely;
// t.Parallel() is safe. The tests need no server and no Docker.
package testdb

import (
	"context"
	"database/sql"
	"log/slog"
	"path/filepath"
	"testing"
	"time"
	"uuid"

	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/database"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/metrics"
	"github.com/kczpl/yet-another-go-boilerplate/migrations"
)

// New returns a fresh, fully migrated database. Only this test owns it.
// It uses database.Open, so tests get the production settings, for
// example foreign_keys and busy_timeout.
func New(t *testing.T) *sql.DB {
	t.Helper()
	return NewAt(t, filepath.Join(t.TempDir(), "test.db"))
}

// NewAt is New with the path of the file. A test that opens the file a
// second time, for example through cmd/api, uses it.
func NewAt(t *testing.T, path string) *sql.DB {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	db, err := database.Open(ctx, path, slog.New(slog.DiscardHandler), nil)
	if err != nil {
		t.Fatalf("opening test database: %v", err)
	}
	// Cleanup runs in reverse order, so the file closes before the
	// temporary directory goes away.
	t.Cleanup(func() { _ = db.Close() })
	if err := database.Migrate(ctx, db, migrations.FS); err != nil {
		t.Fatalf("migrating test database: %v", err)
	}
	return db
}

// NewObserved traces the queries of a test after the migrations.
func NewObserved(t *testing.T, logger *slog.Logger, reg *metrics.Registry) *sql.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	Close(t, NewAt(t, path))
	db, err := database.Open(t.Context(), path, logger, reg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { Close(t, db) })
	return db
}

// Close disconnects the test database to simulate an outage.
func Close(t *testing.T, db *sql.DB) {
	t.Helper()
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

// SeedUser inserts an owner for a test and returns the user id.
func SeedUser(t *testing.T, db *sql.DB) string {
	t.Helper()
	// A random id and email let one test seed many users.
	id := uuid.NewV7().String()
	_, err := db.ExecContext(t.Context(), `
		INSERT INTO users (id, email, name, password_hash)
		VALUES (@id, @id || '@example.com', 'Test User', 'x')`,
		sql.Named("id", id))
	if err != nil {
		t.Fatalf("seeding user: %v", err)
	}
	return id
}
