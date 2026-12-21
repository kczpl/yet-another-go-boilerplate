---
paths:
  - "**/*.go"
  - "perf/**"
  - "justfile"
---

# Observability Rules

The app tells what it does in three ways:

- **Logs.** One JSON line per event, with one schema. Each request, each
  job message, and each model call writes one summary record.
- **Metrics.** Counters, gauges, and histograms in the Prometheus text
  format at `/metrics` on the debug listener.
- **Performance budgets.** `just budget` measures the main values and
  fails when a value is above its ceiling in `perf/budgets.json`.

Everything uses the standard library. Do not add a logging library, a
metrics client, or an OpenTelemetry SDK.

## Three Rules

1. **An error is never silent.** Return each error to a boundary that logs
   it: `web.RespondError` for a request, the worker for a job message,
   `run` for the process (`process failed`). A goroutine without a caller logs its own error at ERROR. Never drop
   an error with `_ =` unless a later call returns it or the error has no
   use (see core.md "Development Checks").
2. **Measure, do not guess.** Each summary record has its duration and its
   database queries. Find a slow part in the records and the metrics
   before you change code.
3. **A budget is a promise.** When a change moves a value above its
   ceiling, make the code faster first. Raise a ceiling only on purpose,
   in the same commit, and give the reason in the commit message.

## The Log Schema

The process writes JSON outside development (`LOG_FORMAT=json`). The host
recipe `just app` also writes each record as JSON to `.logs/api.jsonl`
(`LOG_FILE`). The file starts empty at each start. The worker runs in the
same process, so the file has the records of the requests and the jobs.

Each record has these keys:

| Key | Value |
|---|---|
| `time`, `level`, `msg` | from slog; `level` is `DEBUG`, `INFO`, `WARN`, or `ERROR` |
| `service` | `api` (the server and the worker), or the name of the command, for example `migrate` |
| `version` | the VCS revision of the binary, or `devel`. A Docker build has no `.git`, so it takes the build argument `VERSION` |
| `env` | `development`, `staging`, or `production` |

The context adds these keys when they exist:

| Key | Source |
|---|---|
| `request_id` | `web.LogRequests`; also the `X-Request-ID` response header |
| `user_id` | `auth.LoadIdentity` |
| `message_id`, `message_type`, `message_retries` | the queue worker |

The summary records:

| `msg` | Level | Keys |
|---|---|---|
| `request` | INFO | `method`, `route`, `path`, `status`, `duration_ms`, `bytes`, `db_queries`, `db_ms` |
| `slow request` | WARN | the same keys; the request took 1 s or more (not an event stream) |
| `request error` | ERROR | `method`, `path`, `status`, `error`; a 5xx or an error with an internal cause |
| `message done` | INFO | `duration_ms`, `db_queries`, `db_ms` |
| `message stopped; it returns to the queue` | INFO | `duration_ms`, `db_queries`, `db_ms` |
| `message failed; it will retry` | WARN | `duration_ms`, `db_queries`, `db_ms`, `error`, `retry_in_ms` |
| `message failed; it goes to the dead letter queue` | ERROR | `duration_ms`, `db_queries`, `db_ms`, `error` |
| `model call` | INFO | `kind`, `model`, `outcome`, `duration_ms`, `input_tokens`, `output_tokens`, and `first_text_ms` + `stop_reason` (LLM) or `model_version` + `questions` (System One) |
| `process failed` | ERROR | `error`; the error that stops the process or a command, for example a port in use |
| `slow query` | WARN | `sql`, `duration_ms`, `failed`; the query took 100 ms or more |
| `query` | DEBUG | the same keys, for each query |

- `route` is the pattern of the mux, for example `POST /notes/{id}/delete`.
  The route `/` is the catch-all 404. `unmatched` means that no mux
  matched, for example a CSRF rejection.
- `db_queries` and `db_ms` count the queries of one request or one
  message. A high count shows an N+1 problem. A large `db_ms` shows that
  the database caused the delay.
