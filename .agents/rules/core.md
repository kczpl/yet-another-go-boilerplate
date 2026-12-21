---
paths:
  - "**/*.go"
---

# Go Core Rules

Style and structure rules for this codebase. The vendored `go` skill
(`.agents/skills/go/SKILL.md`) is a reference for idiomatic Go. These local
rules take precedence where the skill differs: retain `internal/`,
feature-local HTTP code, repository interfaces, and stdlib-first tests.
Do not add Afero, go-cmp, or another dependency solely because the skill
suggests it. The application has one direct dependency: the SQLite
driver `modernc.org/sqlite` (pure Go, see database.md). The model
providers call their APIs with `net/http` and use no SDK (see Model
Providers). The job queue (`internal/platform/queue`) is a table in the
same SQLite file; do not add a queue module. The files in
`.agents/rules/` are the single source of truth for conventions.
`AGENTS.md` and `README.md` point to them and do not repeat them. Change
a convention here, not there.

## Package Layout: Features, Not Layers

```
cmd/api/            main + run() + serve(); serve also runs the worker;
                    subcommands migrate, adduser, backup; debug listener
                    (/metrics, pprof, expvar); no business logic
migrations/         embedded SQL, append-only; new files are timestamp-prefixed
internal/platform/  shared infrastructure: config, database, debug, logging,
                    metrics, web, queue, llm, systemone; one subpackage per provider API
                    (llm/anthropic, llm/chatcompletions, systemone/typesafe)
internal/app/       composition — the only place that wires features:
                    app.go the routes, worker.go the jobs; models.go
                    registers the model providers
internal/auth/      sessions; knows users only as id strings; jobs.go has
                    the hourly session cleanup
internal/user/      feature slice (also owns login and the /me dashboard)
internal/note/      feature slice — copy this one for a new feature
internal/chat/      feature slice without storage — the LLM + SSE example
internal/triage/    feature slice without storage — the System One example
internal/testdb/    a migrated SQLite file per test
```

- A new feature = a new package `internal/<name>`. Copy `internal/note/` and
  adapt. Keep the file split: `<name>.go` (types + errors), `service.go`,
  `repository.go` (interface), `sqlite.go` (implementation), `http.go`
  (routes + handlers), `templates/`, `service_test.go`. A feature with
  background jobs adds `jobs.go` (see Background Jobs). A feature that
  stores nothing (`internal/chat`, `internal/triage`) omits
  `repository.go` and `sqlite.go`; its package doc says why.
- Layers live as **files inside a feature package**, never as layer-named
  packages (`services/`, `repositories/`, `handlers/`, `models/` are banned).
- Grow a feature with more files, not with subpackages. When a canonical
  file outgrows one topic, split it by resource and keep the canonical name
  as the prefix: `http.go` → `http_share.go`, `sqlite.go` →
  `sqlite_share.go`. These prefixes identify files within a feature;
  they do not introduce layer packages.
- Never create `utils/`, `helpers/`, `common/`, or `pkg/`.
- Background work and scheduled work run in the worker. `serve` in
  `cmd/api` starts it in the process of the HTTP server (see Background
  Jobs). Do not add a cron binary for a schedule. A second binary for another purpose is a new
  `cmd/<name>/` that reuses `internal/*` and wires itself the same way
  `cmd/api` does.
- `internal/platform/` holds only application-agnostic infrastructure. It
  must not import any feature.

The app passes a `*database.DB` to the repository constructors.
`database.DB` is an alias for the concrete pool. Keep driver calls and
SQL in the repository. Keep the service, domain types, HTTP handlers,
templates and service tests independent of the driver. Use
`testdb.SeedUser` to create an owner in a test. Put database commands
in `database.just`. The root `justfile` contains the common checks.

## New Feature Checklist

1. If the feature changes the schema, start with
   `just makemigration create_<name>s` (see database.md).
   Mirror value `CHECK`s in Go constants.
2. Copy `internal/note/` to `internal/<name>/`. Rename the types. Write the
   SQL. Keep the file split above.
3. Add the repository interface to `repositories` in `internal/app/app.go`.
   Construct its adapter in `internal/app/database.go`. Connect the service
   and its routes in `newHandler` in `internal/app/app.go`.
