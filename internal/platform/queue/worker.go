package queue

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"math/rand/v2"
	"slices"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/logging"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/metrics"
)

const (
	// concurrency is the number of messages that one worker process runs
	// at the same time. A slow message, for example a model call, then
	// does not stop the others. Start more processes to run more.
	concurrency = 4
	// pollInterval is the wait of an idle worker before it asks for due
	// messages again, and the period of the schedule check.
	pollInterval = time.Second
	// maintenanceInterval is the period of the purge of old dead letters.
	maintenanceInterval = time.Minute
	// errorDelay is the wait after a failed query, for example while the
	// database restarts.
	errorDelay = 5 * time.Second
	// leaseMargin is added to the longest handler timeout. A running
	// message is not due until its lease ends. After a crash, the message
	// becomes due again at the end of the lease.
	leaseMargin = time.Minute
	// queryTimeout limits the queries of the worker, also when the network
	// is down and the statement_timeout of the server does not help.
	queryTimeout = 10 * time.Second
	// shutdownGrace is the time that the running handlers get after the
	// end of the Run context. Then their contexts end. Keep the stop grace
	// period of the container longer (docker-compose.yml: 15s).
	shutdownGrace = 10 * time.Second
	// shutdownHardLimit is the time that the handlers get to return after
	// their contexts end.
	shutdownHardLimit = 2 * time.Second
	// keepDead is the retention time of the dead letters.
	keepDead = 7 * 24 * time.Hour
)

// Worker runs the handlers of the message types. Register all handlers
// and schedules before Run or RunDue.
type Worker struct {
	db        *pgxpool.Pool
	logger    *slog.Logger
	metrics   workerMetrics
	handlers  map[string]registration
	schedules []*schedule

	now   func() time.Time
	grace time.Duration
	poll  time.Duration
}

type registration struct {
	handler Handler
	timeout time.Duration
}

type schedule struct {
	typ           string
	every, offset time.Duration
	// last is the last slot that this worker handled. The row in
	// queue_schedules is the source of truth across the workers.
	last time.Time
}

// result is the result of one run.
type result struct {
	err  error
	took time.Duration
	// queries and dbTime count the database queries of the handler run.
	queries int
	dbTime  time.Duration
	// delay is the wait before the next run of a failed message.
	delay time.Duration
	// dead marks a message that becomes a dead letter.
	dead bool
	// stopped marks a run that the end of the handler context stopped.
	stopped bool
}

// workerMetrics holds the metrics of the message results.
type workerMetrics struct {
	messages *metrics.Counter
	duration *metrics.Histogram
}

// NewWorker returns a worker without handlers. It records the message
// metrics in reg; a nil reg discards them.
func NewWorker(db *pgxpool.Pool, logger *slog.Logger, reg *metrics.Registry) *Worker {
	return &Worker{
		db:     db,
		logger: logger,
		metrics: workerMetrics{
			messages: reg.Counter("queue_messages_total", "Number of handled messages by type and outcome (done, stopped, retry, dead).", "type", "outcome"),
			duration: reg.Histogram("queue_message_duration_seconds", "Duration of the handler runs by type.", metrics.DurationBuckets(), "type"),
		},
		handlers: map[string]registration{},
		now:      time.Now,
		grace:    shutdownGrace,
		poll:     pollInterval,
	}
}

// Handle registers the handler of the message type typ. Each run gets
// timeout. Handle panics on an invalid type, a second handler for one
// type, or a timeout that is not positive.
func (w *Worker) Handle(typ string, timeout time.Duration, h Handler) {
	switch {
	case !validName(typ):
		panic(fmt.Sprintf("queue: invalid message type %q", typ))
	case w.handlers[typ].handler != nil:
		panic(fmt.Sprintf("queue: a second handler for %s", typ))
	case timeout <= 0 || h == nil:
		panic(fmt.Sprintf("queue: %s needs a handler and a positive timeout", typ))
	}
	w.handlers[typ] = registration{handler: h, timeout: timeout}
}

// Schedule sends a message of type typ once in each interval of length
// every. The slots start at offset after the start of each interval, in
// UTC: with every = 24h and offset = 3h, the message goes out daily at
// 03:00 UTC. A weekly interval starts on Monday.
//
// The row of typ in queue_schedules keeps the last slot, so each slot
// goes out once, also when many workers run. A retry or a crash can run
// the message again, as for every message. Two slots can run at the same
// time when a run takes longer than the interval. A worker sends the
// current slot when it starts, but nobody sends the slots that passed
// while no worker ran. The payload is {"slot": "<RFC 3339>"}.
//
// Schedule panics when typ has no handler, when typ has a schedule, when
// every is less than 1 minute, or when offset is not in [0, every).
func (w *Worker) Schedule(typ string, every, offset time.Duration) {
	switch {
	case w.handlers[typ].handler == nil:
		panic(fmt.Sprintf("queue: schedule %s without a handler", typ))
	case every < time.Minute || offset < 0 || offset >= every:
		panic(fmt.Sprintf("queue: schedule %s needs every >= 1m and 0 <= offset < every", typ))
	case slices.ContainsFunc(w.schedules, func(s *schedule) bool { return s.typ == typ }):
		panic(fmt.Sprintf("queue: a second schedule for %s", typ))
	}
	w.schedules = append(w.schedules, &schedule{typ: typ, every: every, offset: offset})
}

