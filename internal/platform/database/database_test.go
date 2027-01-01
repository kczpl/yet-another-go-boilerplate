package database_test

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/database"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/logging"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/metrics"
	"github.com/kczpl/yet-another-go-boilerplate/internal/testdb"
)

func TestOpenSetsThePragmasOnEachConnection(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	// Two connections at once: the pool must open a second one.
	var conns []*sql.Conn
	for range 2 {
		conn, err := db.Conn(t.Context())
		if err != nil {
			t.Fatalf("Conn: %v", err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		conns = append(conns, conn)
	}
	for i, conn := range conns {
		var foreignKeys, busyTimeout, walSizeLimit int
		var journalMode string
		if err := conn.QueryRowContext(t.Context(), "PRAGMA foreign_keys").Scan(&foreignKeys); err != nil {
			t.Fatalf("PRAGMA foreign_keys: %v", err)
		}
		if err := conn.QueryRowContext(t.Context(), "PRAGMA busy_timeout").Scan(&busyTimeout); err != nil {
			t.Fatalf("PRAGMA busy_timeout: %v", err)
		}
		if err := conn.QueryRowContext(t.Context(), "PRAGMA journal_mode").Scan(&journalMode); err != nil {
			t.Fatalf("PRAGMA journal_mode: %v", err)
		}
		if err := conn.QueryRowContext(t.Context(), "PRAGMA journal_size_limit").Scan(&walSizeLimit); err != nil {
			t.Fatalf("PRAGMA journal_size_limit: %v", err)
		}
		if foreignKeys != 1 || busyTimeout != 5000 || journalMode != "wal" || walSizeLimit != 64<<20 {
			t.Errorf("connection %d: foreign_keys=%d busy_timeout=%d journal_mode=%s journal_size_limit=%d, want 1, 5000, wal, %d",
				i, foreignKeys, busyTimeout, journalMode, walSizeLimit, 64<<20)
		}
	}
}

func TestOpenCreatesPrivateFiles(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "new", "dir")
	path := filepath.Join(dir, "app.db")
	db, err := database.Open(t.Context(), path, slog.New(slog.DiscardHandler), nil)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()
	// A write creates the -wal file.
	exec(t, db, "CREATE TABLE probe (id INTEGER) STRICT")
	wantMode(t, dir, 0o700|os.ModeDir)
	for _, name := range []string{path, path + "-wal", path + "-shm"} {
		wantMode(t, name, 0o600)
	}
}

func TestOpenRejectsABadPath(t *testing.T) {
	t.Parallel()
	for _, path := range []string{"", ":memory:", "file:app.db", filepath.Join(t.TempDir(), "app.db?mode=ro")} {
		if db, err := database.Open(t.Context(), path, slog.New(slog.DiscardHandler), nil); err == nil {
			_ = db.Close()
			t.Errorf("Open(%q) succeeded, want an error", path)
		}
	}
}

func TestForeignKeysCascade(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	exec(t, db, "INSERT INTO users (id, email, name, password_hash) VALUES ('0190a7e0-0000-7000-8000-000000000001', 'a@example.com', 'A', 'x')")
	exec(t, db, "INSERT INTO notes (id, user_id, text) VALUES ('0190a7e0-0000-7000-8000-000000000002', '0190a7e0-0000-7000-8000-000000000001', 'note')")
	if _, err := db.ExecContext(t.Context(), "INSERT INTO notes (id, user_id, text) VALUES ('0190a7e0-0000-7000-8000-000000000003', '0190a7e0-0000-7000-8000-000000000004', 'note')"); err == nil {
		t.Fatal("a note of a missing user was inserted")
	}
	exec(t, db, "DELETE FROM users WHERE id = '0190a7e0-0000-7000-8000-000000000001'")
	if n := count(t, db, "SELECT count(*) FROM notes"); n != 0 {
		t.Fatalf("notes left = %d, want 0 after the delete of the owner", n)
	}
}

func TestTimeTextSortsInTimeOrder(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	base := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	times := []time.Time{
		base.Add(1500 * time.Millisecond),
		base,
		base.Add(time.Millisecond),
		base.Add(-time.Hour).In(time.FixedZone("CET", 3600)),
		base.Add(10 * time.Millisecond),
	}
	exec(t, db, "CREATE TABLE probe (at TEXT NOT NULL) STRICT")
	for _, at := range times {
		exec(t, db, "INSERT INTO probe (at) VALUES (?)", database.FormatTime(at))
	}
	rows, err := db.QueryContext(t.Context(), "SELECT at FROM probe ORDER BY at")
	if err != nil {
		t.Fatalf("listing times: %v", err)
	}
	defer rows.Close()
	var got []time.Time
	for rows.Next() {
		var at time.Time
		if err := rows.Scan(database.ScanTime(&at)); err != nil {
			t.Fatalf("Scan: %v", err)
		}
		got = append(got, at)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	want := slices.SortedFunc(slices.Values(times), time.Time.Compare)
	if !slices.EqualFunc(got, want, time.Time.Equal) {
		t.Fatalf("times in text order = %v, want %v", got, want)
	}
}

func TestSQLClockUsesTheTimeLayout(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	var now time.Time
	before := time.Now().Add(-time.Second)
	err := db.QueryRowContext(t.Context(), "SELECT strftime('%Y-%m-%dT%H:%M:%fZ', 'now')").Scan(database.ScanTime(&now))
	if err != nil {
		t.Fatalf("reading the SQL clock: %v", err)
	}
	if now.Before(before) || now.After(time.Now().Add(time.Second)) {
		t.Fatalf("SQL clock = %v, want about %v", now, time.Now())
	}
}

func TestScanTimeRejectsAnotherForm(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	var at time.Time
	for _, query := range []string{"SELECT '2026-12-05 10:00:00'", "SELECT 1"} {
		if err := db.QueryRowContext(t.Context(), query).Scan(database.ScanTime(&at)); err == nil {
			t.Errorf("%s: Scan succeeded, want an error", query)
		}
	}
}

func TestWithTxRollsBackOnError(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	exec(t, db, "CREATE TABLE probe (id INTEGER) STRICT")
	boom := errors.New("boom")
	err := database.WithTx(t.Context(), db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(t.Context(), "INSERT INTO probe VALUES (1)"); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("WithTx = %v, want %v", err, boom)
	}
	if n := count(t, db, "SELECT count(*) FROM probe"); n != 0 {
		t.Fatalf("rows = %d, want 0 after the rollback", n)
	}
	err = database.WithTx(t.Context(), db, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(t.Context(), "INSERT INTO probe VALUES (1)")
		return err
	})
	if err != nil {
		t.Fatalf("WithTx: %v", err)
	}
	if n := count(t, db, "SELECT count(*) FROM probe"); n != 1 {
		t.Fatalf("rows = %d, want 1 after the commit", n)
	}
}

// In the deferred mode, a transaction starts as a reader. Two readers that
// then write can fail at once with SQLITE_BUSY, without a wait.
// _txlock=immediate makes the second writer wait for the first.
func TestWithTxSerializesTheWriters(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	exec(t, db, "CREATE TABLE counter (n INTEGER NOT NULL) STRICT")
	exec(t, db, "INSERT INTO counter VALUES (0)")
	const writers = 20
	errs := make(chan error, writers)
	for range writers {
		go func() {
			errs <- database.WithTx(t.Context(), db, func(tx *sql.Tx) error {
				var n int
				if err := tx.QueryRowContext(t.Context(), "SELECT n FROM counter").Scan(&n); err != nil {
					return err
				}
				_, err := tx.ExecContext(t.Context(), "UPDATE counter SET n = ?", n+1)
				return err
			})
		}()
	}
	for range writers {
		if err := <-errs; err != nil {
			t.Errorf("WithTx: %v", err)
		}
	}
	if n := count(t, db, "SELECT n FROM counter"); n != writers {
		t.Fatalf("counter = %d, want %d", n, writers)
	}
}

// SQLite has no statement timeout. The context is the only limit of a
// query, so the driver must stop the query when the context ends.
func TestQueryStopsWhenTheContextEnds(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		// The recursive query never ends by itself.
		done <- db.QueryRowContext(ctx, `
			WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n)
			SELECT count(*) FROM n`).Scan(new(int))
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("the endless query returned without an error")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the query did not stop when the context ended")
	}
}

