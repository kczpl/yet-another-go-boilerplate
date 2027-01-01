package queue_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/logging"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/metrics"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/queue"
	"github.com/kczpl/yet-another-go-boilerplate/internal/testdb"
)

// logBuffer collects the log output of a worker. Run writes from its own
// goroutine.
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

// newWorker returns a worker that polls every 10 ms.
func newWorker(pool *pgxpool.Pool, logs io.Writer) *queue.Worker {
	w := queue.NewWorker(pool, logging.New(logs, slog.LevelInfo, logging.JSON), nil)
	queue.SetPollInterval(w, 10*time.Millisecond)
	return w
}

func send(t *testing.T, db queue.DB, typ string, payload any) int64 {
	t.Helper()
	id, err := queue.Send(t.Context(), db, typ, payload)
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	return id
}

func runDue(t *testing.T, w *queue.Worker, want int) {
	t.Helper()
	got, err := w.RunDue(t.Context())
	if err != nil {
		t.Fatalf("RunDue: %v", err)
	}
	if got != want {
		t.Fatalf("RunDue handled %d messages, want %d", got, want)
	}
}

func exec(t *testing.T, pool *pgxpool.Pool, query string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), query, args...); err != nil {
		t.Fatalf("exec %q: %v", query, err)
	}
}

func count(t *testing.T, pool *pgxpool.Pool, query string, args ...any) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(t.Context(), query, args...).Scan(&n); err != nil {
		t.Fatalf("query %q: %v", query, err)
	}
	return n
}

// waiting returns the number of messages that are not dead letters.
func waiting(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	return count(t, pool, "SELECT count(*) FROM queue_messages WHERE dead_at IS NULL")
}

// deadLetters returns the error of each dead letter, in order.
func deadLetters(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	rows, _ := pool.Query(t.Context(), "SELECT last_error FROM queue_messages WHERE dead_at IS NOT NULL ORDER BY id")
	errs, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatalf("reading dead letters: %v", err)
	}
	return errs
}

// delay returns the wait of the only message until its next run, measured
// from the write of its last result.
func delay(t *testing.T, pool *pgxpool.Pool) time.Duration {
	t.Helper()
	var d time.Duration
	if err := pool.QueryRow(t.Context(), "SELECT run_at - now() FROM queue_messages").Scan(&d); err != nil {
		t.Fatalf("reading run_at: %v", err)
	}
	return d
}

// makeDue makes each message due now, so a test does not wait for a
// backoff or a lease.
func makeDue(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	exec(t, pool, "UPDATE queue_messages SET run_at = now() WHERE dead_at IS NULL")
}

func lastError(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	var s string
	if err := pool.QueryRow(t.Context(), "SELECT last_error FROM queue_messages").Scan(&s); err != nil {
		t.Fatalf("reading last_error: %v", err)
	}
	return s
}

func noop(context.Context, queue.Message) error { return nil }

func TestSendAndRunDeliversThePayload(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	id := send(t, pool, "test.echo", map[string]string{"user_id": "u-1"})

	var got queue.Message
	w := newWorker(pool, io.Discard)
	w.Handle("test.echo", time.Minute, func(_ context.Context, msg queue.Message) error {
		got = msg
		return nil
	})
	runDue(t, w, 1)

	if got.ID != id || got.Type != "test.echo" || got.Retries != 0 {
		t.Errorf("message = %+v, want id %d, type test.echo, 0 retries", got, id)
	}
	if string(got.Payload) != `{"user_id": "u-1"}` {
		t.Errorf("payload = %s", got.Payload)
	}
	if time.Since(got.CreatedAt) > time.Minute {
		t.Errorf("created at %v, want about now", got.CreatedAt)
	}
	if n := count(t, pool, "SELECT count(*) FROM queue_messages"); n != 0 {
		t.Errorf("messages = %d, want 0: a done message is deleted", n)
	}
	runDue(t, w, 0)
}

