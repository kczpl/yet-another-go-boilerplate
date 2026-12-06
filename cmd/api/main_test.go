package main

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/database"
	"github.com/kczpl/yet-another-go-boilerplate/internal/testdb"
	"github.com/kczpl/yet-another-go-boilerplate/internal/user"
	"github.com/kczpl/yet-another-go-boilerplate/migrations"
)

// passwordPattern matches the printed temporary password: 18 random bytes
// encode to 24 base64url characters.
var passwordPattern = regexp.MustCompile(`temporary password \(shown once\): ([A-Za-z0-9_-]{24})`)

// testEnv builds a getenv that points run at the database file of this
// test and keeps every other setting on its default, except the values in
// extra. An unset ENVIRONMENT means production.
func testEnv(t *testing.T, extra map[string]string) (func(string) string, *sql.DB) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "app.db")
	db := testdb.NewAt(t, path)
	getenv := func(key string) string {
		if key == "DATABASE_PATH" {
			return path
		}
		return extra[key]
	}
	return getenv, db
}

func TestRunAddUser(t *testing.T) {
	t.Parallel()
	getenv, db := testEnv(t, nil)

	var out strings.Builder
	err := run(t.Context(), []string{"api", "adduser", "ada@example.com", "Ada Lovelace"}, getenv, &out)
	if err != nil {
		t.Fatalf("run adduser: %v", err)
	}

	match := passwordPattern.FindStringSubmatch(out.String())
	if match == nil {
		t.Fatalf("no temporary password in output:\n%s", out.String())
	}

	// The printed password must open the account through the real login
	// logic.
	users := user.NewService(user.NewRepo(db))
	u, err := users.Authenticate(t.Context(), "ada@example.com", match[1])
	if err != nil {
		t.Fatalf("authenticating with the printed password: %v", err)
	}
	if u.Name != "Ada Lovelace" {
		t.Fatalf("name = %q, want %q", u.Name, "Ada Lovelace")
	}
}

func TestRunMigrateCreatesTheSchema(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "app.db")
	getenv := func(key string) string {
		if key == "DATABASE_PATH" {
			return path
		}
		return ""
	}
	// The second run finds each file applied and changes nothing.
	for range 2 {
		var out strings.Builder
		if err := run(t.Context(), []string{"api", "migrate"}, getenv, &out); err != nil {
			t.Fatalf("run migrate: %v", err)
		}
		if !strings.Contains(out.String(), "migrations applied") {
			t.Fatalf("output = %q, want %q", out.String(), "migrations applied")
		}
	}
	files, err := fs.Glob(migrations.FS, "*.sql")
	if err != nil {
		t.Fatalf("Glob: %v", err)
	}
	db, err := database.Open(t.Context(), path, slog.New(slog.DiscardHandler), nil)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRowContext(t.Context(), "SELECT count(*) FROM schema_migrations").Scan(&n); err != nil || n != len(files) {
		t.Fatalf("applied migrations = %d, %v; want %d", n, err, len(files))
	}
}

func TestRunBackupCopiesTheDatabase(t *testing.T) {
	t.Parallel()
	getenv, _ := testEnv(t, nil)
	if err := run(t.Context(), []string{"api", "adduser", "ada@example.com", "Ada"}, getenv, io.Discard); err != nil {
		t.Fatalf("run adduser: %v", err)
	}
	file := filepath.Join(t.TempDir(), "backups", "backup.db")
	if err := run(t.Context(), []string{"api", "backup", file}, getenv, io.Discard); err != nil {
		t.Fatalf("run backup: %v", err)
	}
	backup := testdb.NewAt(t, file)
	var n int
	if err := backup.QueryRowContext(t.Context(), "SELECT count(*) FROM users").Scan(&n); err != nil || n != 1 {
		t.Fatalf("users in the backup = %d, %v; want 1", n, err)
	}
	// A second backup must not overwrite the first.
	if err := run(t.Context(), []string{"api", "backup", file}, getenv, io.Discard); err == nil {
		t.Fatal("backup overwrote an existing file")
	}
}

