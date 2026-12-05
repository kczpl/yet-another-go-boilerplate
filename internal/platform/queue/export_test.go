package queue

import "time"

// SetClock replaces the clock of the worker, so a test can move to a due
// retry or to the next slot without a wait. Send uses the SQL clock.
func SetClock(w *Worker, now func() time.Time) {
	w.now = now
}

// SetShutdownGrace replaces the grace period that Run gives to a running
// handler.
func SetShutdownGrace(w *Worker, grace time.Duration) {
	w.grace = grace
}

// SetPollInterval replaces the wait of an idle worker.
func SetPollInterval(w *Worker, poll time.Duration) {
	w.poll = poll
}