func TestSendStoresNilAsAnEmptyObject(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	var nilMap map[string]string
	for _, payload := range []any{nil, nilMap} {
		id := send(t, pool, "test.empty", payload)
		var stored string
		if err := pool.QueryRow(t.Context(), "SELECT payload FROM queue_messages WHERE id = $1", id).Scan(&stored); err != nil {
			t.Fatalf("reading the payload: %v", err)
		}
		if stored != "{}" {
			t.Errorf("payload of %#v = %s, want {}", payload, stored)
		}
	}
}

func TestSendRejectsAnInvalidType(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	for _, typ := range []string{"", "Test.Echo", "test echo", strings.Repeat("a", 101)} {
		if _, err := queue.Send(t.Context(), pool, typ, nil); err == nil {
			t.Errorf("Send(%q) succeeded, want an error", typ)
		}
	}
	if n := count(t, pool, "SELECT count(*) FROM queue_messages"); n != 0 {
		t.Fatalf("messages = %d, want 0", n)
	}
}

func TestSendJoinsTheTransaction(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	for _, commit := range []bool{false, true} {
		tx, err := pool.Begin(t.Context())
		if err != nil {
			t.Fatalf("Begin: %v", err)
		}
		send(t, tx, "test.tx", nil)
		if commit {
			err = tx.Commit(t.Context())
		} else {
			err = tx.Rollback(t.Context())
		}
		if err != nil {
			t.Fatalf("ending the transaction: %v", err)
		}
	}
	if n := count(t, pool, "SELECT count(*) FROM queue_messages"); n != 1 {
		t.Fatalf("messages = %d, want only the committed one", n)
	}
}

func TestFailedMessageRetriesWithBackoffThenDies(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	var logs logBuffer
	w := newWorker(pool, &logs)
	var seen []int
	w.Handle("test.fail", time.Minute, func(_ context.Context, msg queue.Message) error {
		seen = append(seen, msg.Retries)
		return errors.New("boom")
	})
	send(t, pool, "test.fail", nil)

	runDue(t, w, 1)
	if waiting(t, pool) != 1 || lastError(t, pool) != "boom" {
		t.Fatalf("after the first failure: waiting %d, last error %q; want 1, boom", waiting(t, pool), lastError(t, pool))
	}
	if !strings.Contains(logs.String(), "message failed; it will retry") || !strings.Contains(logs.String(), `"db_ms":`) {
		t.Errorf("log has no retry record:\n%s", logs.String())
	}
	// Each retry waits for its backoff: 15 s, doubled on each retry, up to
	// 1 hour, plus up to 25 % jitter.
	for retry := range 10 {
		got := delay(t, pool)
		base := min(15*time.Second<<retry, time.Hour)
		// The time since the write of the result shortens the delay.
		if got < base-10*time.Second || got >= base+base/4 {
			t.Fatalf("retry %d waits %v, want %v plus up to 25 %%", retry+1, got, base)
		}
		runDue(t, w, 0)
		makeDue(t, pool)
		runDue(t, w, 1)
	}
	if want := []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10}; !slices.Equal(seen, want) {
		t.Fatalf("handler saw retries %v, want %v", seen, want)
	}
	if got := deadLetters(t, pool); len(got) != 1 || got[0] != "boom" {
		t.Fatalf("dead letters = %q, want [boom]", got)
	}
	if !strings.Contains(logs.String(), "message failed; it goes to the dead letter queue") {
		t.Errorf("log has no dead letter record:\n%s", logs.String())
	}
	makeDue(t, pool)
	runDue(t, w, 0)
}

func TestPermanentErrorSkipsTheRetries(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	w := newWorker(pool, io.Discard)
	w.Handle("test.bad", time.Minute, func(context.Context, queue.Message) error {
		return queue.Permanent(errors.New("bad payload"))
	})
	send(t, pool, "test.bad", nil)
	runDue(t, w, 1)
	if got := deadLetters(t, pool); len(got) != 1 || got[0] != "bad payload" {
		t.Fatalf("dead letters = %q, want [bad payload]", got)
	}
	if queue.Permanent(nil) != nil {
		t.Error("Permanent(nil) != nil")
	}
}

