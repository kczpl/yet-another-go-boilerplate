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

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kczpl/yet-another-go-boilerplate/internal/testdb"
	"github.com/kczpl/yet-another-go-boilerplate/internal/user"
)

// passwordPattern matches the printed temporary password: 18 random bytes
// encode to 24 base64url characters.
var passwordPattern = regexp.MustCompile(`temporary password \(shown once\): ([A-Za-z0-9_-]{24})`)

// testEnv builds a getenv that points run at the database of this test and
// keeps every other setting on its default. An unset ENVIRONMENT means
// production.
func testEnv(t *testing.T) (func(string) string, *pgxpool.Pool) {
	t.Helper()
	pool := testdb.New(t)
	url := pool.Config().ConnString()
	getenv := func(key string) string {
		if key == "DATABASE_URL" {
			return url
		}
		return ""
	}
	return getenv, pool
}

func TestRunAddUser(t *testing.T) {
	t.Parallel()
	getenv, pool := testEnv(t)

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
	users := user.NewService(user.NewRepo(pool))
	u, err := users.Authenticate(t.Context(), "ada@example.com", match[1])
	if err != nil {
		t.Fatalf("authenticating with the printed password: %v", err)
	}
	if u.Name != "Ada Lovelace" {
		t.Fatalf("name = %q, want %q", u.Name, "Ada Lovelace")
	}
}

func TestRunRejectsBadArgs(t *testing.T) {
	t.Parallel()
	getenv, _ := testEnv(t)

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
	for _, args := range [][]string{{"api", "unknown"}, {"api", "migrate", "extra"}, {"api", "adduser"}, {"api", "worker", "extra"}} {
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
	getenv, _ := testEnv(t)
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
	base, _ := testEnv(t)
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