4. Wrap every authenticated route with `auth.RequireIdentity` inside
   `Routes` (see http.md).
5. Write `service_test.go` (business rules + SQL) and add
   `internal/app/<name>_test.go` (user-visible flows, see testing.md).
6. To show the feature on the `/me` dashboard, add an `hx-get`
   placeholder to `internal/user/templates/me.html` (see http.md).
7. If the feature has background jobs, add `jobs.go` and call
   `<name>.Jobs(w, svc)` in `app.NewWorker` (see Background Jobs). The
   queue needs no migration.
8. If users open a page of the feature often, add a scenario to
   `TestPerformanceBudgets` and its budgets to `perf/budgets.json` (see
   observability.md "Performance Budgets").
9. `just ci` must pass. It includes `just budget`.

A feature that stores nothing skips step 1 and omits `repository.go` and
`sqlite.go`. Copy `internal/chat` (LLM) or `internal/triage` (System
One) when the feature calls a model. Such a feature also needs:

- The provider and the model reference in its constructor:
  `triage.NewService(models.SystemOne, cfg.SystemOneModel)`.
- Its prompt or its questions, the input caps, and the timeout of the
  call in `service.go` (see Call a Model).
- A `web.RateLimiter` from `newHandler`, because each call costs money.
- Service tests with a stub `Provider` and HTTP tests with the fake
  model (see testing.md).

## Services: Business Logic

`service.go` is the home of the business rules. A handler parses input and
maps results. A repository runs SQL. Everything between the two belongs to
the service:

- Validate and normalize input (trim, length caps, allowed values). Return
  the feature's `ValidationError` with a message that is safe to show.
  Mirror each database `CHECK` as a Go constant (`maxTextLength`).
- Scope every method to its owner. Methods take `ctx` first, then the
  owner id, then the resource id: `Delete(ctx, userID, id)`. Repository
  methods use the same order, so an argument swap is easy to see.
- Make the product decisions: the page size, the default sort, what a
  missing row means. `note.Service.List` owns `pageSize` and the cursor of
  the next page. The repository only runs the query that it gets.
- Coordinate several repository calls for one use case. When the writes
  must succeed together, put them in one repository method (see
  database.md). A service never opens a transaction.
- Return feature types and sentinels (`ErrNotFound`). A service never
  takes `http.Request` or `http.ResponseWriter` and never sees
  `database/sql` or driver types.
  `auth.Service` is the documented exception (see http.md).
- Keep a service method small and linear. When a rule grows, give it an
  unexported function in `service.go` and a table test in
  `service_test.go`.

## Dependency Direction & Cross-Feature Calls

- Among application packages, features may import `auth` and `platform`.
  Features never import each other. `auth` may import only `platform`.
  `app` wires these packages. Standard library and driver imports follow
  the dependency policy above. An import cycle means the boundary is wrong.
- UI composition between features happens in the browser (htmx `hx-get`
  embed — see http.md), never through Go imports.
- When feature A needs feature B's **logic**, A declares a small
  consumer-side interface next to its `Service`, and `newHandler` passes B's
  service in. This is the same shape as `Repository`:

  ```go
  // internal/order/service.go — order declares what it needs.
  type UserDirectory interface {
      GetEmail(ctx context.Context, userID string) (string, error)
  }

  func NewService(repo Repository, users UserDirectory) *Service { ... }

  // internal/app/app.go — user.Service satisfies it implicitly.
  orders := order.NewService(repos.orders, users)
  ```

  Keep the interface minimal: only the methods A calls. Frequent calls
  between two features are a reason to review their boundaries. Merge them
  only when they represent the same business responsibility.
- Review cross-feature transaction needs explicitly (see database.md).

## Dependency Injection

- `app.New` in `internal/app/database.go` creates the repositories.
  `newHandler` in `internal/app/app.go` connects the services and routes.
- Put common settings in `internal/platform/config/settings.go` and
  database settings in `internal/platform/config/config.go`.

- Explicit constructor injection only: `NewRepo(db)`, `NewService(repo)`,
  `app.New(logger, cfg, db, models, reg)`. Adding a dependency means
  adding a parameter — the compiler then finds every wiring point.