func TestBackupWritesAPrivateCopy(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	exec(t, db, "CREATE TABLE probe (id INTEGER) STRICT")
	exec(t, db, "INSERT INTO probe VALUES (1)")
	// An existing directory that other users can read, as /var/backups.
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatalf("Chmod: %v", err)
	}
	path := filepath.Join(dir, "backup.db")
	if err := database.Backup(t.Context(), db, path); err != nil {
		t.Fatalf("Backup: %v", err)
	}
	wantMode(t, path, 0o600)
	copied, err := database.Open(t.Context(), path, slog.New(slog.DiscardHandler), nil)
	if err != nil {
		t.Fatalf("opening the backup: %v", err)
	}
	defer copied.Close()
	if n := count(t, copied, "SELECT count(*) FROM probe"); n != 1 {
		t.Fatalf("rows in the backup = %d, want 1", n)
	}

	// A second backup to the same file fails and keeps the first copy.
	if err := database.Backup(t.Context(), db, path); err == nil {
		t.Fatal("a backup over an existing file succeeded")
	}
	if n := count(t, copied, "SELECT count(*) FROM probe"); n != 1 {
		t.Fatalf("rows in the first backup = %d, want 1", n)
	}
}

func TestBackupRemovesTheFileAfterAFailure(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	path := filepath.Join(t.TempDir(), "backup.db")
	if err := database.Backup(ctx, db, path); !errors.Is(err, context.Canceled) {
		t.Fatalf("Backup = %v, want context cancellation", err)
	}
	// The file must not block a retry with the same name.
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the failed backup left its file: %v", err)
	}
	if err := database.Backup(t.Context(), db, path); err != nil {
		t.Fatalf("retry: %v", err)
	}
}

func wantMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if got := info.Mode(); got != want {
		t.Errorf("%s: mode %v, want %v", filepath.Base(path), got, want)
	}
}

func exec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.ExecContext(t.Context(), query, args...); err != nil {
		t.Fatalf("exec %q: %v", query, err)
	}
}

func count(t *testing.T, db *sql.DB, query string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(t.Context(), query, args...).Scan(&n); err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	return n
}

type logBuffer struct {
	mu   sync.Mutex
	text strings.Builder
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.text.Write(p)
}

func (b *logBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.text.String()
}

// TestTracerWarnsAboutAWaitForTheWriteLock checks the tracer on the most
// common slow part of SQLite: a transaction waits at BEGIN IMMEDIATE while
// another transaction holds the write lock. It also checks the query
// metrics and the query count of the logging.Stats of a request.
func TestTracerWarnsAboutAWaitForTheWriteLock(t *testing.T) {
	t.Parallel()
	var out logBuffer
	reg := metrics.New()
	path := filepath.Join(t.TempDir(), "test.db")
	testdb.NewAt(t, path)
	db, err := database.Open(t.Context(), path, logging.New(&out, slog.LevelInfo, logging.JSON), reg)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	holder, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatalf("BeginTx: %v", err)
	}
	defer func() { _ = holder.Rollback() }()
	// Open the second connection before the timer starts. The tracer
	// measures the wait at BEGIN only after the driver opens the file.
	if err := db.PingContext(t.Context()); err != nil {
		t.Fatalf("opening the second connection: %v", err)
	}
	ctx, stats := logging.WithStats(logging.WithAttrs(t.Context(), slog.String("request_id", "req-slow")))
	release := time.AfterFunc(200*time.Millisecond, func() { _ = holder.Rollback() })
	defer release.Stop()
	err = database.WithTx(ctx, db, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "SELECT 1")
		return err
	})
	if err != nil {
		t.Fatalf("WithTx: %v", err)
	}

	if n, took := stats.Queries(); n != 2 || took < 100*time.Millisecond {
		t.Errorf("stats = %d queries in %s, want BEGIN and SELECT in at least 100ms", n, took)
	}
	if got := reg.Value("db_slow_queries_total"); got != 1 {
		t.Errorf("db_slow_queries_total = %v, want 1", got)
	}
	if got := reg.Value("db_pool_max_conns"); got < 1 {
		t.Errorf("db_pool_max_conns = %v, want a positive value", got)
	}
	output := out.String()
	for _, want := range []string{`"msg":"slow query"`, `"sql":"BEGIN IMMEDIATE"`, `"request_id":"req-slow"`, `"duration_ms":`} {
		if !strings.Contains(output, want) {
			t.Errorf("log has no %s:\n%s", want, output)
		}
	}
	if strings.Contains(output, `"sql":"SELECT 1"`) {
		t.Error("a fast query has a record at level INFO")
	}
}

