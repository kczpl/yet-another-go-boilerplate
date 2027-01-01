package database_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/database"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/logging"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/metrics"
	"github.com/kczpl/yet-another-go-boilerplate/internal/testdb"
)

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

func TestQueryLogsOmitPrivateData(t *testing.T) {
	t.Parallel()
	base := testdb.New(t)
	for _, level := range []slog.Level{slog.LevelInfo, slog.LevelDebug} {
		t.Run(level.String(), func(t *testing.T) {
			var out logBuffer
			logger := logging.New(&out, level, logging.JSON)
			pool, err := database.Connect(t.Context(), base.Config().ConnString(), logger, nil)
			if err != nil {
				t.Fatalf("Connect: %v", err)
			}
			t.Cleanup(pool.Close)
			ctx := logging.WithAttrs(t.Context(), slog.String("request_id", "trace-123"))
			_, err = pool.Exec(ctx, `INSERT INTO users (email, name, password_hash) VALUES (@email, @name, @hash)`, pgx.NamedArgs{
				"email": level.String() + "@private.example", "name": "Private Name", "hash": "pbkdf2-sha256$private-hash",
			})
			if err != nil {
				t.Fatalf("inserting a user: %v", err)
			}
			_, err = pool.Exec(ctx, "SELECT $1::integer", "private-invalid-input")
			if err == nil {
				t.Fatal("invalid query succeeded")
			}
			output := out.String()
			for _, secret := range []string{"@private.example", "Private Name", "pbkdf2-sha256$private-hash", "private-invalid-input", `"args"`} {
				if strings.Contains(output, secret) {
					t.Errorf("log contains private value %q", secret)
				}
			}
			if strings.Contains(output, `"msg":"query"`) != (level == slog.LevelDebug) {
				t.Errorf("unexpected trace at %s: %s", level, output)
			}
			if level == slog.LevelDebug && !strings.Contains(output, "trace-123") {
				t.Error("query lost its request id")
			}
		})
	}
}

// withParam returns connString with one more URL query parameter.
func withParam(t *testing.T, connString, key, value string) string {
	t.Helper()
	u, err := url.Parse(connString)
	if err != nil {
		t.Fatalf("parsing connection string: %v", err)
	}
	q := u.Query()
	q.Set(key, value)
	u.RawQuery = q.Encode()
	return u.String()
}

func TestConnectSetsStatementTimeout(t *testing.T) {
	t.Parallel()
	base := testdb.New(t).Config().ConnString()
	logger := logging.New(io.Discard, slog.LevelInfo, logging.JSON)

	tests := []struct {
		name string
		url  string
		want string
	}{
		{"default", base, "5s"},
		{"URL overrides the default", withParam(t, base, "statement_timeout", "30s"), "30s"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pool, err := database.Connect(t.Context(), tt.url, logger, nil)
			if err != nil {
				t.Fatalf("Connect: %v", err)
			}
			t.Cleanup(pool.Close)
			var got string
			if err := pool.QueryRow(t.Context(), "SHOW statement_timeout").Scan(&got); err != nil {
				t.Fatalf("SHOW statement_timeout: %v", err)
			}
			if got != tt.want {
				t.Errorf("statement_timeout = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestTracerWarnsAboutSlowQueries checks the slow query record, the query
// metrics, and the query count of the logging.Stats of a request.
func TestTracerWarnsAboutSlowQueries(t *testing.T) {
	t.Parallel()
	var out logBuffer
	logger := logging.New(&out, slog.LevelInfo, logging.JSON)
	reg := metrics.New()
	pool, err := database.Connect(t.Context(), testdb.New(t).Config().ConnString(), logger, reg)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(pool.Close)

	ctx, stats := logging.WithStats(logging.WithAttrs(t.Context(), slog.String("request_id", "req-slow")))
	if _, err := pool.Exec(ctx, "SELECT 1"); err != nil {
		t.Fatalf("SELECT 1: %v", err)
	}
	if _, err := pool.Exec(ctx, "SELECT pg_sleep(0.15)"); err != nil {
		t.Fatalf("pg_sleep: %v", err)
	}

	if n, took := stats.Queries(); n != 2 || took < 150*time.Millisecond {
		t.Errorf("stats = %d queries in %s, want 2 queries in at least 150ms", n, took)
	}
	if got := reg.Value("db_slow_queries_total"); got != 1 {
		t.Errorf("db_slow_queries_total = %v, want 1", got)
	}
	if got := reg.Value("db_query_duration_seconds"); got < 2 {
		t.Errorf("db_query_duration_seconds count = %v, want at least 2", got)
	}
	if got := reg.Value("db_pool_max_conns"); got < 1 {
		t.Errorf("db_pool_max_conns = %v, want a positive value", got)
	}
	output := out.String()
	for _, want := range []string{`"msg":"slow query"`, `"sql":"SELECT pg_sleep(0.15)"`, `"request_id":"req-slow"`, `"duration_ms":`} {
		if !strings.Contains(output, want) {
			t.Errorf("log has no %s:\n%s", want, output)
		}
	}
	if strings.Contains(output, `"sql":"SELECT 1"`) {
		t.Error("a fast query has a record at level INFO")
	}
}

func TestCanceledAcquireIsSeparateFromSQL(t *testing.T) {
	t.Parallel()
	base, err := url.Parse(testdb.New(t).Config().ConnString())
	if err != nil {
		t.Fatal(err)
	}
	q := base.Query()
	q.Set("pool_max_conns", "1")
	base.RawQuery = q.Encode()
	pool, err := database.Connect(t.Context(), base.String(), slog.New(slog.DiscardHandler), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	held, err := pool.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()
	ctx, stats := logging.WithStats(t.Context())
	ctx, cancel := context.WithTimeout(ctx, 25*time.Millisecond)
	defer cancel()
	if _, err := pool.Exec(ctx, "SELECT 1"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected acquire timeout: %v", err)
	}
	if n, d := stats.Queries(); n != 0 || d != 0 {
		t.Errorf("counted an unexecuted statement: %d %v", n, d)
	}
	attrs := stats.Attrs()
	if len(attrs) != 1 || attrs[0].Key != "db_pool_wait_ms" || attrs[0].Value.Float64() < 20 {
		t.Errorf("missing pool wait: %v", attrs)
	}
}
