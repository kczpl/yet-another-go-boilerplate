---
paths:
  - "**/*_test.go"
  - "internal/testdb/**/*.go"
---

# Testing Rules

Tests run against a **real SQLite database** — never mock the database.

## The testdb Pattern

```go
db := testdb.New(t) // private, fully migrated SQLite file in t.TempDir()
```

- `testdb.New` creates a new file in the temporary directory of the test
  and applies the migrations (a few ms), so every test owns a pristine
  database. Commits are fine; there is no shared state and no rollback
  trickery. The file goes away with the temporary directory.
- `t.Parallel()` is safe and encouraged — databases are independent.
- The tests need no server and no Docker.
- `testdb.New` opens the file with `database.Open`, so tests get the
  production settings, for example `foreign_keys` and `busy_timeout`.
- `testdb.NewAt(t, path)` takes the path of the file. Use it when a test
  opens the file a second time, for example through `run` in `cmd/api`
  or as a second process.

## The Race Detector

- `just test` runs `go test -race -shuffle=on ./...`. The race detector is
  always on; code that fails under `-race` is broken, not "flaky".
- Never "fix" a race with `time.Sleep` — synchronize explicitly.
- `-shuffle=on` runs the tests and the benchmarks of each package in a
  random order. A test must not depend on the state that another test
  leaves. A failed run prints its seed (`-test.shuffle <seed>`).
  `just test -shuffle=<seed>` runs the same order again.

## What to Test Where

- `internal/app/*_test.go` — user-visible flows through the **full
  handler**: build it with `app.New` exactly as `cmd/api` does (middleware +
  sessions + CSRF + routes), drive it with `httptest`, assert on status
  codes, redirects, and rendered HTML. Test both paths for every mutation:
  htmx (fragment swap) and the plain form (redirect / full page) —
  including delete (`POST /notes/{id}/delete`). The files:
  - `architecture_test.go` checks the import rules without a database.
    Run it with `just architecture`.
  - `schema_test.go` checks constraints with direct SQL. Check the
    specific database error so that a different failure cannot pass.
  - `client_test.go` — the test client and the shared helpers. Use them
    instead of a hand-made request or recorder:
    - Build: `newClient`, `newClientWithModels`, `register`.
    - Send: `get`, `postForm` (the no-JS path), `htmxGet` and `htmxPost`
      (the htmx path), `do`, and `send` with `newRequest` for custom
      headers.
    - Check: `wantStatus`, `wantContains`, `wantLocation`, `wantBody`
      (an exact body, such as an event stream), `wantPage` (a full
      page), and `wantFragment` (a bare htmx fragment).
  - `auth_test.go` — login, logout, the session cookie flags, the login
    rate limit, and the guard.
  - `profile_test.go`, `notes_test.go`, `chat_test.go`,
    `triage_test.go` — one file per feature. A new feature adds
    `internal/app/<name>_test.go`. `profile_test.go` also has
    `TestDashboardEmbedsFeatures`: each dashboard card loads its fragment
    with htmx and falls back to a full page.
    `chat_test.go` checks the exact event stream, the no-JS page, a model
    failure on both paths, and the chat rate limit.
    `TestChatOutlivesWriteTimeout` runs the full handler
    on a real server with a short `WriteTimeout`, because only a real
    connection has a write deadline.
  - `models_test.go` — `app.NewModels`: both default models answer, each
    provider registers with its key or its URL, and a model of a provider
    without its key stops startup.
  - `worker_test.go` — `app.NewWorker` as `cmd/api` wires it: the
    hourly schedule sends the session cleanup, and the cleanup runs.
  - `health_test.go` — the probes and the static assets.
  - `security_test.go` — the security invariants.
  - `observability_test.go` — the log schema through the full handler
    and an error that is never silent. `newObservedClient` builds the
    client with a JSON log sink, a metrics registry, and a database that
    traces into both.
  - `budget_test.go` — `TestPerformanceBudgets`. It runs only with
    `PERF_BUDGETS=1` (`just budget`), because the race detector of
    `just test` distorts the values (observability.md).
- `newClient` loads the production config (an empty environment), so the
  tests see the `__Host-` cookie and HSTS exactly as a deployment does.
  The test client carries the cookie itself and ignores the `Secure`
  flag, so the flows still work over plain HTTP.
- The security invariants have regression tests in `security_test.go`:
  CSRF rejection, the security headers (HSTS included), `no-store` on
  private pages, the request body cap, and the unified 404 (HTML and
  JSON). The cookie flags and the login rate limit have tests in
  `auth_test.go`. When you change the middleware chain or the error path,
  extend these tests — do not delete them to make a change pass.
- `internal/<feature>/service_test.go` — business logic + SQL against a real
  database. Service tests exercise the repo; don't duplicate them with
  repo-only tests unless a query has behavior the service doesn't reach.
