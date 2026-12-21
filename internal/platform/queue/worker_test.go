package queue_test

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/queue"
	"github.com/kczpl/yet-another-go-boilerplate/internal/testdb"
)

// slotRecorder returns a handler that stores the slot of each scheduled
// message in slots.
func slotRecorder(t *testing.T, slots *[]time.Time) queue.Handler {
	return func(_ context.Context, msg queue.Message) error {
		var p struct{ Slot time.Time }
		if err := json.Unmarshal(msg.Payload, &p); err != nil {
			t.Errorf("decoding the slot: %v", err)
		}
		*slots = append(*slots, p.Slot)
		return nil
	}
}

// TestScheduleSendsEachSlotOnce runs two workers on one database, as two
// processes during a deploy.
func TestScheduleSendsEachSlotOnce(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	now := time.Date(2026, 12, 5, 10, 30, 0, 0, time.UTC)
	var slots []time.Time
	workers := make([]*queue.Worker, 2)
	for i := range workers {
		workers[i] = newWorker(pool, io.Discard)
		queue.SetClock(workers[i], func() time.Time { return now })
		workers[i].Handle("test.tick", time.Minute, slotRecorder(t, &slots))
		workers[i].Schedule("test.tick", time.Hour, 0)
	}

	runDue(t, workers[0], 1)
	runDue(t, workers[1], 0)
	now = now.Add(time.Hour)
	runDue(t, workers[1], 1)
	runDue(t, workers[0], 0)

	want := []time.Time{
		time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC),
		time.Date(2026, 12, 5, 11, 0, 0, 0, time.UTC),
	}
	if len(slots) != len(want) || !slots[0].Equal(want[0]) || !slots[1].Equal(want[1]) {
		t.Fatalf("slots = %v, want %v", slots, want)
	}
}

func TestScheduleSlotTimes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name          string
		now           time.Time
		every, offset time.Duration
		want          time.Time
	}{
		{"daily at 03:00 after 03:00", time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC), 24 * time.Hour, 3 * time.Hour,
			time.Date(2026, 12, 5, 3, 0, 0, 0, time.UTC)},
		{"daily at 03:00 before 03:00", time.Date(2026, 12, 5, 2, 0, 0, 0, time.UTC), 24 * time.Hour, 3 * time.Hour,
			time.Date(2026, 12, 4, 3, 0, 0, 0, time.UTC)},
		// 2026-12-05 is a Saturday. The week starts on Monday, 2026-11-30.
		{"weekly", time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC), 7 * 24 * time.Hour, 0,
			time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)},
		{"other time zone", time.Date(2026, 12, 5, 1, 0, 0, 0, time.FixedZone("CET", 3600)), 24 * time.Hour, 0,
			time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			pool := testdb.New(t)
			var slots []time.Time
			w := newWorker(pool, io.Discard)
			queue.SetClock(w, func() time.Time { return tt.now })
			w.Handle("test.tick", time.Minute, slotRecorder(t, &slots))
			w.Schedule("test.tick", tt.every, tt.offset)
			runDue(t, w, 1)
			if !slots[0].Equal(tt.want) {
				t.Fatalf("slot = %v, want %v", slots[0], tt.want)
			}
		})
	}
}

// TestRunDoesAllWorkUntilTheContextEnds runs a sent message, a scheduled
// message, and the maintenance. The maintenance comes before the first
// slot, so it is done when the scheduled message arrives.
func TestRunDoesAllWorkUntilTheContextEnds(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	var logs logBuffer
	w := newWorker(pool, &logs)
	sent, scheduled := make(chan int64, 1), make(chan int64, 1)
	w.Handle("test.sent", time.Minute, func(_ context.Context, msg queue.Message) error {
		sent <- msg.ID
		return nil
	})
	w.Handle("test.scheduled", time.Minute, func(_ context.Context, msg queue.Message) error {
		scheduled <- msg.ID
		return nil
	})
	w.Schedule("test.scheduled", time.Hour, 0)
	exec(t, pool, `
		INSERT INTO queue_messages (type, payload, dead_at, last_error)
		VALUES ('test.old', '{}', now() - interval '8 days', 'boom')`)
	ctx, cancel := context.WithCancel(t.Context())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		w.Run(ctx)
	}()

	want := send(t, pool, "test.sent", nil)
	if got := <-sent; got != want {
		t.Fatalf("handled message %d, want %d", got, want)
	}
	<-scheduled
	cancel()
	<-stopped
	if n := count(t, pool, "SELECT count(*) FROM queue_messages"); n != 0 {
		t.Errorf("messages = %d, want 0: two are done, and the old dead letter is gone", n)
	}
	for _, want := range []string{"worker started", "message done", "worker stopped"} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("log does not contain %q:\n%s", want, logs.String())
		}
	}
}