- `cmd/api` builds one `*metrics.Registry` for the process and passes it
  to `database.Open`, `app.New`, and `app.NewWorker`. Code registers its
  metrics in its constructor. A nil registry discards the values, so a
  test that does not check metrics passes nil (see observability.md).
- No DI frameworks, no package-level mutable state, no `init()`.
  Package-level values are limited to error sentinels, embedded files, and
  parsed templates that callers never modify. Tests may also keep compiled
  regular expressions. Do not use globals for application state.
- Only `config.Load` reads the environment, through its `getenv` argument.
  Everything else receives `Config` or the field it needs.
- An unset `ENVIRONMENT` means production, so a missing variable fails
  closed: `DATABASE_PATH` is then required, the cookie is Secure, and HSTS
  is on. Only development gets local defaults (`data/app.db`). The Docker
  image sets `DATABASE_PATH=/data/app.db`. `docker-compose.yml` also
  defaults to production. The `just` recipes (`just compose` too) set
  `ENVIRONMENT=development` when `.env` does not set it.
- `Config.Validate` must reject hard misconfiguration (unknown
  `ENVIRONMENT`, unknown `LOG_LEVEL`, missing `DATABASE_PATH` outside
  development, a `DATABASE_PATH` with `?`, invalid `PORT`, a `DEBUG_ADDR` that is not loopback, an
  `LLM_MODEL` or a `SYSTEMONE_MODEL` without the form `provider/model`). The
  service refuses to start. It never uses a silent fallback. Extend
  `Validate` when you add a config field with constraints.
- Repository interfaces are defined in the feature (`repository.go`), next
  to their consumer (`Service`), and implemented in `sqlite.go`. Keep
  `var _ Repository = (*Repo)(nil)` as the compile-time check.

## Model Providers

- The app has two kinds of model. They serve different purposes, so each
  kind has its own core package, its own providers, and its own default
  model:
  - An **LLM** writes text: an answer, a summary, a draft. The core is
    `internal/platform/llm`. `LLM_MODEL` sets the default model
    (`fake/echo`).
  - A **System One** model judges a state. It picks an option (choice),
    places the state on a scale (score), or checks a statement (noul),
    and it returns calibrated probabilities. TypeSafe Jev and Clef are
    examples. The core is `internal/platform/systemone`.
    `SYSTEMONE_MODEL` sets the default model (`fake/uniform`).
- Keep the two kinds apart. Do not add fields to `llm.Request` for a
  System One model, and do not add text generation to `systemone`. Keep
  the cores neutral: do not add a field to a request for one vendor.
- The template has these adapters. One adapter can serve many providers:
  - `internal/platform/llm/anthropic` (`net/http`): the providers
    `anthropic` and `bedrock`. Bedrock uses the same adapter with the
    base URL `https://bedrock-runtime.<region>.amazonaws.com/anthropic/`
    and a Bedrock API key.
  - `internal/platform/llm/chatcompletions` (`net/http`): the APIs with
    the shape of the Chat Completions API. The providers are `mistral`,
    `xai`, and `local` (Ollama, vLLM, llama.cpp at `LOCAL_LLM_URL`).
  - `internal/platform/systemone/typesafe` (`net/http`): Jev.
- `app.NewModels` (`internal/app/models.go`) returns `app.Models{LLM,
  SystemOne}`. `newLLM` and `newSystemOne` register the providers of each
  kind and resolve the default model at startup. A real provider is
  registered only when its key or its URL is set (`ANTHROPIC_API_KEY`,
  `BEDROCK_API_KEY` with `BEDROCK_REGION`, `MISTRAL_API_KEY`,
  `XAI_API_KEY`, `LOCAL_LLM_URL`, `TYPESAFE_API_KEY` in `.env`). When the
  default model names a provider that is not registered, the startup
  stops, and the error names the keys.
- To change the model or the vendor, change `LLM_MODEL` and set the key.
  Do not change a feature for it.
- A feature takes only the kind of model that it needs, together with its
  default model: `chat.NewService(models.LLM, cfg.LLMModel)`. A feature
  that needs both kinds takes both providers. Features depend only on
  `llm.Provider` or `systemone.Provider`. A feature never imports a
  provider package or an SDK.