func TestMessageWithoutHandlerRetries(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	reg := metrics.New()
	w := queue.NewWorker(pool, slog.New(slog.DiscardHandler), reg)
	w.Handle("test.known", time.Minute, noop)
	send(t, pool, "test.unknown", nil)
	runDue(t, w, 1)
	if got := reg.Value("queue_messages_total", "unknown", "retry"); got != 1 {
		t.Errorf("unknown retries = %v, want 1", got)
	}
	if waiting(t, pool) != 1 || !strings.Contains(lastError(t, pool), "no handler") {
		t.Fatalf("waiting %d, last error %q; want a retry without a handler", waiting(t, pool), lastError(t, pool))
	}
}

func TestHandlerPanicBecomesAnError(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	w := newWorker(pool, io.Discard)
	w.Handle("test.panic", time.Minute, func(context.Context, queue.Message) error { panic("kaboom") })
	send(t, pool, "test.panic", nil)
	runDue(t, w, 1)
	if !strings.Contains(lastError(t, pool), "handler panic: kaboom") {
		t.Fatalf("last error = %q, want the panic", lastError(t, pool))
	}
}

func TestHandlerTimeoutEndsItsContext(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	w := newWorker(pool, io.Discard)
	w.Handle("test.slow", 10*time.Millisecond, func(ctx context.Context, _ queue.Message) error {
		<-ctx.Done()
		return ctx.Err()
	})
	send(t, pool, "test.slow", nil)
	runDue(t, w, 1)
	// A timeout is a failure of the message, not a stop of the worker.
	if waiting(t, pool) != 1 || !strings.Contains(lastError(t, pool), "deadline exceeded") {
		t.Fatalf("waiting %d, last error %q; want a retry after the timeout", waiting(t, pool), lastError(t, pool))
	}
}

// TestCrashedRunRunsAgainAfterTheLease simulates a crash: a run that
// started (runs = 1, run_at at the end of the lease) and never stored its
// result.
func TestCrashedRunRunsAgainAfterTheLease(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	w := newWorker(pool, io.Discard)
	var retries []int
	w.Handle("test.crash", time.Minute, func(_ context.Context, msg queue.Message) error {
		retries = append(retries, msg.Retries)
		return nil
	})
	id := send(t, pool, "test.crash", nil)
	exec(t, pool, "UPDATE queue_messages SET runs = 1, run_at = now() + interval '2 minutes' WHERE id = $1", id)

	runDue(t, w, 0)
	makeDue(t, pool)
	runDue(t, w, 1)
	if len(retries) != 1 || retries[0] != 1 {
		t.Fatalf("handler saw retries %v, want [1]: the crashed run counts", retries)
	}
}

func TestCrashLoopBecomesADeadLetter(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	w := newWorker(pool, io.Discard)
	ran := false
	w.Handle("test.crash", time.Minute, func(context.Context, queue.Message) error {
		ran = true
		return nil
	})
	id := send(t, pool, "test.crash", nil)
	// Eleven earlier runs (the first run and 10 retries) did not finish.
	exec(t, pool, "UPDATE queue_messages SET runs = 11 WHERE id = $1", id)
	runDue(t, w, 1)
	if ran {
		t.Error("the handler ran after the retries were used up")
	}
	if got := deadLetters(t, pool); len(got) != 1 || got[0] != "the message did not finish in 11 runs" {
		t.Fatalf("dead letters = %q", got)
	}
}

