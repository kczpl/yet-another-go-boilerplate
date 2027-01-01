// Package database opens the SQLite database and applies the schema
// migrations. It knows nothing about the application's tables.
package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	// The driver is pure Go, so the build needs no C compiler
	// (CGO_ENABLED=0).
	"modernc.org/sqlite"

	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/metrics"
)

// DB is the concrete connection pool that the app passes to each repository.
type DB = sql.DB

// Ping checks the connection for the readiness probe.
func Ping(ctx context.Context, db *DB) error {
	return db.PingContext(ctx)
}

// TimeLayout is the text form of every timestamp in the database: UTC,
// with milliseconds, and always the same length. Text in this form sorts
// in time order, so SQL can compare and index it. The SQL expression
// strftime('%Y-%m-%dT%H:%M:%fZ', 'now') writes the same form.
const TimeLayout = "2006-01-02T15:04:05.000Z"

// busyTimeout is the longest wait for the write lock. SQLite lets one
// connection write at a time. A writer that waits longer gets an error.
const busyTimeout = 5 * time.Second

// maxOpenConns caps the connections of one process. Readers do not block
// each other in WAL mode, so a few connections serve many requests.
const maxOpenConns = 10

// walSizeLimit limits the file that SQLite keeps after it resets the WAL.
// An active WAL can grow beyond this size.
const walSizeLimit = 64 << 20

// Open opens the SQLite file at path and pings it. It creates the file and
// its directory when they do not exist. Only the owner can read a new file
// (mode 0600) or open a new directory (mode 0700), because the file holds
// all data. SQLite gives the -wal and -shm files the mode of the database
// file. A service that cannot open its database must not start.
//
// A tracer observes each query and each BEGIN: it adds the query to the
// logging.Stats of the request or the job, records the query metrics in
// reg, warns about a slow query, and logs each query at debug level.
// Open also registers the metrics of the pool in reg. A nil reg discards
// the metrics.
//
// Each connection uses these settings:
//   - journal_mode=WAL: readers do not wait for the writer.
//   - foreign_keys=on: SQLite enforces REFERENCES and ON DELETE CASCADE
//     only with this setting.
//   - busy_timeout=5s: a writer waits for the write lock.
//   - synchronous=NORMAL: a commit does not wait for fsync. A power loss
//     can lose the last commits, but the file stays consistent.
//   - journal_size_limit=64 MiB limits the space that a WAL reset retains.
//   - _txlock=immediate: each transaction takes the write lock at BEGIN,
//     so two transactions cannot deadlock on a lock upgrade.
func Open(ctx context.Context, path string, logger *slog.Logger, reg *metrics.Registry) (*sql.DB, error) {
	if err := checkPath(path); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("creating the database directory: %w", err)
	}
	// SQLite creates a missing file with the mode 0644.
	if err := createPrivateFile(path); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, fmt.Errorf("creating the database file: %w", err)
	}
	params := url.Values{}
	params.Add("_txlock", "immediate")
	params.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", busyTimeout.Milliseconds()))
	params.Add("_pragma", "journal_mode(WAL)")
	params.Add("_pragma", "foreign_keys(1)")
	params.Add("_pragma", "synchronous(NORMAL)")
	params.Add("_pragma", fmt.Sprintf("journal_size_limit(%d)", walSizeLimit))
	connector, err := sqlite.NewConnector(path + "?" + params.Encode())
	if err != nil {
		return nil, fmt.Errorf("opening database: %w", err)
	}
	db := sql.OpenDB(tracingConnector{Connector: connector, t: newTracer(logger, reg)})
	db.SetMaxOpenConns(maxOpenConns)
	// Keep the open connections. A new connection opens the file and runs
	// the pragmas again.
	db.SetMaxIdleConns(maxOpenConns)

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("pinging database: %w", err)
	}
	registerPoolMetrics(reg, db)
	return db, nil
}

// checkPath returns an error for a path that SQLite does not read as a
// plain file name. The driver cuts the DSN at the first "?". ":memory:"
// gives each connection of the pool its own empty database. A "file:"
// path is a URI with its own parameters.
func checkPath(path string) error {
	if path == "" || path == ":memory:" || strings.Contains(path, "?") || strings.HasPrefix(path, "file:") {
		return fmt.Errorf("the database path %q must be a plain file name without \"?\"", path)
	}
	return nil
}