- When a feature needs a model other than the default, add a config
  field such as `SUMMARY_MODEL` with the same `provider/model` check in
  `Validate`, and pass it to the constructor of the feature.
- A model reference has the form `provider/model`
  (`anthropic/claude-opus-5-5`, `typesafe/jev-latest`). Each Router cuts
  at the first slash, so the model part can contain more slashes.

### LLM

- `internal/platform/llm` has `Provider` (one `Stream(ctx, req, onText)`
  method), `Generate`, `Router`, and `Fake`.
- A feature owns its prompt and its cost caps: the system prompt, the
  input length, and `MaxTokens` live in its `service.go` (see
  `internal/chat`). `llm.Fake` rejects a request without `MaxTokens`, so
  a feature that forgets the cap fails its tests. The chat cap is 4096
  tokens. On a model with thinking, the thinking tokens count toward the
  cap too.

### System One

- `internal/platform/systemone` has `Provider` (one `Ask(ctx, req)`
  method), `Router`, and `Fake`. A request holds the model, the state,
  and the questions by id. Send structured state as JSON text. The
  response holds one answer for each question id, the exact model
  version, and the usage.
- `systemone.Fake` (`fake/uniform`) knows nothing: each option and each
  level gets the same probability, the confidence is zero, and a noul is
  0.5. It rejects the requests that a real provider rejects: no state, no
  questions, no instructions, a choice with fewer than 2 options, or a
  score with fewer than 2 levels.
- A feature owns its questions and their meaning: the instructions, the
  options, the levels, and the thresholds for a decision live in its
  `service.go`.

### Call a Model

- The feature sets the deadline of each call with `context.WithTimeout`
  in its `service.go` (`answerTimeout` in chat, `triageTimeout` in
  triage). The call also ends when the client leaves.
- The adapters do not retry. A rate limit or a server error returns an
  error with the status code. When a call must succeed later, run it in
  a job: the job queue retries it with a backoff (see Background Jobs).
- Never call a model inside a database transaction. The transaction then
  holds a connection and its locks for the whole call.
- Check the output of a model like user input. `triage.decide` rejects an
  unknown option and a probability outside 0..1.
- `newHandler` wraps each provider (`internal/app/observe.go`), so each call
  writes one `model call` record and the model metrics: the model, the
  duration, the token counts, and the outcome. A feature does not log its
  calls itself. Never log a key, a prompt, a state, or an answer.

### Add a Provider

When the API has the shape of the Chat Completions API (`POST
<base>/chat/completions` with a `data:` event stream), do not write a new
adapter. Add the key or the URL to the config (step 3 below) and register
`chatcompletions.New(baseURL, key)` in `newLLM` (step 4). Set
`StreamUsage` when the server sends the token counts only on request
(`stream_options.include_usage`). Mistral sends them without the option
and can reject an unknown field, so `mistral` leaves it off.

For another API:

1. Create `internal/platform/llm/<name>/` or
   `internal/platform/systemone/<name>/` with a type that implements the
   `Provider` of that core. Map the values of the provider to the core
   types (`llm.StopReason`, `systemone.QuestionType`), and fill `Usage`.
   The constructor takes all its values: `New(baseURL, apiKey string)`.
   Tests then point it at an `httptest.Server`.
2. Call the API with `net/http`. Copy the structure of
   `internal/platform/llm/anthropic` or `chatcompletions`: one request
   type, one stream reader, and a cap on the length of one line. Return
   only the status code on an error, because the error body can repeat
   the request. A provider error must not contain the key or the request
   text.
3. Add the key to `Config`, `config.Load`, `.env.example`, and the `api`
   environment in `docker-compose.yml`. Extend `Validate` when a field has
   constraints. Bedrock uses a Bedrock API key and `BEDROCK_REGION`. A
   provider that needs the credential chain of its cloud (IAM roles,
   Vertex) needs the SDK of that cloud: that is a new dependency, so ask
   first.
4. Register the provider in `newLLM` or `newSystemOne` only when its key
   or endpoint is set. Name the key in the startup error.
5. Test the request mapping, the response parsing, and the error path
   against an `httptest.Server`. Tests never call a live model.

