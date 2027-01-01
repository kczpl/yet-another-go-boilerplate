package database_test

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/database"
	"github.com/kczpl/yet-another-go-boilerplate/internal/testdb"
)

// TestMigrateConcurrentAndLateFiles runs two migrators on two handles of
// one file, as two processes do, and then adds a file with an earlier
// name.
func TestMigrateConcurrentAndLateFiles(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "test.db")
	db := testdb.NewAt(t, path)
	other, err := database.Open(t.Context(), path, slog.New(slog.DiscardHandler), nil)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer other.Close()

	files := fstest.MapFS{"9002_create_probe.sql": {Data: []byte("CREATE TABLE migration_probe (id INTEGER PRIMARY KEY)")}}
	results := make(chan error, 2)
	for _, handle := range []*sql.DB{db, other} {
		go func() { results <- database.Migrate(t.Context(), handle, files) }()
	}
	for range 2 {
		if err := <-results; err != nil {
			t.Fatalf("parallel Migrate: %v", err)
		}
	}
	files["9001_late.sql"] = &fstest.MapFile{Data: []byte("INSERT INTO migration_probe VALUES (1)")}
	for range 2 {
		if err := database.Migrate(t.Context(), db, files); err != nil {
			t.Fatalf("Migrate with a late file: %v", err)
		}
	}
	if n := count(t, db, "SELECT count(*) FROM migration_probe"); n != 1 {
		t.Fatalf("late migration inserted %d rows, want 1", n)
	}
}

func TestMigrateRollsBackFailedFile(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	files := fstest.MapFS{"9001_failure.sql": {Data: []byte("CREATE TABLE rollback_probe (id INTEGER); INSERT INTO missing_table VALUES (1);")}}
	if err := database.Migrate(t.Context(), db, files); err == nil {
		t.Fatal("failed migration succeeded")
	}
	if n := count(t, db, "SELECT count(*) FROM sqlite_schema WHERE name = 'rollback_probe'"); n != 0 {
		t.Fatal("failed migration left its table behind")
	}
	if n := count(t, db, "SELECT count(*) FROM schema_migrations WHERE filename = '9001_failure.sql'"); n != 0 {
		t.Fatal("failed migration was recorded as applied")
	}
	files["9001_failure.sql"] = &fstest.MapFile{Data: []byte("CREATE TABLE rollback_probe (id INTEGER)")}
	if err := database.Migrate(t.Context(), db, files); err != nil {
		t.Fatalf("retry: %v", err)
	}
}

// TestMigrateRebuildKeepsTheChildRows builds the users table again, as a
// migration must do to change a constraint. The notes of the users stay,
// and the pool still enforces foreign keys after the migration.
func TestMigrateRebuildKeepsTheChildRows(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	exec(t, db, "INSERT INTO users (id, email, name, password_hash) VALUES ('0190a7e0-0000-7000-8000-000000000001', 'a@example.com', 'A', 'x')")
	exec(t, db, "INSERT INTO notes (id, user_id, text) VALUES ('0190a7e0-0000-7000-8000-000000000002', '0190a7e0-0000-7000-8000-000000000001', 'note')")
	files := fstest.MapFS{"9001_rebuild_users.sql": {Data: []byte(`
		CREATE TABLE users_new (
			id            TEXT PRIMARY KEY NOT NULL,
			email         TEXT NOT NULL CHECK (length(email) BETWEEN 3 AND 254),
			name          TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
			password_hash TEXT NOT NULL,
			created_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now')),
			updated_at    TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
		) STRICT;
		INSERT INTO users_new SELECT * FROM users;
		DROP TABLE users;
		ALTER TABLE users_new RENAME TO users;
		CREATE UNIQUE INDEX users_email_idx ON users (lower(email));`)}}
	if err := database.Migrate(t.Context(), db, files); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	if n := count(t, db, "SELECT count(*) FROM notes"); n != 1 {
		t.Fatalf("notes = %d, want 1: the rebuild deleted the child rows", n)
	}
	wantForeignKeysOn(t, db)
}

func TestMigrateRejectsABrokenForeignKey(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	files := fstest.MapFS{"9001_orphan.sql": {Data: []byte("INSERT INTO notes (id, user_id, text) VALUES ('0190a7e0-0000-7000-8000-000000000002', '0190a7e0-0000-7000-8000-000000000004', 'note')")}}
	err := database.Migrate(t.Context(), db, files)
	if err == nil || !strings.Contains(err.Error(), "refers to a missing row of users") {
		t.Fatalf("Migrate = %v, want a foreign key error", err)
	}
	if n := count(t, db, "SELECT count(*) FROM notes"); n != 0 {
		t.Fatalf("notes = %d, want 0 after the rollback", n)
	}
}

func TestMigrateCancellation(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx, cancel := context.WithCancel(t.Context())
	files := fstest.MapFS{"9001_cancel.sql": {Data: []byte("CREATE TABLE cancel_probe (id INTEGER)")}}
	fsys := cancelFS{MapFS: files, cancel: cancel}
	if err := database.Migrate(ctx, db, fsys); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context cancellation", err)
	}
	wantForeignKeysOn(t, db)
	// The canceled transaction released the write lock.
	if err := database.Migrate(t.Context(), db, files); err != nil {
		t.Fatalf("Migrate after the cancellation: %v", err)
	}
	if n := count(t, db, "SELECT count(*) FROM schema_migrations WHERE filename = '9001_cancel.sql'"); n != 1 {
		t.Fatalf("records = %d, want 1", n)
	}
}

// wantForeignKeysOn checks that each connection of the pool enforces
// foreign keys. It takes 3 connections at once, so the check also sees
// the connection of the migrator if it went back to the pool.
func wantForeignKeysOn(t *testing.T, db *sql.DB) {
	t.Helper()
	for range 3 {
		conn, err := db.Conn(t.Context())
		if err != nil {
			t.Fatalf("Conn: %v", err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		var on int
		if err := conn.QueryRowContext(t.Context(), "PRAGMA foreign_keys").Scan(&on); err != nil || on != 1 {
			t.Fatalf("foreign_keys = %d, %v; want 1 after Migrate", on, err)
		}
	}
}

type cancelFS struct {
	fstest.MapFS
	cancel context.CancelFunc
}

func (f cancelFS) ReadFile(name string) ([]byte, error) {
	f.cancel()
	return f.MapFS.ReadFile(name)
}

func TestMigrateKeepsEarlierFilesAndResumes(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	files := fstest.MapFS{
		"9001_first.sql":  {Data: []byte("CREATE TABLE probe (id INTEGER PRIMARY KEY); INSERT INTO probe VALUES(1)")},
		"9002_second.sql": {Data: []byte("INSERT INTO probe VALUES(2); INSERT INTO missing VALUES(3)")},
	}
	if err := database.Migrate(t.Context(), db, files); err == nil {
		t.Fatal("broken second migration succeeded")
	}
	if count(t, db, "SELECT count(*) FROM probe") != 1 || count(t, db, "SELECT count(*) FROM schema_migrations WHERE filename IN ('9001_first.sql', '9002_second.sql')") != 1 {
		t.Fatal("expected only the first file to commit")
	}
	files["9002_second.sql"].Data = []byte("INSERT INTO probe VALUES(2)")
	for range 2 {
		if err := database.Migrate(t.Context(), db, files); err != nil {
			t.Fatal(err)
		}
	}
	if count(t, db, "SELECT count(*) FROM probe") != 2 {
		t.Fatal("retry must apply the corrected file once")
	}
}