- A feature without storage (`internal/chat`, `internal/triage`) tests
  its service with a stub `llm.Provider` (or `systemone.Provider`) and no
  database.
- A provider adapter (`internal/platform/llm/anthropic`,
  `internal/platform/llm/chatcompletions`,
  `internal/platform/systemone/typesafe`) tests the request mapping, the
  response parsing, and the error path against an `httptest.Server`. An
  error must not contain the key or the request text. An error event in
  the stream and a line over the cap also need a test.
  `TestNewKeepsTheBasePath` checks the Bedrock route (`/anthropic/`).
- The job queue (`internal/platform/queue`) tests against a real SQLite
  file from `testdb.New`. A test drives the worker with `RunDue`: it runs
  the maintenance, sends the due schedule slots, and runs every due
  message. A test never waits for a backoff or a lease: it moves the
  clock of the worker with `SetClock` (the test type `clock` follows the
  real time plus an offset). A test of `Run` sets a short poll with
  `SetPollInterval` and a short grace with `SetShutdownGrace`, and waits
  for a handler signal, never for time. A test simulates a crash with
  SQL: it sets `runs` and `run_at` as a claim does and stores no result.
  `queue_test.go` covers the send, the handlers, the retries, the dead
  letters, the crashes, and the maintenance; `worker_test.go` covers the
  schedules and `Run`. Keep the tests of these invariants: a send joins
  the transaction, a failure retries with the backoff and then becomes a
  dead letter, the log names that result, `Permanent` skips the retries,
  a crashed run runs again after its lease, a crash loop becomes a dead
  letter, a claim leases the message for the longest handler timeout
  plus 1 minute, the due messages run in `run_at` order, two handles
  claim each message once, each schedule slot goes out once across two
  workers, the maintenance (also in `Run`) purges the dead letters older
  than 7 days, the logs omit the payload, and a shutdown finishes the
  message in the grace period or returns it without the cost of a retry.
- A feature with jobs tests the rules in `service_test.go` and the
  wiring through `app.NewWorker` and `RunDue` in
  `internal/app/worker_test.go`.
- Tests never call a live model. The production config of the tests uses
  `fake/echo` (`llm.Fake`, no delay) and `fake/uniform`
  (`systemone.Fake`). To test a failure, pass a stub provider to
  `newClientWithModels`: `newClientWithModels(t, app.Models{LLM:
  failingModel{}})`. A nil field keeps the configured model.
- Pure helpers (e.g. password hashing) get white-box tests in the same
  package when the functions are deliberately unexported.

## Conventions

- Table-driven tests with `t.Run` for input variations; separate test
  functions for distinct behaviors. Name as `Test<Thing><Behavior>`.
- Use external test packages (`package note_test`) — test through the public
  API. White-box tests are the documented exception above.
- Helpers take `t *testing.T`, call `t.Helper()`, and fail with `t.Fatalf`.
- Use `testdb.SeedUser(t, db)` to create an owner. Put SQL for other test
  data in `sqlite_test.go` next to the test. Keep service tests
  independent of the driver. Do not import another feature.
- Use `t.Context()` for test operations and `t.Cleanup` for cleanup.
  The test context is canceled before cleanup starts. Cleanup that uses
  the database must use a fresh context with a finite deadline.
- Never `time.Sleep` to wait for anything; synchronize explicitly. The
  exceptions are `TestEventStreamOutlivesServerTimeouts` and
  `TestChatOutlivesWriteTimeout`: they must wait past a real server
  deadline, so the deadline itself is the condition.
- Test files sit next to the code they test — there is no separate `tests/`
  tree.

## Checks

- The repository has no CI/CD pipeline. Run `just ci` (lint, types,
  complexity, tests, budgets, and vulncheck) on your machine before each commit.
  `just test` passes extra arguments safely and disables result caching
  so database tests run on every invocation.
- `cmd/api/main_test.go` runs `run` as production does: `migrate`,
  `adduser`, `backup` (also without the migrations and without the
  database file), the bad arguments, and the server with its worker.
- Keep the job queue tests (see What to Test Where).
- Keep migration tests for rollback, parallel calls on two handles, late
  files, cancellation, a table rebuild that keeps the child rows, and a
  file that breaks a foreign key; after each one, the pool must enforce
  foreign keys. Keep the tests of the connection settings, the file
  modes, the backup, the time text, the writers that wait for the write
  lock (`_txlock=immediate`), and the query that stops when its context
  ends (`database_test.go`). Keep HTTP tests for
  database failures, the probes, and htmx cache headers.
- Browser verification complements httptest. HTTP tests cannot detect CSP
  violations or a broken DOM swap. Use a browser when the htmx flow changes.