Do not add the SDK of a provider. An SDK adds many indirect modules, and
an adapter on `net/http` has about 200 lines. When an API cannot work
without an SDK (for example, a signature scheme of a cloud), ask first.
Then keep the SDK import inside the provider package, and record the
dependency in `docs/third-party.md`.

## Background Jobs

Background jobs run on a small queue in the same SQLite file: the table
`queue_messages` (`migrations/0004_create_queue.sql`).
`internal/platform/queue` owns it. The worker runs in the process of the
HTTP server: `serve` in `cmd/api` starts it and stops it with the server.
Use a job for work that must not block a request, for a call to another
service that needs retries, and for scheduled work.

- **Register.** A feature puts its handlers and its schedules in
  `jobs.go`: `func Jobs(w *queue.Worker, svc *Service)`. This is the same
  shape as `Routes`. Keep each message type in a constant there.
  `app.NewWorker` (`internal/app/worker.go`) constructs the services and
  calls each `Jobs`. It is the only wiring point of the jobs. The example
  is `internal/auth/jobs.go`. The queue needs no migration for a new
  feature.
- **Types.** A message type has the form `<feature>.<action>`, for example
  `auth.delete_expired_sessions`. It has 1 to 100 characters: `a-z`,
  `0-9`, `_`, and `.`. A type without a handler retries and then becomes
  a dead letter. To rename a type, add the new type and keep the old
  handler until no old message waits.
- **Handlers.** A handler is a maker function that closes over the
  service and returns `queue.Handler`, like an HTTP handler. It decodes
  the payload, calls the service, and returns the error. The business
  rules stay in `service.go`. A handler does not log its error: the worker
  logs each result once.
- **Order.** The worker asks for due messages each second. It runs them
  one after another, in the order of their run time, so a slow handler
  delays the rest of the queue.
- **Idempotency.** Delivery is at least once. A crash during a run
  delivers the message again. Make a second run safe: check the state
  first, use an upsert, or send the message id as the idempotency key to
  an external service. A message id never comes back after a delete.
- **Crashes.** The worker claims a message: in one statement, it moves
  `run_at` to the end of a lease (the longest handler timeout plus 1
  minute) and counts the run. After a crash, the message becomes due again
  when the lease ends, and the crashed run counts as a failed run. A
  message that did not finish in 11 runs becomes a dead letter without a
  handler run, so a message that crashes the process stops in the end.
- **Errors.** An error runs the message again after a backoff: 15 s,
  doubled on each retry, up to 1 h, plus up to 25 % jitter. After 10
  retries (about 3 h in total, so a job outlives a short outage of a
  provider), the message becomes a dead letter: the row keeps `dead_at`
  and `last_error`. The worker deletes a dead letter after 7 days. Wrap an
  error that a retry cannot fix with `queue.Permanent` (a bad payload, a
  deleted row): the message becomes a dead letter at once. A panic counts
  as an error. The log and the dead letter get the error text, so keep
  private text out of it. A done message is deleted.
- **Timeouts.** `Handle(type, timeout, h)` sets the deadline of each run.
  The handler must return when ctx ends.
- **Payloads.** Store ids and small values, and read the rows in the
  handler. Never put a key, a password, a token, a prompt, or private
  text in a payload. The worker never logs a payload.
- **Send.** Send in a repository method, in the transaction that writes
  the rows: `queue.Send(ctx, tx, "toy.send_receipt", payload)` (see
  database.md). A service has no database handle, so a service never
  calls `queue.Send` itself. The queue has no delayed delivery.
- **Schedules.** `Schedule(type, every, offset)` sends one message for
  each slot, in UTC. `every = 24h` with `offset = 3h` runs daily at 03:00
  UTC; a weekly slot starts on Monday. Register the handler of the type
  first. The `queue_schedules` row of the type keeps the last slot, so
  each slot goes out once, also after a restart; a retry or a crash can
  run that message again. A failed slot retries with the backoff, so with
  a short interval it can run after the next slot. The worker does not
  send the slots that it missed while the process did not run. Do not add
  a cron library.
- **Models.** A job may call a model. The service sets the timeout of the
  call, and the call never runs inside a transaction (see Call a Model).
- **One process.** The template runs one process on one host. A second
  process on the same file is safe: the claim is one statement, and the
  schedule upsert sends each slot once. It gives no extra throughput,
  because SQLite has one writer.
