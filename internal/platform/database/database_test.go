package database_test

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/database"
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
		var foreignKeys, busyTimeout int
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
		if foreignKeys != 1 || busyTimeout != 5000 || journalMode != "wal" {
			t.Errorf("connection %d: foreign_keys=%d busy_timeout=%d journal_mode=%s, want 1, 5000, wal",
				i, foreignKeys, busyTimeout, journalMode)
		}
	}
}

func TestOpenCreatesTheDirectory(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "new", "dir", "app.db")
	db, err := database.Open(t.Context(), path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("the database file does not exist: %v", err)
	}
}

func TestOpenRejectsABadPath(t *testing.T) {
	t.Parallel()
	for _, path := range []string{"", filepath.Join(t.TempDir(), "app.db?mode=ro")} {
		if db, err := database.Open(t.Context(), path); err == nil {
			_ = db.Close()
			t.Errorf("Open(%q) succeeded, want an error", path)
		}
	}
}

func TestForeignKeysCascade(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	exec(t, db, "INSERT INTO users (id, email, name, password_hash) VALUES ('u1', 'a@example.com', 'A', 'x')")
	exec(t, db, "INSERT INTO notes (id, user_id, text) VALUES ('n1', 'u1', 'note')")
	if _, err := db.ExecContext(t.Context(), "INSERT INTO notes (id, user_id, text) VALUES ('n2', 'missing', 'note')"); err == nil {
		t.Fatal("a note of a missing user was inserted")
	}
	exec(t, db, "DELETE FROM users WHERE id = 'u1'")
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
