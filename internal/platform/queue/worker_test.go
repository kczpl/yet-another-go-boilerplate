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
	db := testdb.New(t)
	c := &clock{start: time.Date(2026, 12, 5, 10, 30, 0, 0, time.UTC)}
	var slots []time.Time
	workers := make([]*queue.Worker, 2)
	for i := range workers {
		workers[i] = newWorker(db, c, io.Discard)
		workers[i].Handle("test.tick", time.Minute, slotRecorder(t, &slots))
		workers[i].Schedule("test.tick", time.Hour, 0)
	}

	runDue(t, workers[0], 1)
	runDue(t, workers[1], 0)
	c.Add(time.Hour)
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
			db := testdb.New(t)
			var slots []time.Time
			w := newWorker(db, &clock{start: tt.now}, io.Discard)
			w.Handle("test.tick", time.Minute, slotRecorder(t, &slots))
			w.Schedule("test.tick", tt.every, tt.offset)
			runDue(t, w, 1)
			if !slots[0].Equal(tt.want) {
				t.Fatalf("slot = %v, want %v", slots[0], tt.want)
			}
		})
	}
}

func TestRunHandlesMessagesUntilTheContextEnds(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	var logs logBuffer
	w := newWorker(db, newClock(), &logs)
	done := make(chan queue.Message, 1)
	w.Handle("test.run", time.Minute, func(_ context.Context, msg queue.Message) error {
		done <- msg
		return nil
	})
	// Run starts with the maintenance.
	exec(t, db, `
		INSERT INTO queue_messages (type, payload, dead_at, last_error)
		VALUES ('test.old', '{}', strftime('%Y-%m-%dT%H:%M:%fZ', 'now', '-8 days'), 'boom')`)
	ctx, cancel := context.WithCancel(t.Context())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		w.Run(ctx)
	}()

	id := send(t, db, "test.run", nil)
	if msg := <-done; msg.ID != id {
		t.Fatalf("handled message %d, want %d", msg.ID, id)
	}
	cancel()
	<-stopped
	if n := count(t, db, "SELECT count(*) FROM queue_messages WHERE type = 'test.old'"); n != 0 {
		t.Errorf("old dead letters = %d, want 0 after the maintenance of Run", n)
	}
	for _, want := range []string{"worker started", "message done", "worker stopped"} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("log does not contain %q:\n%s", want, logs.String())
		}
	}
}

// TestRunFinishesTheRunningMessageInTheGracePeriod stops Run while a
// handler runs. The handler finishes inside the grace period, so the
// message is done.
func TestRunFinishesTheRunningMessageInTheGracePeriod(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	w := newWorker(db, newClock(), io.Discard)
	started, release := make(chan struct{}), make(chan struct{})
	w.Handle("test.slow", time.Minute, func(ctx context.Context, _ queue.Message) error {
		close(started)
		<-release
		return ctx.Err()
	})
	send(t, db, "test.slow", nil)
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
	if n := count(t, db, "SELECT count(*) FROM queue_messages"); n != 0 {
		t.Fatalf("messages = %d, want 0: the handler finished in the grace period", n)
	}
}

// TestRunStopReturnsTheMessageWithoutARetry stops Run while a handler
// waits for its context. After the grace period, the context ends, and
// the message returns to the queue without the cost of a retry.
func TestRunStopReturnsTheMessageWithoutARetry(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	var logs logBuffer
	w := newWorker(db, newClock(), &logs)
	queue.SetShutdownGrace(w, 10*time.Millisecond)
	started := make(chan struct{})
	w.Handle("test.stuck", time.Minute, func(ctx context.Context, _ queue.Message) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	})
	send(t, db, "test.stuck", nil)
	ctx, cancel := context.WithCancel(t.Context())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		w.Run(ctx)
	}()

	<-started
	cancel()
	<-stopped
	if n := count(t, db, "SELECT count(*) FROM queue_messages WHERE runs = 0 AND dead_at IS NULL AND last_error IS NULL"); n != 1 {
		t.Fatalf("returned messages = %d, want 1 with no counted run", n)
	}
	if !strings.Contains(logs.String(), "message stopped; it returns to the queue") {
		t.Errorf("log has no stop record:\n%s", logs.String())
	}
	// The next worker runs the message as a first run.
	next := newWorker(db, newClock(), io.Discard)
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