- **Shutdown.** SIGTERM stops new runs. A running handler gets 10 s; then
  its context ends. A stopped message returns to the queue at once, and
  the stopped run does not count as a retry. Give the container a stop
  grace period of at least 15 s (`docker-compose.yml`).
- **Tests.** `RunDue` runs one pass without a wait. `export_test.go`
  gives the tests `SetClock`, `SetShutdownGrace`, and `SetPollInterval`
  (see testing.md).
- **Not included.** Parallel handlers, priorities, delayed messages, and
  unique messages. Add one only when a feature needs it.

## Errors

- An error is never silent. Return it to a boundary that logs it once:
  `web.RespondError` for a request, the worker for a job message, `run`
  for the process and a command (the `process failed` record). A goroutine without a caller logs its own error at
  ERROR. A `log_records_total` counter counts each ERROR record (see
  observability.md).
- Wrap with action context: `fmt.Errorf("inserting note: %w", err)`.
- Each feature defines sentinel errors (`note.ErrNotFound`) and a
  `ValidationError` string type whose text is safe to show to end users.
- Repos translate driver errors (`sql.ErrNoRows`, a unique violation of
  SQLite) into sentinels; nothing above `sqlite.go` sees driver error
  types.
- Handlers are `web.HandlerE` and **return** their errors (see http.md):
  - `ValidationError` / conflict sentinels → 422 re-render with a message;
  - expected terminal states → `web.BadRequest` / `web.NotFound` /
    `web.HTTPError` (only `Msg` reaches the client);
  - everything else → `return err`; `web.RespondError` logs it once and
    sends an opaque 500.
- Never log and return the same error. Handlers normally do not log at
  all — `web.E` → `web.RespondError` does the one log call.
- Never `panic` in request paths; `RecoverPanics` is a last resort, not a
  control-flow mechanism.
- Job handlers also return their errors. The worker logs each result
  once. A dead letter stores the error text as its reason.

## Logging

- observability.md is the source of truth for the log schema, the
  metrics, and the performance budgets. This section gives the wiring.
- `log/slog` only, passed as a `*slog.Logger` constructor/function
  argument. Build it only with `logging.New(w, level, format, copies...)`
  (`internal/platform/logging`). The logger is context-aware. `cmd/api`
  picks the format from `LOG_FORMAT` (text in development, JSON
  otherwise), adds `service`, `version`, and `env` to each record, writes
  a JSON copy to `LOG_FILE` when it is set, and counts the warnings and
  errors with `metrics.CountLogs`. The logging package does not import
  config.
- Log each duration as a number: `"duration_ms", logging.Millis(d)`.
- On request paths, log with the `*Context` methods
  (`logger.ErrorContext(r.Context(), ...)`). The logging handler adds the
  context's correlation attributes to the record: `request_id` (seeded by
  `web.LogRequests`) and `user_id` (seeded by `auth.LoadIdentity`).
  In a job, the worker adds `message_id`, `message_type`, and
  `message_retries` to the context of the handler.
  Outside requests (startup, shutdown, CLI), plain `Info`/`Error` is fine.
- Middleware adds correlation attributes with
  `logging.WithAttrs(ctx, slog.String(...))` — never re-attach them by hand
  at call sites. An attribute that is added after the start of a request
  or a job also reaches its summary record (`logging.Stats`).
- Each request, job message, and model call writes one summary record
  with its duration and its queries. Do not log each step of a handler.
  Use the keys of the log schema in observability.md.
- The database tracer (`internal/platform/database/tracer.go`) wraps the
  connector of the driver. It counts each query and each BEGIN in the
  `logging.Stats` of the request or the job, records the query metrics,
  and writes a `slow query` warning at 100 ms. It logs each query only at
  `Debug`. Never log SQL arguments: they can contain private data. The
  HTTP error boundary owns the operational error record.
- Levels: `Debug` = high-volume internals (incl. SQL), `Info` = lifecycle +
  summary records, `Warn` = recoverable oddities and slow operations,
  `Error` = a person must act.

## Keep It Denormalized

This template optimizes for readability and agentic editing, not DRY:

- Prefer explicit, repeated code over clever abstraction. Two similar
  handlers are better than one generic one.
