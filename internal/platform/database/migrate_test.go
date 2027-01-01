package database_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/database"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/logging"
	"github.com/kczpl/yet-another-go-boilerplate/internal/testdb"
)

func TestMigrateConcurrentAndLateFiles(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	files := fstest.MapFS{"9002_create_probe.sql": {Data: []byte("CREATE TABLE migration_probe (id integer PRIMARY KEY)")}}
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- database.Migrate(t.Context(), pool, files) }()
	}
	for range 2 {
		if err := <-results; err != nil {
			t.Fatalf("parallel Migrate: %v", err)
		}
	}
	files["9001_late.sql"] = &fstest.MapFile{Data: []byte("INSERT INTO migration_probe VALUES (1)")}
	for range 2 {
		if err := database.Migrate(t.Context(), pool, files); err != nil {
			t.Fatalf("Migrate with a late file: %v", err)
		}
	}
	var count int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM migration_probe").Scan(&count); err != nil {
		t.Fatalf("counting probe rows: %v", err)
	}
	if count != 1 {
		t.Fatalf("late migration inserted %d rows, want 1", count)
	}
}

func TestMigrateRollsBackFailedFile(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	files := fstest.MapFS{"9001_failure.sql": {Data: []byte("CREATE TABLE rollback_probe (id integer); SELECT 1 / 0;")}}
	if err := database.Migrate(t.Context(), pool, files); err == nil {
		t.Fatal("failed migration succeeded")
	}
	var absent bool
	if err := pool.QueryRow(t.Context(), "SELECT to_regclass('rollback_probe') IS NULL").Scan(&absent); err != nil {
		t.Fatalf("checking the probe table: %v", err)
	}
	if !absent {
		t.Fatal("failed migration left its table behind")
	}
	var count int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM schema_migrations WHERE filename = '9001_failure.sql'").Scan(&count); err != nil {
		t.Fatalf("counting applied files: %v", err)
	}
	if count != 0 {
		t.Fatal("failed migration was recorded as applied")
	}
	files["9001_failure.sql"] = &fstest.MapFile{Data: []byte("CREATE TABLE rollback_probe (id integer)")}
	if err := database.Migrate(t.Context(), pool, files); err != nil {
		t.Fatalf("retry: %v", err)
	}
}

func TestMigrateIgnoresStatementTimeout(t *testing.T) {
	t.Parallel()
	base := testdb.New(t).Config().ConnString()
	logger := logging.New(io.Discard, slog.LevelInfo, logging.JSON)
	pool, err := database.Connect(t.Context(), withParam(t, base, "statement_timeout", "50ms"), logger, nil)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(pool.Close)

	files := fstest.MapFS{"9001_slow.sql": {Data: []byte("SELECT pg_sleep(0.2)")}}
	if err := database.Migrate(t.Context(), pool, files); err != nil {
		t.Fatalf("slow migration: %v, want no statement timeout", err)
	}
	// The exemption must not leak into the pool.
	if _, err := pool.Exec(t.Context(), "SELECT pg_sleep(0.2)"); err == nil {
		t.Fatal("a slow query after Migrate passed the statement timeout")
	}
}

func TestMigrateCancellationReleasesLock(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	ctx, cancel := context.WithCancel(t.Context())
	files := fstest.MapFS{"9001_cancel.sql": {Data: []byte("SELECT 1")}}
	fsys := cancelFS{MapFS: files, cancel: cancel}
	if err := database.Migrate(ctx, pool, fsys); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context cancellation", err)
	}
	if err := database.Migrate(t.Context(), pool, files); err != nil {
		t.Fatalf("Migrate after the cancellation: %v", err)
	}
	var locks int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`).Scan(&locks); err != nil {
		t.Fatalf("counting advisory locks: %v", err)
	}
	if locks != 0 {
		t.Fatalf("migration retained %d advisory locks", locks)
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

func TestCheckMigrationsReadsEveryFilename(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	files := fstest.MapFS{"9002_probe.sql": {Data: []byte("SELECT 1")}}
	if err := database.Migrate(t.Context(), pool, files); err != nil {
		t.Fatal(err)
	}
	files["9001_late.sql"] = &fstest.MapFile{Data: []byte("SELECT 1")}
	for range 2 {
		if err := database.CheckMigrations(t.Context(), pool, files); err == nil || !strings.Contains(err.Error(), "9001_late.sql") {
			t.Fatalf("missing migration: %v", err)
		}
	}
	if err := database.Migrate(t.Context(), pool, files); err != nil {
		t.Fatal(err)
	}
	delete(files, "9002_probe.sql")
	if err := database.CheckMigrations(t.Context(), pool, files); err != nil {
		t.Fatalf("older binary: %v", err)
	}
	if _, err := pool.Exec(t.Context(), "DROP TABLE schema_migrations"); err != nil {
		t.Fatal(err)
	}
	if err := database.CheckMigrations(t.Context(), pool, files); err == nil {
		t.Fatal("missing ledger accepted")
	}
}
