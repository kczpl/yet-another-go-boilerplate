# yet-another-go-boilerplate

<p align="center">
  <img alt="Go" src="https://img.shields.io/badge/Go-1.27.5+-00ADD8?logo=go&logoColor=white">
  <img alt="net/http" src="https://img.shields.io/badge/net%2Fhttp-stdlib-00ADD8?logo=go&logoColor=white">
  <img alt="PostgreSQL" src="https://img.shields.io/badge/PostgreSQL-18-4169E1?logo=postgresql&logoColor=white">
  <img alt="pgx" src="https://img.shields.io/badge/pgx-v5-336791?logo=postgresql&logoColor=white">
  <img alt="htmx" src="https://img.shields.io/badge/htmx-2-3366CC?logoColor=white">
  <img alt="just" src="https://img.shields.io/badge/just-tasks-DE5FE9?logo=just&logoColor=white">
</p>

Minimal, feature-based Go web service template. Stdlib `net/http`,
PostgreSQL via [pgx](https://github.com/jackc/pgx), server-rendered HTML
with [htmx](https://htmx.org) (vendored, no JS build), embedded SQL
migrations, `log/slog`, and tests against a **real PostgreSQL** — no
frameworks, no ORM, no DI container, no mocks.

**One direct dependency: pgx.** Sessions, password hashing, CSRF
protection, rate limits, Server-Sent Events, templates, and migrations
come from the standard library. Background jobs run on one table in the
same database. Every model provider (Anthropic, Bedrock, Mistral, xAI,
local servers, TypeSafe) calls its API with `net/http` and uses no SDK.
`go.mod` pins the Go version, and the Dockerfile uses the same one.

## Starting a new project

This branch is the complete PostgreSQL application. Give the agent the
repository URL, the `postgres` branch, the new Go module path and an
empty destination. Follow [AGENTS.md](AGENTS.md#starting-a-new-project)
to export the committed files and run the checks. The new project needs
no other template branch.

Built on two references:

- [How I write HTTP services in Go after 13 years](https://grafana.com/blog/how-i-write-http-services-in-go-after-13-years/) (Mat Ryer) — `run()`, handler makers, explicit wiring
- [spf13/go-skills](https://github.com/spf13/go-skills) — feature packages instead of layer packages, stdlib-first, vendored into `.agents/skills/` ([why Go fits agentic coding](https://spf13.com/p/go-the-agentic-language/))

## Contents

- [Quickstart](#quickstart)
- [Design principles](#design-principles)
- [Architecture](#architecture)
- [Build a feature](#build-a-feature)
- [Work with models](#work-with-models)
- [Background jobs](#background-jobs)
- [Observability](#observability)
- [Testing](#testing)
- [Configuration](#configuration) · [Commands](#commands) · [Conventions](#conventions)
- [Working with AI agents](#working-with-ai-agents) · [Before production](#before-production)

## Quickstart

Run `just setup` once after `git init`. It keeps an existing `.env` and
prints the selected API and debug ports for a new file. Linked Git
worktrees get separate Compose projects. Use the printed HTTP port in
the examples below. A check at setup time cannot reserve a port against
other applications that start later.

GitHub Actions runs the checks and race tests on pushes and pull requests.
The separate budget step reports slow requests as warnings on hosted
runners. Query, allocation and size limits still fail the run. Use
`just budget` locally to enforce the latency limits too.

Use the Go version in `go.mod` and install [just](https://github.com/casey/just).
If you use mise or asdf, `.tool-versions` selects the same Go version.

```bash
just setup
just compose                                # full stack in Docker, or:
docker compose up postgres -d && just app   # the app on the host
just worker                                 # the background jobs (another terminal)
just adduser bob@example.com "Bob"          # prints a generated password, once
```

There is no register page: `just adduser` creates accounts, and
`just resetpassword` replaces a lost password. Log in at
<http://localhost:8080>. The `/me` dashboard has one card per example
feature:

| Card | Shows | Model |
|---|---|---|
| Notes | a database read with keyset pages | – |
| Chat | an LLM answer streamed over SSE | `LLM_MODEL` |
| Triage | a System One decision with probabilities | `SYSTEMONE_MODEL` |

Without keys, the cards use offline fake models. To call real models, see
[Work with models](#work-with-models).

## Design principles

The template makes a small number of deliberate choices. Each choice keeps
the code easy to read for a person and easy to change for a coding agent.

- **The standard library first.** A dependency must earn its place. The
  standard library already has a good router, templates, PBKDF2, CSRF
  protection, and structured logs. Fewer packages mean fewer upgrades and
  fewer security advisories.
- **Features, not layers.** Code that changes together lives together.
  One package holds one feature: its types, rules, SQL, handlers, and
  templates. There are no `services/`, `handlers/`, or `models/` packages.
- **Explicit wiring.** There is no DI container, no `init()`, and no
  global state. `app.New` builds the repositories and passes them to `newHandler`. A new dependency is a new
  constructor parameter, so the compiler finds every call site.
- **Fail closed.** An unset `ENVIRONMENT` means production. A bad config
  value, or a model without its key, stops the startup with a clear
  error. A silent fallback hides a mistake until production.
- **HTML first, JavaScript optional.** The server renders the HTML. Every
  flow works without JavaScript. htmx then upgrades forms to partial page
  swaps. Browser routes use only GET and POST, because an HTML form can
  send only these two methods.
- **A real database in tests.** A mock of the database tests the mock.
  Each test gets its own migrated PostgreSQL database in a few
  milliseconds, so the tests check the real SQL, constraints, and
  transactions.
- **Plain code over clever code.** Two similar handlers are better than
  one generic handler. There is no generic repository and no base struct.
  Each SQL query is written out next to the code that uses it. A reader
  (or an agent) understands one file without a tour of abstractions.
- **One look.** Black, white, and gray with one accent color, the Inter
  font, and round corners. The dark theme is the default;
  `<html data-theme="light">` shows the light theme. The Android
  template
  [yet-another-android-boilerplate](https://github.com/kczpl/yet-another-android-boilerplate)
  has the same look and the same values. The style guide of this
  template is [`.agents/rules/style.md`](.agents/rules/style.md). All values live in
  [`style.css`](internal/platform/web/static/style.css), and
  `just theme "#2563eb"` changes the accent (orange `#e9993a` by default).
- **Simple English in comments.** All comments follow
  [ASD-STE100 Simplified Technical English](https://www.asd-ste100.org/):
  short sentences, the active voice, and one term for each concept.

## Architecture

### Layout

```
cmd/api/            main: config → pool → migrate → app.New → server; subcommands: migrate, adduser, resetpassword, worker
migrations/         embedded SQL migrations, applied by default at startup (append-only, timestamp-named)
internal/
  platform/         shared infrastructure — features import it, it imports no feature
    config/         common settings and database configuration
    debug/          private listener for metrics, pprof and expvar
    metrics/        counters, gauges and histograms in Prometheus format
    database/       pgx pool + embedded SQL migrator
    logging/        slog construction + context-carried log attributes
    queue/          background jobs on a table: Send, Worker, retries, dead letters, schedules
    llm/            provider-neutral core for text models; anthropic/ (Claude, Bedrock),
                    chatcompletions/ (Mistral, xAI, local servers); both on net/http
    systemone/      provider-neutral core for System One models; typesafe/ (net/http)
    web/            layout, rendering, errors, middleware, rate limiter, SSE, static assets
  app/              composition: newHandler wires the routes, NewWorker wires the jobs
  auth/             sessions: cookie ↔ hashed token in the database; hourly cleanup job
  user/             example feature: login, /me dashboard
  note/             example feature: a list with keyset pages — the one to copy
  chat/             example LLM feature: ask a question, stream the answer
  triage/           example System One feature: route a support message
  testdb/           per-test isolated databases, cloned from a migrated template
```

### A feature is a vertical slice

Each feature package owns all of its layers as files:

```
internal/note/
  note.go           types, sentinel errors, ValidationError
  service.go        business rules (ownership, validation, page size)
  repository.go     Repository interface — defined next to its consumer
  postgres.go       Repo implementation, plain SQL
  http.go           Routes(mux, ...) + handlers
  templates/        pages + htmx fragments
  service_test.go   tests against a real database
```

Each file has one job:

| File | Does | Never does |
|---|---|---|
| `http.go` | parses the form, calls the service, renders or redirects | business rules, SQL |
| `service.go` | validates input, applies rules, picks the page size, owns prompts | sees `http.Request` or pgx types |
| `postgres.go` | runs SQL, maps driver errors to the feature's sentinels | makes product decisions |

A feature that grows gets more files (`http_share.go`), not subpackages.

### Request flow

```
request
  → LogRequests → RecoverPanics → SecureHeaders → MaxBytesHandler
  → root mux ─── /livez, /readyz, /static/          (no session, no CSRF)
  → PageHeaders → CrossOriginProtection → LoadIdentity
  → pages mux → <feature>.Routes
      → http.go → service.go → repository.go ← postgres.go → PostgreSQL
```

The middleware chain lives in `newHandler`
([`internal/app/app.go`](internal/app/app.go)). Tests build the same
handler as production, so the tests also cover the middleware, sessions,
and CSRF.

Handlers return errors instead of writing them. `web.E` turns a returned
error into one log line and one response:

| A handler returns | The client gets |
|---|---|
| `web.BadRequest("…")`, `web.NotFound("…")` | 400 or 404 with that message |
| any other error | an opaque 500 with the error type and request ID in logs |

A validation error is not an error response. The handler renders the form
again with status 422, the message, and the submitted values. Clients that
send `Accept: application/json` get a JSON error envelope instead of the
error page.

### Dependency direction

```
cmd/api ──► app ──► features (user, note, chat, triage) ──► auth ──► platform
                         └─────────────────────────────────────────► platform
```

- Features import `auth` and `platform`. Features never import each other.
- `platform` imports no feature.
- `app` is the only package that imports everything. `newHandler` wires the
  routes, and `app.NewWorker` wires the background jobs.

When feature A needs the logic of feature B, A declares a small interface
with only the methods that it calls. `newHandler` passes B's service in. When
a page needs the HTML of another feature, the browser loads it with htmx
(`hx-get`). The `/me` dashboard shows its cards this way.

Use `just routes` to find the package, identity check and rate limit of a route.
Run `just architecture` after you add a package. It reports the source
line for a feature that imports another feature, a platform package that
imports a feature, or a feature that uses the database driver outside
its repository. It also checks test imports and third-party packages.

### Migration roles

By default `MIGRATION_MODE=auto` applies pending files at startup. For separate
roles, run `api migrate` once with the owner connection before starting the
new release. Set `MIGRATION_MODE=check` for the API, worker and application
commands. Give their role SELECT on `schema_migrations` and the required
data and sequence grants. Check mode needs no CREATE privilege or migration
lock. It fails startup on a missing file or unreadable ledger, and allows
extra files from newer versions. Keep migrations backward compatible during
rollouts. An explicit `api migrate` always applies files, even in check mode.

### Database constraints

The `enforce_storage_contract` migration checks existing users, notes,
and sessions. It requires UUIDv7 resource ids, nonblank names and notes,
a nonempty password hash, an email of at most 254 bytes, and 64 lowercase
hex digits per session hash. PostgreSQL also checks that timestamps are
finite. Allow for table scans and locks on a populated database.
If imported rows violate a check, the migration rolls back. Correct the
source data before you retry. See the [database rules](.agents/rules/database.md).

## Build a feature

This walkthrough adds a `toy` feature. The full checklist is in
[`.agents/rules/core.md`](.agents/rules/core.md).

1. **Schema.** Run `just makemigration create_toys` and write the SQL.
   Set `DEFAULT uuidv7()` and check the version of the id. Use finite
   `timestamptz` values and `text` with a `CHECK` for each enum. Add an
   index on the owner plus the list order. To change a table, add a
   migration file.
2. **Copy.** Copy `internal/note/` to `internal/toy/` and rename the
   types.
3. **Rules.** Put the validation and the decisions in `service.go`. Each
   method takes `ctx`, then the owner id, then the resource id. Return the
   feature's `ValidationError` for bad input.
4. **SQL.** Write the queries in `postgres.go` with `pgx.NamedArgs`. Each
   list query has a `LIMIT`. Ownership is a `WHERE ... AND user_id =
   @user_id` condition, so a foreign row looks the same as a missing row.
5. **Routes.** Register the routes in `http.go`. Every authenticated route
   gets the guard and the error adapter:

   ```go
   func Routes(mux *http.ServeMux, logger *slog.Logger, svc *Service) {
   	mux.Handle("GET /toys", auth.RequireIdentity(web.E(logger, handleToys(svc))))
   	mux.Handle("POST /toys", auth.RequireIdentity(web.E(logger, handleToyAdd(svc))))
   }
   ```

   A handler answers an htmx request with a fragment and a plain form
   with a redirect, so the page works with and without JavaScript.
6. **Wiring.** Add `toys toy.Repository` to `repositories` in
   `internal/app/app.go`. Set `toys: toy.NewRepo(db)` in
   `internal/app/database.go`. Connect the service and its routes in
   `newHandler` in `internal/app/app.go`.

   ```go
   toys := toy.NewService(repos.toys)
   toy.Routes(pages, logger, toys)
   ```

7. **Tests.** Write `internal/toy/service_test.go` for the rules and the
   SQL, and `internal/app/toys_test.go` for the user flows. See
   [Testing](#testing).
8. **Dashboard (optional).** Add an `hx-get="/toys"` placeholder to
   `internal/user/templates/me.html`.
9. **Check.** Run `just ci`.

A feature that stores nothing (like `chat` or `triage`) skips the schema
and has no `repository.go` or `postgres.go`.

## Work with models

### Two kinds of model

The template separates two kinds of model, because they do different
jobs:

| | LLM | System One |
|---|---|---|
| Job | writes text: an answer, a summary, a draft | judges a state: picks an option, gives a score, or checks a statement, with calibrated probabilities |
| Core package | [`internal/platform/llm`](internal/platform/llm) | [`internal/platform/systemone`](internal/platform/systemone) |
| Interface | `Stream(ctx, req, onText)` | `Ask(ctx, req)` |
| Default model | `LLM_MODEL` (`fake/echo`) | `SYSTEMONE_MODEL` (`fake/uniform`) |
| Real providers | `anthropic`, `bedrock`, `mistral`, `xai`, `local` (see below) | `typesafe` — Jev, plain `net/http` |
| Example feature | [`internal/chat`](internal/chat) | [`internal/triage`](internal/triage) |

A feature depends only on the core interface. It never imports a provider
package or an SDK. To change the vendor, you change one environment
variable.

### Configure a model

A model reference has the form `provider/model`. Set the model and its key
in `.env`, then restart the app:

```bash
LLM_MODEL=anthropic/claude-opus-5-5
ANTHROPIC_API_KEY=sk-ant-...
SYSTEMONE_MODEL=typesafe/jev-latest
TYPESAFE_API_KEY=...
```

The LLM providers:

| Provider | Example `LLM_MODEL` | Setting | Adapter |
|---|---|---|---|
| `anthropic` | `anthropic/claude-opus-5-5` | `ANTHROPIC_API_KEY` | `llm/anthropic` (the Messages API) |
| `bedrock` | `bedrock/us.anthropic.claude-sonnet-5` | `BEDROCK_API_KEY`, `BEDROCK_REGION` | `llm/anthropic` on the Anthropic route of Amazon Bedrock |
| `mistral` | `mistral/mistral-large-latest` | `MISTRAL_API_KEY` | `llm/chatcompletions` |
| `xai` | `xai/grok-4` | `XAI_API_KEY` | `llm/chatcompletions` |
| `local` | `local/llama3.2` | `LOCAL_LLM_URL` | `llm/chatcompletions` (Ollama, vLLM, llama.cpp) |

To change the model or the vendor, change `LLM_MODEL` and set the key. The
features do not change. Mistral, xAI, and the local servers use the shape
of the Chat Completions API, so one small adapter on `net/http` serves all
three.

`app.NewModels` ([`internal/app/models.go`](internal/app/models.go))
registers a provider only when its key is set. A model of a provider
without its key stops the startup, and the error names the missing key.

Without keys, the app uses two offline fakes. `fake/echo` returns the
question as the answer. `fake/uniform` gives every option the same
probability. You can develop and test every flow without an account at a
model vendor.

### Call a model from a feature

A feature owns its prompt and its limits. They are constants in its
`service.go`, next to the code that uses them
([`internal/chat/service.go`](internal/chat/service.go)):

```go
const maxQuestionLength = 2000      // caps the input cost
const maxAnswerTokens = 4096        // caps the output cost
const answerTimeout = 2 * time.Minute

func (s *Service) Stream(ctx context.Context, question string, onText func(string) error) (llm.Response, error) {
	req, err := s.request(question) // validates the input, builds llm.Request
	if err != nil {
		return llm.Response{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, answerTimeout)
	defer cancel()
	return s.models.Stream(ctx, req, onText)
}
```

`newHandler` passes the provider and the default model to the constructor:
`chat.NewService(models.LLM, cfg.LLMModel)`. When one feature needs a
different model, add a config field such as `SUMMARY_MODEL`.

### Cost and safety guards

Each model call costs money and handles private text. The examples show
the guards that a model feature needs:

- **Input cap.** The service rejects a question that is too long.
- **Output cap.** Each request sets `MaxTokens`. The fake model rejects a
  request without it, so a forgotten cap fails the tests.
- **Timeout.** Each call has its own `context.WithTimeout`. The call also
  stops when the client leaves.
- **Rate limit.** Each model endpoint has its own `web.RateLimiter` in
  `newHandler`: chat allows 5 questions at once, then 1 every 10 seconds.
- **No transactions.** Never call a model inside a database transaction.
  Call the model first, then write the result.
- **No hidden retries.** The adapters do not retry. A rate limit or an
  overloaded server returns an error at once. When a call must succeed
  later, run it in a [background job](#background-jobs): the queue
  retries it with a backoff.
- **Untrusted output.** Check the model output like user input.
  `triage` rejects an unknown option and a probability outside 0..1. The
  page shows model text only as text, never as HTML.
- **Private logs.** The app logs only the model version and the token
  counts. It never logs a key, a prompt, or an answer.

Before production, also add a budget for each account and a spend limit at
each provider (see [Before production](#before-production)).

### Stream an answer

The chat feature streams the answer with Server-Sent Events. The browser
sends a POST with `fetch` ([`static/app.js`](internal/platform/web/static/app.js))
instead of `EventSource`, because `EventSource` can send only GET, and the
CSRF guard does not cover GET. The server does all checks that can fail
with an error status (session, rate limit, form) before the stream
starts. After that, an error becomes an `error` event. Without
JavaScript, the same POST returns a full page with the complete answer.

### Add a provider

When the vendor has an API with the shape of the Chat Completions API
(for example Groq, OpenRouter, or a vLLM server), you need no new package.
Add the key or the URL to the config and register one more
`chatcompletions.New(baseURL, key)` in `newLLM`.

For another API, create a subpackage `internal/platform/llm/<name>/` or
`internal/platform/systemone/<name>/` that implements the core interface.
Call the API with plain `net/http`, not with the SDK of the vendor: an
SDK adds many indirect modules. Add the key to the config, register the
provider in `app.NewModels`, and test the adapter against an
`httptest.Server`. The
[provider checklist](.agents/rules/models.md#add-a-provider) covers each step.

## Background jobs

Read the [job rules](.agents/rules/jobs.md) before you add a handler or a schedule.

Background jobs run on one table in PostgreSQL: `queue_messages`
([`migrations/`](migrations), `*_create_queue.sql`).
[`internal/platform/queue`](internal/platform/queue) sends, runs, and
retries the messages. There is no broker, no extension, and no extra Go
module. The same binary runs the HTTP server and the worker:

```bash
just worker                                                      # the worker on the host
docker compose up --build --scale worker=3 api worker postgres   # three workers share the messages
```

### How a message moves through the queue

A row of `queue_messages` is one message. The column `run_at` is the time
at which the message is due.

```
          Send                   claim               handler
producer ─────► queue_messages ─────────► worker ──────────────► done: the row is deleted
                      ▲                     │
                      │ run_at + backoff    │ handler error
                      └─────────────────────┤
                                            │ no retries left, or queue.Permanent
                                            └──► dead letter: dead_at + last_error (kept 7 days)
```

1. **Send.** `queue.Send` inserts a row in the transaction of the write.
   The message is due at once. A schedule slot inserts a row in the same
   way.
2. **Claim.** A worker asks for due messages each second. It takes the due
   message with the oldest `run_at` (`FOR UPDATE SKIP LOCKED`), so each
   message goes to one worker. The same statement moves `run_at` forward
   by a lease and counts the run. The lease is the longest handler timeout
   plus 1 minute.
3. **Handle.** The worker calls the handler of the message type. The
   context of the handler ends at the timeout of its type. One worker
   process runs up to 4 messages at the same time (`concurrency` in
   [`worker.go`](internal/platform/queue/worker.go)).
4. **Store.** A done message is deleted. A failed message gets a new
   `run_at` after a backoff, and `last_error` keeps the error text. A
   message with no retries left becomes a dead letter.
5. **Crash.** A crash leaves the claimed row in the table. The message
   becomes due again when its lease ends.
6. **Maintain.** Each minute, a worker deletes the dead letters that are
   older than 7 days.

### Send a message

A feature sends a message in the repository method that writes its rows,
in the same transaction. The message then exists only when the rows exist:

```go
// internal/toy/postgres.go
err := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
	// ... INSERT INTO toys ...
	_, err := queue.Send(ctx, tx, "toy.send_receipt", receipt{ToyID: toy.ID}) // ids, never secrets
	return err
})
```

A message type has the form `<feature>.<action>`, with 1 to 100
characters: `a-z`, `0-9`, `_`, and `.`. A new type needs no migration.

### Handle a message

A feature registers its handlers and its schedules in `jobs.go`, as it
registers its routes in `http.go`. The session cleanup is the example
([`internal/auth/jobs.go`](internal/auth/jobs.go)):

```go
func Jobs(w *queue.Worker, svc *Service) {
	w.Handle(deleteExpiredType, time.Minute, handleDeleteExpired(svc))
	w.Schedule(deleteExpiredType, time.Hour, 0) // every hour, on the hour (UTC)
}
```

`app.NewWorker` ([`internal/app/worker.go`](internal/app/worker.go)) calls
the `Jobs` function of each feature. It is the wiring point of the jobs, as
`newHandler` connects the routes.

### Retries, schedules, and shutdown

- **Retries.** A handler error runs the message again after a backoff:
  15 s, 30 s, 1 min, and so on, up to 1 hour, plus up to 25 % random
  jitter. After 10 retries (about 3 hours, so a job outlives a short
  outage of a provider), the message becomes a dead letter with the error
  text in `last_error`. `queue.Permanent(err)` makes it a dead letter at
  once, for example for a bad payload. A panic and a timeout count as
  errors.
- **A message that never finishes.** Each claim counts a run, also a run
  that a crash stopped (for example, out of memory). A message that did
  not finish in 11 runs becomes a dead letter, and its handler does not
  run again. So a message that crashes the process cannot stop the queue.
- **A type without a handler** also retries and then becomes a dead
  letter. Register a handler for each type that the code sends.
- **Schedules.** `Schedule(type, every, offset)` sends one message in each
  slot, in UTC. `every = 24h` and `offset = 3h` send it daily at 03:00
  UTC. A weekly slot starts on Monday. The row of the type in
  `queue_schedules` keeps the last slot, and an upsert sends each slot
  once, also with many workers. Nobody sends the slots that passed while no
  worker ran. Two slots can run at the same time when a run takes longer
  than the interval.
- **Shutdown.** On SIGTERM, the worker takes no new message and gives the
  running handlers 10 s. Then it ends their contexts. A stopped message
  returns to the queue at once, and the stopped run does not count, so a
  deploy cannot make a dead letter. The compose `stop_grace_period` of the
  worker is 15 s for this reason.

### Many workers, one database

- **Delivery is at least once.** A crash during a run delivers the message
  again after its lease. Write each handler so that a second run is safe:
  check the state first, use an upsert, or send the message id as the
  idempotency key to an external service. An id never comes back for a new
  message.
- **More workers give more throughput.** Each worker process runs 4
  messages at the same time, so a slow model call does not stop the other
  jobs until all handlers are busy. Start more replicas for more.
- **No order.** Messages that run at the same time can finish in any
  order. When a job must follow another job, send it from the handler of
  the first job.
- **Connections.** Each process has its own pool (the pgx default is the
  larger of 4 and the number of CPUs; set `pool_max_conns` in
  `DATABASE_URL` to change it). Keep the sum over all API and worker
  replicas below `max_connections` of PostgreSQL.
- **Payloads and logs.** Store ids in a payload, not secrets or private
  text. The worker logs the message id, the type, the retry count, and the
  error type. The log omits the message and payload. `last_error` stores the error text, so keep
  private text out of the handler errors.

### Operate the queue

The worker serves its metrics on `DEBUG_ADDR` (`just metrics 6061`):
`queue_messages_total` counts the results. The state of the queue is in the
table:

```sql
-- The due messages and the age of the oldest one.
SELECT count(*), now() - min(run_at) AS behind FROM queue_messages
WHERE dead_at IS NULL AND run_at <= now();

-- The dead letters and their errors.
SELECT id, type, runs, last_error, dead_at FROM queue_messages
WHERE dead_at IS NOT NULL ORDER BY id;

-- Run one dead letter again (here the message with the id 42).
UPDATE queue_messages SET dead_at = NULL, runs = 0, last_error = NULL, run_at = now()
WHERE id = 42;
```

Set alerts on these signals:

- **A message became a dead letter.** The worker logs `message failed; it
  goes to the dead letter queue` at ERROR. The maintenance deletes a dead
  letter after 7 days, so the alert must come before that.
- **The queue falls behind.** `behind` grows, for example over 5 minutes.
  No worker runs, or the workers cannot keep up.
- **A query of a worker failed.** The worker logs `running the due
  messages` at ERROR and tries again after 5 seconds.

Know these limits before you depend on the queue:

- **A handler must return when its context ends.** Go cannot stop a
  goroutine from the outside. A handler that ignores its context keeps one
  of the 4 slots until the process exits. After its lease, another worker
  runs the message again, and the late result does not count.
- **Latency.** An idle worker starts a message within about 1 second after
  the commit.
- **Not included:** priorities, delayed messages, unique messages, a cancel
  operation, LISTEN/NOTIFY wakeups, and an admin page. Add one only when a
  feature needs it.

## Observability

The app tells what it does in logs, metrics, and performance budgets.
Everything uses the standard library. The details are in
[`.agents/rules/observability.md`](.agents/rules/observability.md).

**Logs.** Each record is one JSON line with one schema: `service`,
`version`, `env`, `request_id` or `message_id`, `user_id`, and each
duration as a number under a key that ends in `_ms`. Each request, each
job message, and each model call writes one summary record:

```json
{"level":"INFO","msg":"request","service":"api","route":"GET /notes","status":200,
 "duration_ms":0.59,"bytes":5120,"db_queries":2,"db_ms":0.41,"request_id":"FFRO…","user_id":"0199…"}
```

When a request acquires PostgreSQL connections, `db_pool_wait_ms` sums
the time spent acquiring them, including connection setup and failed
attempts. Compare it with `db_ms` (SQL time). Concurrent operations can
overlap. These totals need not add up to the request duration.

A query of 100 ms or more writes a `slow query` warning with its SQL
(never its arguments). A request of 1 s or more writes `slow request`. An
error is never silent: each failed request and job writes an ERROR record
with its id, and `log_records_total` counts it.

**Metrics.** `/metrics` on the loopback debug listener serves the
Prometheus text format: requests by route and status, durations, queries,
the connection pool, the queue, model calls and tokens, log errors, and
the Go runtime.

Check `http_requests_in_flight` for work that has yet to finish.
If `http_aborted_requests_total` grows, find `aborted=true` in the
request logs. A partial response can have status 200 even if a handler
failed. Use its request id to find the error.

Run `just activity` to see the p95 latency, maximum query count, 4xx,
5xx, and aborted responses per route. Pass `slowest_request_id` to
`just trace`. These commands use `jq` and the existing JSON logs.

**Debug.** `just app` and `just worker` also write JSON logs to `.logs/`
and serve `/metrics` on `localhost:6060` and `localhost:6061`:

```bash
just activity      # Summarize the last 1000 requests by route.
just errors        # Show WARN and ERROR records.
just trace <id>    # all records of one request or one job message
just slow 100      # everything that took 100 ms or more
just metrics       # the counters of the API (just metrics 6061: the worker)
```

**Performance budgets.** `just budget` runs the full app against a real
database with 10,000 notes and measures the p95 latency, the queries per
request, and the memory per request of the main pages, the slow queries,
the WARN and ERROR records, the heap, the binary size, and the assets.
`perf/budgets.json` sets a ceiling for each value; a value above it fails
`just ci`. The report compares each value with `perf/baseline.json`:

| Metric | Baseline | This run | Impact | Ceiling | |
|---|--:|--:|--:|--:|:-:|
| GET /notes, 10,000 notes: p95 latency | 0.52 ms | 0.49 ms | −0.03 ms (−5.8%) | 5.00 ms | ✅ |
| GET /notes, 10,000 notes: queries per request | 2 | 2 | 0 | 2 | ✅ |
| Binary size | 14.3 MiB | 14.3 MiB | 0.0 MiB | 16.0 MiB | ✅ |

The budgets show a coding agent what this project optimizes, and they
give it a test that it can run. `just budget-accept` stores the values of
the last run as the new baseline.

## Testing

```bash
just test                        # starts postgres-test, runs go test -race ./...
just test -run TestNotes         # extra arguments go to go test
just architecture                # Check imports without a database.
just routes                      # List the HTTP routes and their guards.
just ci                          # Run all checks, including performance budgets.
```

`just test` starts a PostgreSQL container for tests on port 5433. It keeps
its data in memory (tmpfs). Set `POSTGRES_TEST_PORT` when that port is
busy. The race detector is always on.

### A database per test

```go
pool := testdb.New(t) // a private, migrated database; dropped after the test
```

`testdb.New` clones a migrated template database. A clone takes a few
milliseconds, so every test gets its own database and can run with
`t.Parallel()`. Tests commit freely: there is no shared state and no
rollback trick. The template name includes a hash of the migrations, so a
new migration rebuilds the template automatically.

### What to test where

| Layer | Where | Checks |
|---|---|---|
| User flows | `internal/app/<feature>_test.go` | status codes, redirects, and HTML through the full `app.New` handler, on the htmx path and the no-JS path |
| Security invariants | `internal/app/security_test.go`, `auth_test.go` | headers, CSRF, body cap, unified 404, cookie flags, login rate limit |
| Business rules + SQL | `internal/<feature>/service_test.go` | validation, ownership, pages — against a real database |
| Model features | `internal/chat`, `internal/triage` | prompt, caps, and decisions with a stub provider, no database |
| Provider adapters | `internal/platform/llm/anthropic`, `llm/chatcompletions`, `systemone/typesafe` | request mapping, response parsing, errors without the key — against `httptest.Server` |
| Job queue | `internal/platform/queue`, `internal/app/worker_test.go` | send, claims, leases, retries, dead letters, schedules, shutdown, many workers — against a real database |
| Platform | `internal/platform/*`, `cmd/api` | migrator, middleware, config, SSE, startup |

A flow test reads like a user session. The test client in
[`client_test.go`](internal/app/client_test.go) keeps the session cookie
and has helpers for both paths:

```go
func TestNotesFlow(t *testing.T) {
	t.Parallel()
	c := newClient(t) // the production config: __Host- cookie, HSTS
	c.register("bob@example.com", "Bob", "s3cret-pass")

	rec := c.htmxPost("/notes", url.Values{"text": {"Buy milk"}})
	wantStatus(t, rec, http.StatusOK)
	wantContains(t, rec, "Buy milk")
	wantFragment(t, rec) // a bare htmx fragment, not a full page
}
```

Three rules keep the suite trustworthy:

- **No live models.** Tests use the fakes or a stub provider:
  `newClientWithModels(t, app.Models{LLM: failingModel{}})`.
- **No sleeps.** A test waits for an explicit signal, never for time. The
  only exceptions wait for a real server deadline.
- **Extend, do not delete.** When a change breaks a security test, fix the
  change or extend the test.

Browser checks complement these tests. An HTTP test cannot see a CSP
violation or a broken DOM swap, so check the page in a browser when an
htmx flow changes. The full test rules are in
[`.agents/rules/testing.md`](.agents/rules/testing.md).

## Configuration

All settings come from the environment (`config.Load`). `Config.Validate`
stops the startup on a bad value.

| Variable | Default | Notes |
|---|---|---|
| `ENVIRONMENT` | `production` | `development`, `staging`, or `production`. Unset means production: `DATABASE_URL` is required, the cookie is `Secure`, and HSTS is on. The `just` host recipes default to `development`. |
| `MIGRATION_MODE` | `auto` | Apply pending migrations or use `check` to verify the ledger without DDL. |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error`. `debug` also logs every SQL query. |
| `LOG_FORMAT` | `text` in development, else `json` | `json` or `text`. |
| `LOG_FILE` | – | Also write each record as a JSON line to this file. It starts empty at each start. `just app` uses `.logs/api.jsonl`. |
| `HOST` / `PORT` | `localhost` / `8080` | The bind address. The Docker image sets `HOST=0.0.0.0`. |
| `DATABASE_URL` | – (development: local) | Each connection gets `statement_timeout=5s`; add `?statement_timeout=…` to change it. |
| `CLIENT_IP_HEADER` | – | The header in which a trusted proxy sends the client address (`X-Forwarded-For`). The rate limits use its last address. Leave it empty without a proxy. |
| `DEBUG_ADDR` | – | A loopback `host:port` for `/metrics`, pprof, and expvar (`localhost:6060`). Never expose it. `just app` uses `localhost:6060`, `just worker` uses `WORKER_DEBUG_ADDR` or `localhost:6061`. |
| `LLM_MODEL` | `fake/echo` | The default text model as `provider/model`. |
| `SYSTEMONE_MODEL` | `fake/uniform` | The default System One model as `provider/model`. |
| `ANTHROPIC_API_KEY` | – | Registers the `anthropic` provider. |
| `BEDROCK_API_KEY` | – | Registers the `bedrock` provider (an Amazon Bedrock API key). Needs `BEDROCK_REGION`. |
| `BEDROCK_REGION` | – | The AWS region of Bedrock, for example `us-east-1`. |
| `MISTRAL_API_KEY` | – | Registers the `mistral` provider. |
| `XAI_API_KEY` | – | Registers the `xai` provider. |
| `LOCAL_LLM_URL` | – | Registers the `local` provider: the base URL of a local server, for example `http://localhost:11434/v1` (Ollama). In Docker, use `host.docker.internal`. |
| `TYPESAFE_API_KEY` | – | Registers the `typesafe` provider. |

## Commands

The shared `justfile` imports the commands for this database from
[`database.just`](database.just). Run `just` to list the commands.

```bash
just app / compose / build / fmt / lint / types / complexity / test / ci
just worker                           # run the background jobs on the host
just migrate                          # apply migrations even in check mode
just makemigration create_toys_table  # new migration file (timestamp-named)
just adduser bob@example.com "Bob"    # create an account, prints the password
just resetpassword bob@example.com    # new password for a lost one, ends all sessions
just theme "#2563eb"                  # new accent color in style.css and the favicon
just vulncheck                        # govulncheck
just budget / budget-accept           # performance budgets / accept the new baseline
just errors / trace <id> / slow 250   # read the logs of the running app
just metrics                          # the metrics of the API (6061: the worker)
```

`just ci` runs lint (`just architecture`, `go vet`, `go fix -diff`, staticcheck, errcheck,
exhaustive, sloglint, deadcode, `go mod tidy -diff`, `go mod verify`,
gofmt), types, cognitive complexity (gocognit, at most 10), race tests
against PostgreSQL in a random order (`-shuffle=on`), the performance
budgets, and govulncheck.
See [development checks](.agents/rules/core.md#development-checks) for the shared checks.
The repository has no CI/CD pipeline, so
run `just ci` before each commit. `tools.mod` pins the tool versions
with `tool` directives, and the justfile runs them with
`go tool -modfile=tools.mod`. The tools do not add application
dependencies to `go.mod`.

The password reset command changes the password and revokes all sessions
of the account in one transaction. If either database write fails, the
old password and sessions remain valid. Both account commands print the
generated password after commit. If output fails, the account change
persists. Use `just resetpassword <email>` with a working terminal.

## Conventions

The rules in `.agents/rules/` are the single source of truth for the
conventions, for people and for coding agents. This README explains the
ideas; the rules hold the details.

| Rule | Covers |
|---|---|
| [`core.md`](.agents/rules/core.md) | package layout, dependency direction, services and errors |
| [`models.md`](.agents/rules/models.md) | model providers, configuration, calls and usage |
| [`jobs.md`](.agents/rules/jobs.md) | handlers, schedules, retries and shutdown |
| [`http.md`](.agents/rules/http.md) | middleware chain, handlers, htmx fragments and redirects, SSE, templates, auth |
| [`style.md`](.agents/rules/style.md) | the look of the pages: colors, accent, theme, type, shapes, spacing, the CSS classes, htmx and the look |
| [`database.md`](.agents/rules/database.md) | repositories, SQL, keyset pages, transactions, timeouts, migrations |
| [`testing.md`](.agents/rules/testing.md) | a real database per test, what to test where, the checks |
| [`security.md`](.agents/rules/security.md) | sessions, passwords, CSRF, headers, rate limits, the production checklist |
| [`observability.md`](.agents/rules/observability.md) | the log schema, errors that are never silent, metrics, debugging, the performance budgets |

Third-party code (pgx, htmx, the Inter font, the vendored skills) is listed
in [`docs/third-party.md`](docs/third-party.md).

## Working with AI agents

[AGENTS.md](AGENTS.md) maps each task to a rule and an example. Read
the relevant files before an edit. Keep the instructions in one place.
Do not add a separate `CLAUDE.md` or `.claude/` directory.

## Before production

The template deliberately has no public registration, no reset page, and
no generic unit of work: `api adduser` and `api resetpassword` manage the
accounts. Point the orchestrator at `/livez` (liveness, no
database) and `/readyz` (readiness, a database ping). Run the worker as a
separate deployment (`api worker`) with a stop grace period of at least
15 s, and set the alerts from [Operate the queue](#operate-the-queue).
Before a public deployment, work through "Not Included — Add Before
Production" in [`.agents/rules/security.md`](.agents/rules/security.md):
TLS, limits for many replicas, a model budget, metrics, backups, and
database roles.