// TestSlowHandlerDoesNotStopTheOthers runs a handler that waits for a later
// message. It returns only when one worker runs both at the same time.
func TestSlowHandlerDoesNotStopTheOthers(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	w := newWorker(pool, io.Discard)
	quickRan, slowRan := make(chan struct{}), make(chan struct{})
	w.Handle("test.slow", time.Minute, func(ctx context.Context, _ queue.Message) error {
		select {
		case <-quickRan:
			close(slowRan)
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	w.Handle("test.quick", time.Minute, func(context.Context, queue.Message) error {
		close(quickRan)
		return nil
	})
	send(t, pool, "test.slow", nil)
	send(t, pool, "test.quick", nil)
	ctx, cancel := context.WithCancel(t.Context())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		w.Run(ctx)
	}()
	<-slowRan
	cancel()
	<-stopped
}

// TestRunFinishesTheRunningMessageInTheGracePeriod stops Run while a
// handler runs. The handler finishes inside the grace period, so the
// message is done.
func TestRunFinishesTheRunningMessageInTheGracePeriod(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	w := newWorker(pool, io.Discard)
	started, release := make(chan struct{}), make(chan struct{})
	w.Handle("test.slow", time.Minute, func(ctx context.Context, _ queue.Message) error {
		close(started)
		<-release
		return ctx.Err()
	})
	send(t, pool, "test.slow", nil)
	ctx, cancel := context.WithCancel(t.Context())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		w.Run(ctx)
	}()

	<-started
	cancel()
	close(release)
	<-stopped
	if n := count(t, pool, "SELECT count(*) FROM queue_messages"); n != 0 {
		t.Fatalf("messages = %d, want 0: the handler finished in the grace period", n)
	}
}

// TestRunStopReturnsTheMessageWithoutARetry stops Run while a handler
// waits for its context. After the grace period, the context ends, and
// the message returns to the queue without the cost of a retry.
func TestRunStopReturnsTheMessageWithoutARetry(t *testing.T) {
	t.Parallel()
	pool := testdb.New(t)
	var logs logBuffer
	w := newWorker(pool, &logs)
	queue.SetShutdownGrace(w, 10*time.Millisecond)
	started := make(chan struct{})
	w.Handle("test.stuck", time.Minute, func(ctx context.Context, _ queue.Message) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	})
	send(t, pool, "test.stuck", nil)
	ctx, cancel := context.WithCancel(t.Context())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		w.Run(ctx)
	}()

	<-started
	cancel()
	<-stopped
	if n := count(t, pool, "SELECT count(*) FROM queue_messages WHERE runs = 0 AND dead_at IS NULL AND last_error IS NULL"); n != 1 {
		t.Fatalf("returned messages = %d, want 1 with no counted run", n)
	}
	if !strings.Contains(logs.String(), "message stopped; it returns to the queue") {
		t.Errorf("log has no stop record:\n%s", logs.String())
	}
	// The next worker runs the message as a first run.
	next := newWorker(pool, io.Discard)
	var retries []int
	next.Handle("test.stuck", time.Minute, func(_ context.Context, msg queue.Message) error {
		retries = append(retries, msg.Retries)
		return nil
	})
	runDue(t, next, 1)
	if len(retries) != 1 || retries[0] != 0 {
		t.Fatalf("retries = %v, want [0]", retries)
	}
}
