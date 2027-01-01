---
paths:
  - "**/*.go"
  - "perf/**"
  - "justfile"
---

# Observability Rules

The core defines the log schema and metrics for both applications. The
application branches also measure performance and database activity.

- **Logs.** One JSON line per event, with one schema. Each non-probe request, each
  job message, and each model call writes one summary record.
- **Metrics.** Counters, gauges, and histograms in the Prometheus text
  format at `/metrics` on the debug listener.
- **Performance budgets.** `just budget` measures the main values and
  fails when a value is above its ceiling in `perf/budgets.json`.

Everything uses the standard library. Do not add a logging library, a
metrics client, or an OpenTelemetry SDK.

## Three Rules

1. **An error is never silent.** Return each error to a boundary that logs
   it. Use `web.RespondError` for a request, the worker for a job and
   `run` for a command. An outcome summary must not repeat the error.
   A goroutine without a caller logs its own error at ERROR. Never drop
   an error with `_ =` unless a later call returns it or the error has no
   use (see [development checks](core.md#development-checks)).
2. **Measure, do not guess.** Each summary record has its duration and its
   database queries. Find a slow part in the records and the metrics
   before you change code.
3. **A budget is a promise.** When a change moves a value above its
   ceiling, make the code faster first. Raise a ceiling only on purpose,
   in the same commit, and give the reason in the commit message.

## The Log Schema

The process writes JSON outside development (`LOG_FORMAT=json`).
The application branches also support local files through `LOG_FILE`.

Each record has these keys:

| Key | Value |
|---|---|
| `time`, `level`, `msg` | from slog; `level` is `DEBUG`, `INFO`, `WARN`, or `ERROR` |
| `service` | `api`, or the name of the command, for example `migrate` |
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
| `request` | INFO | `method`, `route`, `status`, `duration_ms`, `bytes`, `db_queries`, `db_ms` |
| `slow request` | WARN | the same keys; the request took 1 s or more (not an event stream) |
| `request error` | ERROR | `method`, `status`, `error_type`; a 5xx or an error with an internal cause |
| `message done` | INFO | `duration_ms`, `db_queries`, `db_ms` |
| `message stopped; it returns to the queue` | INFO | `duration_ms`, `db_queries`, `db_ms` |
| `message failed; it will retry` | WARN | `duration_ms`, `db_queries`, `db_ms`, `error_type`, `retry_in_ms` |
| `message failed; it goes to the dead letter queue` | ERROR | `duration_ms`, `db_queries`, `db_ms`, `error_type` |
| `model call` | INFO | `kind`, `model`, `outcome`, `duration_ms`, `input_tokens`, `output_tokens`, and `first_text_ms` + `stop_reason` (LLM) or `model_version` + `questions` (System One) |
| `process failed` | ERROR | `error` for a command or a server failure after the logger starts |
| `slow query` | WARN | `sql`, `duration_ms`, `failed` and PostgreSQL `rows` at 100 ms or more |
| `query` | DEBUG | the same keys, for each query |

- `route` is the pattern of the mux, for example `POST /notes/{id}/delete`.
  The route `/` is the catch-all 404. `unmatched` means that no mux
  matched, for example a CSRF rejection.
- `db_pool_wait_ms` is optional. It sums the time to acquire connections
  for a request on a driver with a pool tracer. It can include connection setup.
- `db_queries` and `db_ms` count the queries of one request or one
  message. A high count shows an N+1 problem. A large `db_ms` shows that
  the database caused the delay.
- `outcome` of a model call is `ok`, `timeout` for a deadline,
  `canceled` for cancellation, or `error` for other failures.
  `internal/app/observe.go` measures each call once, including partial
  token usage. The duration histogram adds 15, 30, 60, 90 and 120 s to
  the default buckets. HTTP and database bounds stay independent.

### Write a Record

- Use a constant `msg` in lowercase. Put the values in keys, never in the
  message.
- Use the keys of the tables above for the same meaning. A new key is in
  snake_case (sloglint checks it).
- Log each duration as a number with `logging.Millis(d)` under a key that
  ends in `_ms`. Never log a `time.Duration` or a duration string.
- Log route patterns and error types. Omit raw paths, query strings, panic values
  and error text in requests and jobs. Join records by request or message ID.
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
message. The database tracer adds each query to it.
`web.RecordRoute` records the page, static, or probe route pattern. An attribute that inner
code adds with `logging.WithAttrs` also reaches the summary record, for
example `user_id`.

## Metrics

Each process passes one `metrics.Registry` to its components. The
private listener in `internal/platform/debug` serves `/metrics` on
loopback only.

| Metric | Type | Labels |
|---|---|---|
| `http_requests_in_flight` | gauge | |
| `http_aborted_requests_total` | counter | `route` |
| `http_requests_total` | counter | `route`, `status` |
| `http_request_duration_seconds` | histogram | `route` |
| `db_query_duration_seconds` | histogram | |
| `db_query_errors_total`, `db_slow_queries_total` | counter | |
| `db_pool_acquired_conns`, `db_pool_idle_conns`, `db_pool_total_conns`, `db_pool_max_conns` | gauge | |
| `db_pool_empty_acquire_total`, `db_pool_empty_acquire_wait_seconds_total` | counter | |
| `queue_messages_total` | counter | `type`, `outcome` (`done`, `stopped`, `retry`, `dead`) |
| `queue_message_duration_seconds` | histogram | `type` |
| `model_calls_total` | counter | `kind`, `model`, `outcome` |
| `model_call_duration_seconds` | histogram | `kind`, `model` |
| `model_tokens_total` | counter | `model`, `direction` |
| `log_records_total` | counter | `level` (`warn`, `error`) |
| `go_goroutines`, `go_heap_live_bytes`, `go_memory_total_bytes` | gauge | |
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

Use `just routes` to find the pattern. Run `just test -run TestAnonymousRoutes`
for the public HTTP paths. In an application use `just activity` for a
summary by route. Correlate `just errors` and `just slow` with
`just trace <id>`. Compare total time, query time and model calls.
Inspect `just metrics` for the API. The PostgreSQL worker has its own
listener (`just metrics 6061`). SQLite shares the API registry.

## Performance budgets

- Run `just budget` alone on each application. `TestPerformanceBudgets`
  uses the real database and handler outside the race detector. Each
  request must return 200 and emit one summary with query statistics.
- Compare `perf/report.md` with `perf/baseline.json`. Check latency,
  allocations, queries per request, database time, heap, binary and
  asset sizes. Investigate every warning and error. Add a scenario for
  each new hot path.
- Fix regressions before you accept a result. For a deliberate change
  run `just budget-accept` and include the report and reason in review.
  Keep query ceilings tight. Never raise a ceiling to silence a failure.