// TestRunBackupDoesNotMigrate runs backup on a database without the
// schema, as a new release does on the database of the old one.
func TestRunBackupDoesNotMigrate(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "app.db")
	db, err := database.Open(t.Context(), path, slog.New(slog.DiscardHandler), nil)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()
	getenv := func(key string) string {
		if key == "DATABASE_PATH" {
			return path
		}
		return ""
	}
	file := filepath.Join(t.TempDir(), "backup.db")
	if err := run(t.Context(), []string{"api", "backup", file}, getenv, io.Discard); err != nil {
		t.Fatalf("run backup: %v", err)
	}
	var n int
	if err := db.QueryRowContext(t.Context(), "SELECT count(*) FROM sqlite_schema").Scan(&n); err != nil || n != 0 {
		t.Fatalf("tables in the live database = %d, %v; want 0", n, err)
	}
}

func TestRunBackupNeedsAnExistingDatabase(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "typo.db")
	getenv := func(key string) string {
		if key == "DATABASE_PATH" {
			return path
		}
		return ""
	}
	file := filepath.Join(t.TempDir(), "backup.db")
	err := run(t.Context(), []string{"api", "backup", file}, getenv, io.Discard)
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("run backup = %v; want fs.ErrNotExist", err)
	}
	for _, p := range []string{path, file} {
		if _, err := os.Stat(p); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("stat %s = %v; want fs.ErrNotExist", p, err)
		}
	}
}

func TestRunRejectsBadArgs(t *testing.T) {
	t.Parallel()
	getenv, _ := testEnv(t, nil)

	tests := []struct {
		name string
		args []string
		want string
	}{
		{"unknown command", []string{"api", "frobnicate"}, "unknown command"},
		{"adduser without arguments", []string{"api", "adduser"}, "usage:"},
		{"adduser with a bad email", []string{"api", "adduser", "not-an-email", "Ada"}, "valid email"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := run(t.Context(), tt.args, getenv, io.Discard)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want it to contain %q", err, tt.want)
			}
		})
	}
}

func TestBadArgsDoNotReadConfigOrTouchDatabase(t *testing.T) {
	t.Parallel()
	getenv := func(string) string { t.Fatal("bad command read configuration"); return "" }
	for _, args := range [][]string{{"api", "unknown"}, {"api", "migrate", "extra"}, {"api", "adduser"}, {"api", "backup"}, {"api", "worker"}} {
		if err := run(t.Context(), args, getenv, io.Discard); err == nil {
			t.Fatalf("accepted arguments %v", args)
		}
	}
}

// signalWriter collects the output and closes seen when the output first
// contains want.
type signalWriter struct {
	mu   sync.Mutex
	buf  strings.Builder
	want string
	seen chan struct{}
}

func (w *signalWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	had := strings.Contains(w.buf.String(), w.want)
	w.buf.Write(p)
	if !had && strings.Contains(w.buf.String(), w.want) {
		close(w.seen)
	}
	return len(p), nil
}

// freePort returns a TCP port that was free a moment ago.
func freePort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("finding a free port: %v", err)
	}
	port := strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
	_ = l.Close()
	return port
}

// TestRunServeStartsTheWorker runs the server as production does. The
// worker runs in the same process, and both stop with the context.
func TestRunServeStartsTheWorker(t *testing.T) {
	t.Parallel()
	getenv, _ := testEnv(t, map[string]string{"HOST": "127.0.0.1", "PORT": freePort(t)})
	out := &signalWriter{want: "worker started", seen: make(chan struct{})}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- run(ctx, []string{"api"}, getenv, out) }()

	select {
	case <-out.seen:
	case err := <-done:
		t.Fatalf("run returned before the worker started: %v", err)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("run: %v", err)
	}
	out.mu.Lock()
	defer out.mu.Unlock()
	for _, want := range []string{"server stopped", "worker stopped"} {
		if !strings.Contains(out.buf.String(), want) {
			t.Errorf("output does not contain %q:\n%s", want, out.buf.String())
		}
	}
}