func TestMaintenancePurgesOldDeadLetters(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	w := newWorker(pool, io.Discard)
	// A dead letter stays for 7 days.
	exec(t, pool, `
		INSERT INTO queue_messages (type, payload, dead_at, last_error) VALUES
			('test.old', '{}', now() - interval '7 days 1 minute', 'boom'),
			('test.recent', '{}', now() - interval '7 days' + interval '1 minute', 'boom')`)
	runDue(t, w, 0)
	var left string
	if err := pool.QueryRow(t.Context(), "SELECT string_agg(type, ',') FROM queue_messages").Scan(&left); err != nil {
		t.Fatalf("reading messages: %v", err)
	}
	if left != "test.recent" {
		t.Fatalf("messages left = %q, want test.recent", left)
	}
}

// TestClaimLeasesTheMessage reads the row while its handler runs. The
// claim counts the run and moves run_at to the end of the lease: the
// longest handler timeout plus 1 minute.
func TestClaimLeasesTheMessage(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	w := newWorker(pool, io.Discard)
	w.Handle("test.short", time.Minute, noop)
	var runs int
	var lease time.Duration
	w.Handle("test.lease", 5*time.Minute, func(ctx context.Context, msg queue.Message) error {
		return pool.QueryRow(ctx, "SELECT runs, run_at - now() FROM queue_messages WHERE id = $1", msg.ID).Scan(&runs, &lease)
	})
	send(t, pool, "test.lease", nil)
	runDue(t, w, 1)
	if runs != 1 || lease > 6*time.Minute || lease < 6*time.Minute-10*time.Second {
		t.Fatalf("during the run: runs %d, lease %v; want 1, 6m", runs, lease)
	}
}

// TestLateResultDoesNotChangeTheNextRun simulates a handler that ran past
// its lease: another worker claimed the message during the run. The late
// result must not delete the message of the other worker.
func TestLateResultDoesNotChangeTheNextRun(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	w := newWorker(pool, io.Discard)
	w.Handle("test.late", time.Minute, func(ctx context.Context, msg queue.Message) error {
		_, err := pool.Exec(ctx, "UPDATE queue_messages SET runs = runs + 1 WHERE id = $1", msg.ID)
		return err
	})
	send(t, pool, "test.late", nil)
	if _, err := w.RunDue(t.Context()); err == nil || !strings.Contains(err.Error(), "lost the lease") {
		t.Fatalf("RunDue = %v, want an error for the lost lease", err)
	}
	if n := count(t, pool, "SELECT count(*) FROM queue_messages WHERE runs = 2 AND dead_at IS NULL"); n != 1 {
		t.Fatalf("messages of the other worker = %d, want 1", n)
	}
}

func TestDueMessagesRunInRunAtOrder(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	w := newWorker(pool, io.Discard)
	var order []int64
	w.Handle("test.order", time.Minute, func(_ context.Context, msg queue.Message) error {
		order = append(order, msg.ID)
		return nil
	})
	// The run times do not follow the ids: neither id order matches.
	first := send(t, pool, "test.order", nil)
	second := send(t, pool, "test.order", nil)
	third := send(t, pool, "test.order", nil)
	exec(t, pool, "UPDATE queue_messages SET run_at = now() - interval '1 minute' WHERE id = $1", first)
	exec(t, pool, "UPDATE queue_messages SET run_at = now() - interval '2 minutes' WHERE id = $1", second)
	runDue(t, w, 3)
	if want := []int64{second, first, third}; !slices.Equal(order, want) {
		t.Fatalf("order = %v, want %v: the earlier run_at first", order, want)
	}
}

// TestWorkersClaimEachMessageOnce runs many workers on one database at the
// same time, as many processes do.
func TestWorkersClaimEachMessageOnce(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	const messages = 200
	exec(t, pool, "INSERT INTO queue_messages (type, payload) SELECT 'test.once', '{}' FROM generate_series(1, $1)", messages)

	var mu sync.Mutex
	runs := map[int64]int{}
	var wg sync.WaitGroup
	for range 4 {
		w := newWorker(pool, io.Discard)
		w.Handle("test.once", time.Minute, func(_ context.Context, msg queue.Message) error {
			mu.Lock()
			defer mu.Unlock()
			runs[msg.ID]++
			return nil
		})
		wg.Go(func() {
			if _, err := w.RunDue(t.Context()); err != nil {
				t.Errorf("RunDue: %v", err)
			}
		})
	}
	wg.Wait()
	if len(runs) != messages {
		t.Fatalf("messages that ran = %d, want %d", len(runs), messages)
	}
	for id, n := range runs {
		if n != 1 {
			t.Fatalf("message %d ran %d times, want 1", id, n)
		}
	}
}

