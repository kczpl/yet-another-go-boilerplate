---
paths:
  - "internal/**/jobs*.go"
  - "internal/app/worker*.go"
  - "internal/platform/queue/**"
---

# Background jobs

The application branches implement the queue in their own database.
See [database](database.md) for transactions and queue operations.

- Follow `internal/auth/jobs.go`. Register `Jobs(w, svc)` in
  `app.NewWorker`. A handler decodes the payload and calls the service.
  The worker records the result once. Keep business rules in the service.
- Name a type `<feature>.<action>`. Use 1 to 100 lowercase ASCII letters,
  digits, underscores or dots. Keep old handlers until old messages drain.
  Register a handler before its UTC schedule. Use `Schedule` for recurring
  work. The scheduler skips missed slots. A slot can run more than once.
- Call `queue.Send` in the repository transaction that changes the data.
  Store IDs and small values. Keep secrets and private text out of
  payloads and errors. The worker stores errors in dead letters.
- Delivery is at least once. Make repeated and concurrent runs safe.
  Check current state or use an idempotency key before external effects.
  Do not depend on order. Run model calls outside transactions.
- Set a deadline per handler. Stop when the context ends. Use
  `queue.Permanent` for failures that a retry cannot fix. Test duplicate
  delivery, retries, cancellation and rollback with the real queue.
- PostgreSQL uses a separate `api worker` process. Set its environment,
  connection budget and shutdown grace period. SQLite runs the worker
  in the API process. Keep each job short because jobs run in sequence.
  Monitor dead letters and the age of the oldest due message.

## Delivery and shutdown

- A claim moves `run_at` to the end of the lease and counts the run.
  A crash leaves the message available after the lease. A PostgreSQL
  worker handles up to four jobs in parallel across a shared queue.
- Retries start at 15 seconds and double to one hour, plus jitter.
  After ten retries the row becomes a dead letter. Retain the reason
  in `last_error`. The worker removes dead letters after seven days.
- On shutdown stop new claims and allow active jobs ten seconds.
  Return interrupted messages to the queue without a retry charge.
  Give the PostgreSQL worker at least 15 seconds before forced exit.
