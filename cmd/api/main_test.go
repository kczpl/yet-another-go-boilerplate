package main

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kczpl/yet-another-go-boilerplate/internal/testdb"
)

// passwordPattern matches the printed password (rand.Text).
var passwordPattern = regexp.MustCompile(`password \(shown once\): ([A-Z2-7]{26})\n`)

// testEnv builds a getenv that points run at the database of this test and
// keeps every other setting on its default. An unset ENVIRONMENT means
// production.
func testEnv(t *testing.T) func(string) string {
	t.Helper()
	url := testdb.New(t).Config().ConnString()
	return func(key string) string {
		if key == "DATABASE_URL" {
			return url
		}
		return ""
	}
}

func TestCheckModeBlocksBothProcessesOnAPendingFile(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	// Leave the objects in place, but simulate a gap in the ledger.
	if _, err := pool.Exec(t.Context(), "DELETE FROM schema_migrations WHERE filename=(SELECT min(filename) FROM schema_migrations)"); err != nil {
		t.Fatal(err)
	}
	getenv := func(key string) string {
		switch key {
		case "DATABASE_URL":
			return pool.Config().ConnString()
		case "MIGRATION_MODE":
			return "check"
		}
		return ""
	}
	for _, args := range [][]string{{"api"}, {"api", "worker"}} {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		err := run(ctx, args, getenv, io.Discard)
		cancel()
		if err == nil || !strings.Contains(err.Error(), "pending migration") {
			t.Errorf("%v should reject the gap: %v", args, err)
		}
	}
}

func TestRunAccountCommandsPrintAPassword(t *testing.T) {
	t.Parallel()
	getenv := testEnv(t)

	var passwords []string
	for _, args := range [][]string{
		{"api", "adduser", "ada@example.com", "Ada Lovelace"},
		{"api", "resetpassword", "ada@example.com"},
	} {
		var out strings.Builder
		if err := run(t.Context(), args, getenv, &out); err != nil {
			t.Fatalf("run %v: %v", args, err)
		}
		match := passwordPattern.FindStringSubmatch(out.String())
		if match == nil {
			t.Fatalf("run %v printed no password:\n%s", args, out.String())
		}
		passwords = append(passwords, match[1])
	}
	if passwords[0] == passwords[1] {
		t.Error("the reset printed the old password")
	}

	err := run(t.Context(), []string{"api", "resetpassword", "nobody@example.com"}, getenv, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "user not found") {
		t.Errorf("reset of an unknown account = %v, want user not found", err)
	}
}

func TestRunRejectsBadArgs(t *testing.T) {
	t.Parallel()
	getenv := testEnv(t)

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
	for _, args := range [][]string{{"api", "unknown"}, {"api", "migrate", "extra"}, {"api", "adduser"}, {"api", "resetpassword"}, {"api", "worker", "extra"}} {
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

func TestRunWorkerStopsWithTheContext(t *testing.T) {
	t.Parallel()
	getenv := testEnv(t)
	out := &signalWriter{want: "worker started", seen: make(chan struct{})}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- run(ctx, []string{"api", "worker"}, getenv, out) }()

	select {
	case <-out.seen:
	case err := <-done:
		t.Fatalf("run worker returned before the start: %v", err)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("run worker: %v", err)
	}
}

func TestRunLogsAStartupFailureOnce(t *testing.T) {
	t.Parallel()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	base := testEnv(t)
	file := filepath.Join(t.TempDir(), "api.jsonl")
	getenv := func(key string) string {
		switch key {
		case "HOST":
			return "127.0.0.1"
		case "PORT":
			return strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
		case "LOG_FILE":
			return file
		}
		return base(key)
	}
	err = run(t.Context(), []string{"api"}, getenv, io.Discard)
	if _, ok := errors.AsType[loggedError](err); !ok {
		t.Fatalf("run on a busy port returned %v, want a logged error", err)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	logs := string(data)
	if strings.Count(logs, `"msg":"process failed"`) != 1 || !strings.Contains(logs, `"level":"ERROR"`) || strings.Contains(logs, "server started") {
		t.Fatalf("unexpected startup log: %s", logs)
	}
}

func TestRunDoesNotLogMalformedDatabaseURL(t *testing.T) {
	t.Parallel()
	var out strings.Builder
	getenv := func(key string) string {
		if key == "DATABASE_URL" {
			return "postgres://app:private-value%zz@host/app"
		}
		return ""
	}
	err := run(t.Context(), []string{"api", "migrate"}, getenv, &out)
	if err == nil || !strings.Contains(out.String(), "DATABASE_URL") ||
		strings.Contains(err.Error()+out.String(), "private-value") {
		t.Fatal("expected a safe DATABASE_URL error")
	}
}