- `outcome` of a model call is `ok`, `error`, or `canceled`.
- A `slow query` with the SQL `BEGIN IMMEDIATE` is a wait for the write
  lock: another transaction held it. Each transaction takes the lock at
  BEGIN (database.md), so look for a long transaction or a slow write.
  A write outside a transaction (`INSERT`, `UPDATE`, `DELETE`) also waits
  for the lock, so a slow write can be a wait too. After the busy timeout
  (5 s), the query fails with `database is locked (5) (SQLITE_BUSY)`.

### Write a Record

- Use a constant `msg` in lowercase. Put the values in keys, never in the
  message.
- Use the keys of the tables above for the same meaning. A new key is in
  snake_case (sloglint checks it).
- Log each duration as a number with `logging.Millis(d)` under a key that
  ends in `_ms`. Never log a `time.Duration` or a duration string.
- On a request path or in a job, log with the `*Context` methods, so the
  record gets `request_id` or `message_id`.
- Levels: ERROR means that a person must act. WARN means a recoverable
  problem or a slow operation. INFO is the life cycle and the summary
  records. DEBUG is high volume.
- Log the summary of a unit of work once, at its end. Do not log each
  step of a handler.
- Never log a key, a password, a token, a prompt, a state, an answer, or a
  payload (security.md). The SQL text is safe: it is constant and uses
  parameters. The tracer never logs the arguments.

### Work Statistics

`logging.WithStats(ctx)` starts the `logging.Stats` of one unit of work.
`web.LogRequests` starts it for each request, and the worker for each
message. The database tracer adds each query and each BEGIN to it.

`database/sql` has no tracer hook. `database.Open` wraps the connector of
the driver (`internal/platform/database/tracer.go`), as the documentation
of `sqlite.NewConnector` describes. The wrapper forwards each optional
interface of the connection. A query with rows ends when the caller
closes the rows. The time includes the scan and any wait between rows.
A failure on a later row counts once. The wrapper does not trace a prepared statement: the
app does not prepare statements.
`web.RecordRoute` records the route pattern: it wraps the pages mux and
each handler of the outer mux. An attribute that inner
code adds with `logging.WithAttrs` also reaches the summary record, for
example `user_id`.

## Metrics

`cmd/api` builds one `metrics.Registry` for each process and passes it to
`database.Open`, `app.New`, and `app.NewWorker`. The debug listener
(`DEBUG_ADDR`, loopback only) serves it at `/metrics`. `just app` uses
`localhost:6060`. The server and the worker share the registry.

| Metric | Type | Labels |
|---|---|---|
| `http_requests_in_flight` | gauge | |
| `http_aborted_requests_total` | counter | `route` |
| `http_requests_total` | counter | `route`, `status` |
| `http_request_duration_seconds` | histogram | `route` |
| `db_query_duration_seconds` | histogram | (BEGIN IMMEDIATE included) |
| `db_query_errors_total`, `db_slow_queries_total` | counter | |
| `db_pool_acquired_conns`, `db_pool_idle_conns`, `db_pool_total_conns`, `db_pool_max_conns` | gauge | (from `sql.DB.Stats`) |
| `db_pool_empty_acquire_total`, `db_pool_empty_acquire_wait_seconds_total` | counter | |
| `queue_messages_total` | counter | `type`, `outcome` (`done`, `stopped`, `retry`, `dead`) |
| `queue_message_duration_seconds` | histogram | `type` |
| `model_calls_total` | counter | `kind`, `model`, `outcome` |
| `model_call_duration_seconds` | histogram | `kind`, `model` |
| `model_tokens_total` | counter | `model`, `direction` |
| `log_records_total` | counter | `level` (`warn`, `error`) |
| `go_goroutines`, `go_heap_live_bytes`, `go_memory_total_bytes` | gauge | (`go_heap_live_bytes` is 0 before the first GC) |
| `go_gc_cycles_total` | counter | |
| `process_uptime_seconds` | gauge | |
| `build_info` | gauge | `service`, `version` |

A request that leaves the handler through a panic or
`http.ErrAbortHandler` after the response starts keeps its HTTP status.
The summary adds `aborted=true`. Status 0 means that the connection
closed before any header went out. A panic that returns the error page
counts as a normal 500.