// Run runs the worker until ctx ends. It runs up to 4 due messages at the
// same time. Each second it sends the due schedule slots, and each minute
// it deletes the dead letters that are older than 7 days. It logs a failed
// query and tries again later.
//
// When ctx ends, the worker takes no new message, and the running handlers
// get up to 10 seconds. After that their contexts end. A stopped message
// returns to the queue, and the stopped run does not count as a retry.
func (w *Worker) Run(ctx context.Context) {
	w.logger.Info("worker started", "message_types", slices.Sorted(maps.Keys(w.handlers)), "concurrency", concurrency)
	// The handlers do not end with ctx. They get the grace period first.
	handlerCtx, stopHandlers := context.WithCancel(context.WithoutCancel(ctx))
	defer stopHandlers()
	var running sync.WaitGroup
	running.Go(func() { w.upkeep(ctx) })
	for range concurrency {
		running.Go(func() { w.consume(ctx, handlerCtx) })
	}
	<-ctx.Done()
	w.drain(&running, stopHandlers)
	w.logger.Info("worker stopped")
}

// RunDue runs one pass of the worker without a wait: it runs the
// maintenance, sends the due schedule slots, and runs every due message.
// It returns the number of messages that it handled. Tests use it in
// place of Run.
func (w *Worker) RunDue(ctx context.Context) (int, error) {
	if err := w.maintain(ctx); err != nil {
		return 0, err
	}
	if err := w.sendSchedules(ctx); err != nil {
		return 0, err
	}
	return w.runDue(ctx, ctx)
}

// upkeep runs the maintenance and sends the due schedule slots until ctx
// ends.
func (w *Worker) upkeep(ctx context.Context) {
	var maintained time.Time
	for ctx.Err() == nil {
		delay := w.poll
		queryCtx, cancel := context.WithTimeout(ctx, queryTimeout)
		if time.Since(maintained) >= maintenanceInterval {
			maintained = time.Now()
			w.logError(ctx, "running the maintenance", w.maintain(queryCtx))
		}
		if err := w.sendSchedules(queryCtx); err != nil {
			w.logError(ctx, "sending the scheduled messages", err)
			delay = errorDelay
		}
		cancel()
		sleep(ctx, delay)
	}
}

// consume runs due messages one after another until ctx ends. The handlers
// use handlerCtx, which ends later than ctx.
func (w *Worker) consume(ctx, handlerCtx context.Context) {
	for ctx.Err() == nil {
		delay := w.poll
		if _, err := w.runDue(ctx, handlerCtx); err != nil {
			w.logError(ctx, "running the due messages", err)
			delay = errorDelay
		}
		sleep(ctx, delay)
	}
}

// runDue runs the due messages until no message is due or ctx ends. It
// returns the number of messages that it handled.
func (w *Worker) runDue(ctx, handlerCtx context.Context) (int, error) {
	lease := w.lease()
	handled := 0
	for ctx.Err() == nil {
		// The end of ctx does not stop a claim: a stopped claim can commit
		// and still return an error, and the message then waits for its
		// lease. A claim that runs at the stop runs its message in the
		// grace period.
		claimCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), queryTimeout)
		msg, found, err := claim(claimCtx, w.db, lease)
		cancel()
		if err != nil {
			return handled, fmt.Errorf("claiming a message: %w", err)
		}
		if !found {
			return handled, nil
		}
		handled++
		if err := w.handle(handlerCtx, msg); err != nil {
			return handled, err
		}
	}
	return handled, nil
}

// handle runs the handler of msg and stores the result. A message that
// did not finish in its earlier runs, for example because the process
// crashed, becomes a dead letter when it has no retry left: its handler
// does not run again.
func (w *Worker) handle(ctx context.Context, msg Message) error {
	ctx = messageContext(ctx, msg)
	var r result
	if msg.Retries > maxRetries {
		r = result{err: fmt.Errorf("the message did not finish in %d runs", msg.Retries), dead: true}
	} else {
		r = w.run(ctx, msg)
	}
	// The result must reach the database also after ctx ends.
	storeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), queryTimeout)
	defer cancel()
	if err := store(storeCtx, w.db, msg, r); err != nil {
		return fmt.Errorf("storing the result of message %d: %w", msg.ID, err)
	}
	w.logResult(ctx, msg, r)
	return nil
}

// run runs the handler of msg and sorts its error.
func (w *Worker) run(ctx context.Context, msg Message) result {
	start := time.Now()
	runCtx, stats := logging.WithStats(ctx)
	r := result{err: w.runHandler(runCtx, msg)}
	r.took = time.Since(start)
	r.queries, r.dbTime = stats.Queries()
	switch {
	case r.err == nil:
	case ctx.Err() != nil:
		// An error after the end of ctx comes from the stop, not from the
		// message.
		r.stopped = true
	case isPermanent(r.err) || msg.Retries >= maxRetries:
		r.dead = true
	default:
		r.delay = backoff(msg.Retries)
	}
	return r
}