- No generic repositories, generic services, or base structs.
- Every SQL query is written out in the `sqlite.go` that uses it.

## Use Current Go

- `go.mod` pins the version (currently 1.27.5) and is authoritative. When
  you update Go, set the same version in `tools.mod`, `.tool-versions`,
  the Dockerfile and the Go badge in README.md.
- Use: `any`, `for i := range n`, `min`/`max`, `cmp.Or` for defaults,
  `slices`/`maps`, `math/rand/v2`, `errors.Join`, `crypto/pbkdf2`,
  `uuid.NewV7`, `http.CrossOriginProtection`, `http.MaxBytesHandler`.
- Loop variables are per-iteration — never write `x := x` captures.
- `gofmt -l -w .` before finishing any task. `just lint` must pass — it
  runs `just architecture`, `go vet`, `go fix -diff` (the Go modernizers; run `go fix ./...`
  to apply them), staticcheck with all checks, errcheck, exhaustive,
  sloglint, deadcode, `go mod tidy -diff`, `go mod verify`, and the
  gofmt check. `tools.mod` pins the version of each tool. See
  Development Checks.

## Development Checks

- `just architecture` runs the import tests in
  `internal/app/architecture_test.go`. It needs no database. `just lint`
  runs it first. It reads the Go imports in the project, including tests and files with build tags. New features
  need no entry in a list.
- A feature can use the provider interfaces. Only the app selects a
  provider. Keep driver imports in the repository and its test files.
  The tests may import their own package and `internal/testdb`. The
  `adduser` command in `cmd/api` uses `internal/user` directly.
  A failure gives the file, line, and import. Fix the dependency there.
  Add a case to `TestArchitectureRules` for a new rule.

- `just types` compiles all packages and tests with the Go compiler. Go does
  not need a separate type checker. The recipe does not run tests or use a DB.
- `just complexity` uses pinned gocognit with `-exact-recursion`. Cognitive complexity must be <= 10
  in application code and test support (`internal/testdb`). Test functions
  are excluded because sequential assertions do not model application flow.
  Keep tests readable; do not split them merely to lower a score.
- `just lint` runs these analyzers next to `go vet` and staticcheck. Fix
  the code. Do not weaken a check to make it pass:
  - errcheck finds an error that the code does not use. Handle or
    return the error. `errcheck-exclude.txt` lists the calls that may
    drop their error (a write to stdout or a response, a deferred
    `Close`). Add a call there only with a reason. errcheck also accepts
    `_ = f()`. Use a blank only where a later call returns the error, as
    in `rows, _ :=` (see database.md), or where the error has no use.
  - exhaustive finds a switch on an enum type (`llm.StopReason`,
    `systemone.QuestionType`) without a case for each value. A `default`
    case does not count. When you add a value, add its case to each
    switch.
  - sloglint checks the slog calls: no global logger (`slog.Info`), keys
    in snake_case, no mix of key-value pairs and `slog.Attr` in one call,
    and no forbidden key. `forbidden_log_keys` in the justfile lists the
    forbidden keys (see security.md). Add a key there when a new secret
    or private value appears.
  - deadcode finds a function that `main` and the tests do not reach.
    Remove the function. Do not keep it for a possible future use.
  - `go mod tidy -diff` fails when `go.mod` or `go.sum` needs a change:
    run `go mod tidy`. Do not run it on `tools.mod`: it then adds the
    application modules to `tools.mod`. `go mod verify` checks the module
    cache against `go.sum`.
- `just ci` runs lint, types, complexity, build, race tests, the performance
  budgets (`just budget`, see observability.md), and govulncheck.
  The `tool` directives in `tools.mod` pin the tool versions, and
  `tools.sum` holds their checksums. The justfile runs each tool with
  `go tool -modfile=tools.mod`. Keep tools out of `go.mod`, so the
  application module has only the SQLite driver. To update a tool, run
  `go get -tool -modfile=tools.mod <package>@<version>`.
- The repository has no CI/CD pipeline. Run `just ci` before each commit.
  When the Dockerfile or the Go version changes, also run `docker build .`.
  Update the Go patch version in go.mod and Dockerfile together when
  security fixes arrive.