// createPrivateFile creates an empty file that only the owner can read and
// write. It fails when the file exists.
func createPrivateFile(path string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	return f.Close()
}

// WithTx runs fn in one transaction. It commits when fn returns nil and
// rolls back otherwise. The transaction takes the write lock at its start
// (see Open), so keep fn short, and never call a model or another network
// service in it.
func WithTx(ctx context.Context, db *sql.DB, fn func(tx *sql.Tx) error) error {
	return withTx(ctx, db, fn)
}

// txStarter starts a transaction. *sql.DB and *sql.Conn satisfy it.
type txStarter interface {
	BeginTx(ctx context.Context, opts *sql.TxOptions) (*sql.Tx, error)
}

func withTx(ctx context.Context, db txStarter, fn func(tx *sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	// A panic must also release the write lock. After a commit,
	// Rollback returns sql.ErrTxDone.
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// Backup writes a consistent copy of db to a new file at path (VACUUM
// INTO). The copy is a snapshot: writers do not wait for it, and it does
// not see their later commits. Backup creates a missing directory. It
// fails when the file exists. Only the owner can read the copy (mode
// 0600), because it holds all data. A failed backup removes its file.
func Backup(ctx context.Context, db *sql.DB, path string) error {
	if err := checkPath(path); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("creating the backup directory: %w", err)
	}
	// Never mix a new copy with journal files from another database.
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if _, err := os.Lstat(path + suffix); !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("backup needs an unused path without a %s sidecar", suffix)
		}
	}
	// VACUUM INTO writes into an empty file and keeps its mode.
	if err := createPrivateFile(path); err != nil {
		return fmt.Errorf("creating the backup file: %w", err)
	}
	if err := writeBackup(ctx, db, path); err != nil {
		return errors.Join(err, os.Remove(path))
	}
	return nil
}

// writeBackup copies db into the empty file at path. VACUUM INTO does not
// call fsync, so writeBackup does: after a power loss, a backup that
// succeeded must be complete.
func writeBackup(ctx context.Context, db *sql.DB, path string) error {
	if _, err := db.ExecContext(ctx, "VACUUM INTO ?", path); err != nil {
		return fmt.Errorf("writing the backup: %w", err)
	}
	if err := verifyBackup(ctx, path); err != nil {
		return fmt.Errorf("verifying backup: %w", err)
	}
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return fmt.Errorf("opening the backup: %w", err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return fmt.Errorf("syncing the backup: %w", err)
	}
	return f.Close()
}

// FormatTime returns t as an SQL argument in TimeLayout. Never pass a
// time.Time to a query: the driver writes it in another form, and the
// comparisons with the stored text are then wrong.
func FormatTime(t time.Time) string {
	return t.UTC().Format(TimeLayout)
}

// ScanTime returns a Scan destination that reads a timestamp column in
// TimeLayout into t.
func ScanTime(t *time.Time) sql.Scanner {
	return (*timeColumn)(t)
}

type timeColumn time.Time

func (c *timeColumn) Scan(src any) error {
	s, ok := src.(string)
	if !ok {
		return fmt.Errorf("timestamp column: got %T, want text", src)
	}
	t, err := time.Parse(TimeLayout, s)
	if err != nil {
		return fmt.Errorf("timestamp column: %w", err)
	}
	*c = timeColumn(t)
	return nil
}

// verifyBackup opens the completed snapshot read-only, without creating
// a journal or changing its settings. The file is private to Backup.
func verifyBackup(ctx context.Context, path string) error {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	uri := url.URL{Scheme: "file", Path: filepath.ToSlash(absolute), RawQuery: "mode=ro&immutable=1"}
	connector, err := sqlite.NewConnector(uri.String())
	if err != nil {
		return err
	}
	db := sql.OpenDB(connector)
	defer db.Close()
	var result string
	if err := db.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&result); err != nil {
		return err
	}
	if result != "ok" {
		return fmt.Errorf("quick_check: %s", result)
	}
	return checkForeignKeys(ctx, db)
}
