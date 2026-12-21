package queue

import "time"

// SetClock replaces the clock of the schedules, so a test can move to the
// next slot without a wait. The messages use the clock of the database.
func SetClock(w *Worker, now func() time.Time) {
	w.now = now
}

// SetShutdownGrace replaces the grace period that Run gives to the running
// handlers.
func SetShutdownGrace(w *Worker, grace time.Duration) {
	w.grace = grace
}

// SetPollInterval replaces the wait of an idle worker.
func SetPollInterval(w *Worker, poll time.Duration) {
	w.poll = poll
}