// TestQueryLogsOmitPrivateData checks that the debug record of a query has
// its SQL text and its request id, but never its arguments.
func TestQueryLogsOmitPrivateData(t *testing.T) {
	t.Parallel()
	var out logBuffer
	path := filepath.Join(t.TempDir(), "test.db")
	testdb.NewAt(t, path)
	db, err := database.Open(t.Context(), path, logging.New(&out, slog.LevelDebug, logging.JSON), nil)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	ctx := logging.WithAttrs(t.Context(), slog.String("request_id", "trace-123"))
	if _, err := db.ExecContext(ctx, "SELECT @secret", sql.Named("secret", "private-value")); err != nil {
		t.Fatalf("query: %v", err)
	}
	output := out.String()
	if strings.Contains(output, "private-value") {
		t.Errorf("the log contains an argument:\n%s", output)
	}
	for _, want := range []string{`"msg":"query"`, `"sql":"SELECT @secret"`, `"request_id":"trace-123"`} {
		if !strings.Contains(output, want) {
			t.Errorf("log has no %s:\n%s", want, output)
		}
	}
}

func TestWithTxReleasesWriterAfterPanic(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	exec(t, db, "CREATE TABLE probe (id INTEGER PRIMARY KEY) STRICT")
	func() {
		defer func() {
			if got := recover(); got != "stop" {
				t.Fatalf("panic = %v, want stop", got)
			}
		}()
		err := database.WithTx(t.Context(), db, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(t.Context(), "INSERT INTO probe VALUES (1)"); err != nil {
				return err
			}
			panic("stop")
		})
		t.Fatalf("WithTx returned %v", err)
	}()
	if n := db.Stats().InUse; n != 0 {
		t.Fatalf("connections in use after panic = %d, want 0", n)
	}
	exec(t, db, "INSERT INTO probe VALUES (1)")
}

func TestTracerCountsALateRowErrorOnce(t *testing.T) {
	t.Parallel()
	reg := metrics.New()
	db, err := database.Open(t.Context(), filepath.Join(t.TempDir(), "rows.db"), slog.New(slog.DiscardHandler), reg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	exec(t, db, "CREATE TABLE probe (n INTEGER) STRICT")
	exec(t, db, "INSERT INTO probe VALUES (1), (-9223372036854775808)")
	ctx, stats := logging.WithStats(t.Context())
	before := reg.Value("db_query_duration_seconds")
	// The first row succeeds. The absolute value of the second number
	// does not fit in an integer.
	rows, err := db.QueryContext(ctx, "SELECT n, abs(n) FROM probe")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	types, err := rows.ColumnTypes()
	if err != nil || types[0].DatabaseTypeName() != "INTEGER" {
		t.Fatalf("column type information lost: %v, %v", types, err)
	}
	if !rows.Next() || rows.Next() || rows.Err() == nil {
		t.Fatalf("want one row and a query error, got %v", rows.Err())
	}
	if got := reg.Value("db_query_errors_total"); got != 1 {
		t.Errorf("query errors = %v, want 1", got)
	}
	if got := reg.Value("db_query_duration_seconds") - before; got != 1 {
		t.Errorf("duration samples = %v, want 1", got)
	}
	if n, _ := stats.Queries(); n != 1 {
		t.Errorf("queries = %d, want 1", n)
	}
}

func TestBackupRejectsOrphanRows(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	// Simulate data imported by a process that disabled foreign key checks.
	conn, err := db.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	for _, stmt := range []string{"PRAGMA foreign_keys=OFF", "CREATE TABLE parent(id INTEGER PRIMARY KEY)", "CREATE TABLE child(ref INTEGER REFERENCES parent(id))", "INSERT INTO child VALUES(42)"} {
		if _, err := conn.ExecContext(t.Context(), stmt); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(t.TempDir(), "copy.db")
	if err := database.Backup(t.Context(), db, path); err == nil || !strings.Contains(err.Error(), "child") {
		t.Fatalf("expected broken reference in copy, got %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unverified copy left behind: %v", err)
	}
}

func TestBackupDoesNotReuseJournalFiles(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	path := filepath.Join(t.TempDir(), "copy.db")
	if err := os.WriteFile(path+"-wal", []byte("existing"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := database.Backup(t.Context(), db, path); err == nil {
		t.Error("accepted a stale WAL")
	}
}