The worker uses the label `type="unknown"` for all message types without
a handler. The log retains the original `message_type`. This keeps the
number of time series independent of unexpected values in the queue.

### Add a Metric

- Register it once, where the code that records it is constructed:
  `reg.Counter(name, help, labels...)`. A second metric with the same
  name panics at startup.
- Name it `<area>_<what>_<unit>`. A counter ends in `_total`. A duration
  is in seconds and uses `metrics.DurationBuckets()`.
- Keep the label values few: a route pattern, never a path; a status
  code, never an id, an email, or a text.
- A nil `*metrics.Registry` discards the values, so a test that does not
  check metrics passes nil.
- A test reads a value with `reg.Value(name, labelValues...)`.
- Add the metric to the table above.

## Debug a Problem

Use `just activity` for a summary of the last 1000 logged requests.
It groups requests by route and shows the p95 time, maximum query count,
maximum database time, and counts of 4xx, 5xx, and aborted responses.
Use `just trace <slowest_request_id>` to inspect one request. A higher
log level can omit INFO records. Use the metrics for all requests.

Start the app with `just app`, or with `just compose`. Then:

1. `just errors` shows each WARN and ERROR record. Use the
   `request_id` or `message_id` for a request or job. Process errors
   have a `service` field and can have no request or job id.
2. `just trace <id>` shows all records of that request or message: the
   request record, the error, the slow queries, and the model calls.
3. `just slow` shows each record that took 250 ms or more
   (`just slow 50` sets another limit). Compare `duration_ms` with `db_ms`
   and with the `model call` records to find the slow part.
4. `just metrics` shows the counters of the app. Look at the 5xx
   statuses in `http_requests_total`, at `db_slow_queries_total` (often a
   wait for the write lock), at `db_pool_empty_acquire_total` (requests
   wait for a connection), at `queue_messages_total{outcome="dead"}`, and
   at `log_records_total`.
5. For the queue, run the queries of README "Operate the queue".
6. For a memory or CPU problem, use pprof on the debug listener:
   `go tool pprof http://localhost:6060/debug/pprof/heap`.

`just logs` prints all records as JSON lines; filter them with `jq`. A
response header `X-Request-ID` gives the id of one browser request.

## Performance Budgets

`TestPerformanceBudgets` (`internal/app/budget_test.go`) runs the full
handler against a real SQLite file without the race detector. It seeds
10,000 notes, sends each scenario 300 times, and measures:

- the p95 latency of `GET /me`, `GET /notes` (the first page and a page
  at row 9,000), and `POST /notes`;
- the queries per request of each scenario, from the request records;
- the memory allocated per request of each scenario;
- the slowest database time of one request, and the slow queries;
- the WARN and ERROR records of the run (the ceiling is 0);
- the live heap after the run, the binary size, and the static assets.

`perf/budgets.json` holds a ceiling for each value. `perf/baseline.json`
holds the accepted values. The run writes `perf/results.json` and
`perf/report.md` (both gitignored). The report is a table with the
baseline, the new value, the impact, the ceiling, and a mark:
✅ within the ceiling, ⚠️ above the baseline by more than the tolerance
(not for a latency, which depends on the machine),
❌ above the ceiling. A ❌ fails the run, and so does a value without a
budget or a budget without a value.

- Each scenario must return HTTP 200 and emit one summary per request
  with query statistics. The totals exclude the initial data load.
  Run the budgets apart from other builds and tests on the same host.
- `just budget` runs it and prints the report. `just ci` runs it too.
- When the run fails, find the cause with the records and the metrics,
  and fix it. A new query in a hot path, an unbounded query, and a large
  template are the usual causes.
- When a change makes a value better or worse on purpose, run
  `just budget-accept` and commit `perf/baseline.json` with the change.
- When a feature adds a hot page, add a scenario in
  `TestPerformanceBudgets` and its budgets in `perf/budgets.json`.
- The queries per request have a ceiling equal to the current count. A
  new query in a page is then a visible decision.
- The latency ceilings leave room for a slower machine. The query counts
  and the allocations do not depend on the machine; keep them tight.
- Put the report in the description of a pull request that changes a
  value.