func TestLogsOmitThePayload(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	var logs logBuffer
	w := newWorker(pool, &logs)
	w.Handle("test.private", time.Minute, func(context.Context, queue.Message) error {
		return queue.Permanent(errors.New("private-cause"))
	})
	id := send(t, pool, "test.private", map[string]string{"note": "private-value"})
	runDue(t, w, 1)
	out := logs.String()
	if strings.Contains(out, "private-value") || strings.Contains(out, "private-cause") || !strings.Contains(out, `"error_type":`) {
		t.Errorf("want only the error type:\n%s", out)
	}
	for _, want := range []string{`"message_type":"test.private"`, `"message_id":` + jsonInt(id), `"message_retries":0`} {
		if !strings.Contains(out, want) {
			t.Errorf("log does not contain %s:\n%s", want, out)
		}
	}
}

func jsonInt(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func TestHandleAndSchedulePanicOnBadRegistrations(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		reg  func(w *queue.Worker)
	}{
		{"invalid type", func(w *queue.Worker) { w.Handle("Bad", time.Minute, noop) }},
		{"second handler", func(w *queue.Worker) { w.Handle("test.a", time.Minute, noop) }},
		{"zero timeout", func(w *queue.Worker) { w.Handle("test.b", 0, noop) }},
		{"nil handler", func(w *queue.Worker) { w.Handle("test.b", time.Minute, nil) }},
		{"schedule without handler", func(w *queue.Worker) { w.Schedule("test.b", time.Hour, 0) }},
		{"short interval", func(w *queue.Worker) { w.Schedule("test.a", time.Second, 0) }},
		{"offset too large", func(w *queue.Worker) { w.Schedule("test.a", time.Hour, time.Hour) }},
		{"negative offset", func(w *queue.Worker) { w.Schedule("test.a", time.Hour, -time.Second) }},
		{"second schedule", func(w *queue.Worker) {
			w.Schedule("test.a", time.Hour, 0)
			w.Schedule("test.a", time.Hour, 0)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := queue.NewWorker(nil, slog.New(slog.DiscardHandler), nil)
			w.Handle("test.a", time.Minute, noop)
			defer func() {
				if recover() == nil {
					t.Fatal("no panic")
				}
			}()
			tt.reg(w)
		})
	}
}

// TestResultsHaveMetricsAndQueryCounts checks the message metrics and the
// summary record of a message: its duration and the queries of its
// handler.
func TestResultsHaveMetricsAndQueryCounts(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	send(t, pool, "test.query", nil)
	var logs logBuffer
	reg := metrics.New()
	w := queue.NewWorker(pool, logging.New(&logs, slog.LevelInfo, logging.JSON), reg)
	w.Handle("test.query", time.Minute, func(ctx context.Context, _ queue.Message) error {
		_, err := pool.Exec(ctx, "SELECT 1")
		return err
	})
	runDue(t, w, 1)

	if got := reg.Value("queue_messages_total", "test.query", "done"); got != 1 {
		t.Errorf("queue_messages_total = %v, want 1", got)
	}
	if got := reg.Value("queue_message_duration_seconds", "test.query"); got != 1 {
		t.Errorf("queue_message_duration_seconds count = %v, want 1", got)
	}
	for _, want := range []string{`"msg":"message done"`, `"duration_ms":`, `"db_ms":`, `"message_type":"test.query"`} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("the logs have no %s:\n%s", want, logs.String())
		}
	}
}
