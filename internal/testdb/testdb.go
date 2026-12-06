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

	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/database"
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