// runHandler runs the handler of msg with its timeout. A type without a
// handler is an error. A panic becomes an error, so the message retries
// and the worker continues.
func (w *Worker) runHandler(ctx context.Context, msg Message) (err error) {
	reg, ok := w.handlers[msg.Type]
	if !ok {
		return fmt.Errorf("no handler for the message type %q", msg.Type)
	}
	ctx, cancel := context.WithTimeout(ctx, reg.timeout)
	defer cancel()
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("handler panic: %v", p)
		}
	}()
	return reg.handler(ctx, msg)
}

// lease returns the time for which a claimed message is not due: the
// longest handler timeout plus leaseMargin.
func (w *Worker) lease() time.Duration {
	longest := time.Duration(0)
	for _, reg := range w.handlers {
		longest = max(longest, reg.timeout)
	}
	return longest + leaseMargin
}

// sendSchedules sends the current slot of each schedule once.
func (w *Worker) sendSchedules(ctx context.Context) error {
	now := w.now()
	for _, s := range w.schedules {
		slot := now.Add(-s.offset).Truncate(s.every).Add(s.offset).UTC()
		if !slot.After(s.last) {
			continue
		}
		payload, err := json.Marshal(map[string]time.Time{"slot": slot})
		if err != nil {
			return err
		}
		sent, err := sendSlot(ctx, w.db, s.typ, slot, payload)
		if err != nil {
			return fmt.Errorf("sending the schedule %s: %w", s.typ, err)
		}
		s.last = slot
		if sent {
			w.logger.InfoContext(ctx, "scheduled message sent", "message_type", s.typ, "slot", slot)
		}
	}
	return nil
}

// maintain deletes the old dead letters.
func (w *Worker) maintain(ctx context.Context) error {
	if err := purgeDead(ctx, w.db, keepDead); err != nil {
		return fmt.Errorf("purging the dead letters: %w", err)
	}
	return nil
}

// drain waits for the running handlers. When the grace period ends first,
// it ends the handler contexts and waits a short time more. A handler that
// ignores its context can still run then.
func (w *Worker) drain(running *sync.WaitGroup, stopHandlers context.CancelFunc) {
	done := make(chan struct{})
	go func() {
		running.Wait()
		close(done)
	}()
	select {
	case <-done:
		return
	case <-time.After(w.grace):
	}
	stopHandlers()
	select {
	case <-done:
		w.logger.Info("worker ended the running handlers after the grace period")
	case <-time.After(shutdownHardLimit):
		w.logger.Error("the worker did not stop in time")
	}
}

// messageContext adds the log attributes of msg to ctx.
func messageContext(ctx context.Context, msg Message) context.Context {
	return logging.WithAttrs(ctx,
		slog.Int64("message_id", msg.ID),
		slog.String("message_type", msg.Type),
		slog.Int("message_retries", msg.Retries))
}

// logResult logs the stored result of one run and records its metrics.
// It never logs the payload.
func (w *Worker) logResult(ctx context.Context, msg Message, r result) {
	outcome := "done"
	took, dbTime := logging.Millis(r.took), logging.Millis(r.dbTime)
	switch {
	case r.err == nil:
		w.logger.InfoContext(ctx, "message done", "duration_ms", took, "db_queries", r.queries, "db_ms", dbTime)
	case r.stopped:
		outcome = "stopped"
		w.logger.InfoContext(ctx, "message stopped; it returns to the queue", "duration_ms", took, "db_queries", r.queries, "db_ms", dbTime)
	case r.dead:
		outcome = "dead"
		w.logger.ErrorContext(ctx, "message failed; it goes to the dead letter queue",
			"duration_ms", took, "db_queries", r.queries, "db_ms", dbTime, "error_type", logging.ErrorType(r.err))
	default:
		outcome = "retry"
		w.logger.WarnContext(ctx, "message failed; it will retry",
			"duration_ms", took, "db_queries", r.queries, "db_ms", dbTime, "error_type", logging.ErrorType(r.err), "retry_in_ms", logging.Millis(r.delay))
	}
	typ := msg.Type
	if _, ok := w.handlers[typ]; !ok {
		typ = "unknown"
	}
	w.metrics.messages.Inc(typ, outcome)
	w.metrics.duration.Observe(r.took.Seconds(), typ)
}

// logError logs err. It ignores a nil error and an error after the end of
// ctx, because the shutdown cancels the queries.
func (w *Worker) logError(ctx context.Context, msg string, err error) {
	if err != nil && ctx.Err() == nil {
		w.logger.Error(msg, "error_type", logging.ErrorType(err))
	}
}

// backoff returns the delay before the next run after retries failed
// runs: 15s, 30s, 1m, and so on up to 1h, plus up to 25% random jitter.
// The 10 retries wait about 3 hours in total.
// The jitter spreads the retries of messages that failed together.
func backoff(retries int) time.Duration {
	d := min(15*time.Second<<min(max(retries, 0), 10), time.Hour)
	return d + rand.N(d/4)
}

// sleep waits for d or until ctx ends.
func sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}
