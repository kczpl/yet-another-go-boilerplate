package logging_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/logging"
)

// jsonLogger returns a logger that writes JSON lines into buf.
func jsonLogger(buf *bytes.Buffer) *slog.Logger {
	return logging.New(buf, slog.LevelInfo, logging.JSON)
}

func lastLine(t *testing.T, buf *bytes.Buffer) map[string]any {
	t.Helper()
	var line map[string]any
	if err := json.Unmarshal(buf.Bytes(), &line); err != nil {
		t.Fatalf("parsing log line %q: %v", buf.String(), err)
	}
	return line
}

func TestContextAttrsReachRecords(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	logger := jsonLogger(&buf)

	ctx := logging.WithAttrs(t.Context(), slog.String("request_id", "req-1"))
	ctx = logging.WithAttrs(ctx, slog.String("user_id", "user-1"))
	logger.InfoContext(ctx, "hello", "extra", "value")

	line := lastLine(t, &buf)
	if line["request_id"] != "req-1" {
		t.Errorf("request_id = %v, want req-1", line["request_id"])
	}
	if line["user_id"] != "user-1" {
		t.Errorf("user_id = %v, want user-1", line["user_id"])
	}
	if line["extra"] != "value" {
		t.Errorf("extra = %v, want value", line["extra"])
	}
}

func TestWithAttrsDoesNotMutateParent(t *testing.T) {
	t.Parallel()
	parent := logging.WithAttrs(t.Context(), slog.String("request_id", "req-1"))
	// Two children derive from the same parent. Neither child may leak
	// into the parent.
	_ = logging.WithAttrs(parent, slog.String("user_id", "a"))
	_ = logging.WithAttrs(parent, slog.String("user_id", "b"))

	var buf bytes.Buffer
	jsonLogger(&buf).InfoContext(parent, "hello")

	line := lastLine(t, &buf)
	if line["request_id"] != "req-1" {
		t.Errorf("request_id = %v, want req-1", line["request_id"])
	}
	if _, ok := line["user_id"]; ok {
		t.Errorf("parent context leaked a child attr: %v", line)
	}
}

func TestPlainLoggingStillWorks(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	jsonLogger(&buf).Info("startup", "addr", ":8080")

	line := lastLine(t, &buf)
	if line["addr"] != ":8080" {
		t.Errorf("addr = %v, want :8080", line["addr"])
	}
}

func TestMillisKeepsMicroseconds(t *testing.T) {
	t.Parallel()
	if got := logging.Millis(1234567 * time.Nanosecond); got != 1.234 {
		t.Errorf("Millis = %v, want 1.234", got)
	}
}

func TestStatsCollectQueriesAndLaterAttrs(t *testing.T) {
	t.Parallel()
	ctx := logging.WithAttrs(t.Context(), slog.String("request_id", "req-1"))
	ctx, stats := logging.WithStats(ctx)
	inner := logging.WithAttrs(ctx, slog.String("user_id", "user-1"))
	logging.StatsFrom(inner).AddQuery(2 * time.Millisecond)
	logging.StatsFrom(inner).AddQuery(3 * time.Millisecond)
	logging.StatsFrom(inner).SetRoute("GET /notes")
	logging.StatsFrom(inner).SetRoute("/")

	if n, took := stats.Queries(); n != 2 || took != 5*time.Millisecond {
		t.Errorf("Queries = %d, %s; want 2, 5ms", n, took)
	}
	if got := stats.Route(); got != "GET /notes" {
		t.Errorf("Route = %q, want the first route", got)
	}
	// Only the attrs after WithStats reach the summary record. The
	// context already has request_id.
	attrs := stats.Attrs()
	if len(attrs) != 1 || attrs[0].Key != "user_id" {
		t.Errorf("Attrs = %v, want only user_id", attrs)
	}
	stats.AddPoolWait(time.Millisecond)
	stats.AddPoolWait(2 * time.Millisecond)
	attrs = stats.Attrs()
	if len(attrs) != 2 || attrs[1].Key != "db_pool_wait_ms" || attrs[1].Value.Float64() != 3 {
		t.Errorf("summary attributes = %v, want total pool time of 3ms", attrs)
	}
	// Code outside a request has no Stats. The calls must not fail.
	logging.StatsFrom(t.Context()).AddQuery(time.Millisecond)
}

func TestNewWritesAJSONCopy(t *testing.T) {
	t.Parallel()
	var terminal, file bytes.Buffer
	logger := logging.New(&terminal, slog.LevelInfo, logging.Text, &file)
	ctx := logging.WithAttrs(t.Context(), slog.String("request_id", "req-1"))
	logger.InfoContext(ctx, "hello", "duration_ms", 1.5)

	if !strings.Contains(terminal.String(), "msg=hello") {
		t.Errorf("terminal = %q, want text", terminal.String())
	}
	line := lastLine(t, &file)
	if line["msg"] != "hello" || line["request_id"] != "req-1" || line["duration_ms"] != 1.5 {
		t.Errorf("JSON copy = %v", line)
	}
}

func TestVersion(t *testing.T) {
	t.Parallel()
	version := logging.Version()
	if version == "" || version == "(devel)" || strings.ContainsAny(version, " \n\t") {
		t.Errorf("invalid log version %q", version)
	}
}
