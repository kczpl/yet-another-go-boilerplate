# yet-another-go-boilerplate

<p align="center">
  <img alt="Go" src="https://img.shields.io/badge/Go-1.27.5+-00ADD8?logo=go&logoColor=white">
  <img alt="net/http" src="https://img.shields.io/badge/net%2Fhttp-stdlib-00ADD8?logo=go&logoColor=white">
  <img alt="SQLite" src="https://img.shields.io/badge/SQLite-3.54-003B57?logo=sqlite&logoColor=white">
  <img alt="modernc.org/sqlite" src="https://img.shields.io/badge/modernc.org%2Fsqlite-pure%20Go-003B57?logo=go&logoColor=white">
  <img alt="htmx" src="https://img.shields.io/badge/htmx-2-3366CC?logoColor=white">
  <img alt="just" src="https://img.shields.io/badge/just-tasks-DE5FE9?logo=just&logoColor=white">
</p>

Minimal, feature-based Go web service template. Stdlib `net/http`,
SQLite via [modernc.org/sqlite](https://pkg.go.dev/modernc.org/sqlite) and
`database/sql`, server-rendered HTML with [htmx](https://htmx.org)
(vendored, no JS build), embedded SQL migrations, `log/slog`, and tests
against a **real SQLite database** — no frameworks, no ORM, no DI
container, no mocks.

**One direct dependency: modernc.org/sqlite.** The driver is pure Go, so
the build needs no C compiler (`CGO_ENABLED=0`). It pulls a few indirect
modules, such as `modernc.org/libc`. Sessions, password hashing, CSRF
protection, rate limits, Server-Sent Events, templates, and migrations
come from the standard library. Background jobs run on a small queue
table in the same SQLite file, and the worker runs in the server process.
Every model provider (Anthropic, Bedrock, Mistral, xAI, local servers,
TypeSafe) calls its API with `net/http` and uses no SDK. `go.mod` pins
the Go version, and the Dockerfile uses the same one.

## Starting a new project

This branch is the complete SQLite application. Give the agent the
repository URL, the `sqlite` branch, the new Go module path and an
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
- [The database](#the-database)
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

`just test` runs the race
detector, which needs a C compiler such as gcc. The queue queries in
[Operate the queue](#operate-the-queue) need the `sqlite3` CLI.

```bash
just setup
just app                             # the server and the jobs in one process; the file is data/app.db
just adduser bob@example.com "Bob"   # in another terminal; prints a generated password, once
```

To run the app in Docker, use `just compose`. The database file then
lives in the named volume `app_data` at `/data`, so create the account in
the container:

```bash
just compose
docker compose exec api /app adduser bob@example.com "Bob"
```

The image is distroless and runs as the nonroot user (uid 65532). An
empty named volume gets this owner. A bind mount needs a host directory
that uid 65532 can write.

There is no register page: `adduser` creates accounts, and
`resetpassword` replaces a lost password. Log in at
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
  Each test gets its own migrated SQLite file, so the tests check the
  real SQL, constraints, and transactions. The tests need no server and
  no Docker.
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
cmd/api/            main: config → database → migrate → app.New → server + worker;
                    subcommands: migrate, adduser, resetpassword, backup
migrations/         embedded SQL migrations, applied on startup (append-only;
                    new files are timestamp-named)
internal/
  platform/         shared infrastructure — features import it, it imports no feature
    config/         common settings and database configuration
    debug/          private listener for metrics, pprof and expvar
    metrics/        counters, gauges and histograms in Prometheus format
    database/       SQLite open + settings, transactions, backup, time helpers, migrator
    logging/        slog construction + context-carried log attributes
    queue/          background jobs on a SQLite table: retries, dead letters, schedules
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
  testdb/           a fresh, migrated SQLite file for each test
```

### A feature is a vertical slice

Each feature package owns all of its layers as files:

```
internal/note/
  note.go           types, sentinel errors, ValidationError
  service.go        business rules (ownership, validation, page size)
  repository.go     Repository interface — defined next to its consumer
  sqlite.go         Repo implementation, plain SQL
  http.go           Routes(mux, ...) + handlers
  templates/        pages + htmx fragments
  service_test.go   tests against a real database
```

Each file has one job:

| File | Does | Never does |
|---|---|---|
| `http.go` | parses the form, calls the service, renders or redirects | business rules, SQL |
| `service.go` | validates input, applies rules, picks the page size, owns prompts | sees `http.Request` or driver types |
| `sqlite.go` | runs SQL, maps driver errors to the feature's sentinels | makes product decisions |

A feature that grows gets more files (`http_share.go`), not subpackages.

### Request flow

```
request
  → LogRequests → RecoverPanics → SecureHeaders → MaxBytesHandler
  → root mux ─── /livez, /readyz, /static/          (no session, no CSRF)
  → PageHeaders → CrossOriginProtection → LoadIdentity
  → pages mux → <feature>.Routes
      → http.go → service.go → repository.go ← sqlite.go → the SQLite file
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

## The database

The app keeps all its data in one SQLite file at `DATABASE_PATH`.
`database.Open`
([`internal/platform/database/database.go`](internal/platform/database/database.go))
creates the file and its directory. It sets these options on each
connection:

| Setting | Effect |
|---|---|
| `journal_mode=WAL` | Readers do not wait for the writer. |
| `foreign_keys=on` | SQLite enforces `REFERENCES` and `ON DELETE CASCADE`. |
| `busy_timeout=5s` | A writer waits up to 5 s for the write lock. Then it gets an error. |
| `synchronous=NORMAL` | A commit does not wait for fsync. A power loss can lose the last commits, but the file stays consistent. |
| `journal_size_limit=64MiB` | SQLite can trim a large WAL when it resets the file. The active WAL can still grow. |
| `_txlock=immediate` | Each transaction takes the write lock at `BEGIN`, so two transactions cannot deadlock on a lock upgrade. |

One process opens at most 10 connections. SQLite lets one connection
write at a time, so keep each transaction short. Never call a model or
another network service inside a transaction.

The `sqlite3` CLI does not use these settings. Before you change the
live file by hand, run these two commands in the CLI:

```sql
.timeout 5000
PRAGMA foreign_keys = ON;
```

Without the timeout, a write fails at once when the app holds the write
lock. Without `foreign_keys`, `DELETE FROM users` keeps the sessions and
the notes of the user. The image has no shell, so in Docker run the CLI
in a small image on the volume. SQLite gives a new `-wal` or `-shm` file
the owner of the database file, also when root runs the CLI:

```bash
docker run --rm -it -v <project>_app_data:/data alpine sh -c 'apk add -q sqlite && sqlite3 /data/app.db'
```

The data follows these rules:

- **Timestamps** are `TEXT` in `database.TimeLayout`
  (`2006-01-02T15:04:05.000Z`: UTC, with milliseconds). Text in this form
  sorts in time order, so SQL can compare and index it. SQL writes the
  current time with `strftime('%Y-%m-%dT%H:%M:%fZ', 'now')`.
- **Times in Go.** Pass a time to a query with `database.FormatTime(t)`,
  and read one with `database.ScanTime(&t)`. Never pass a `time.Time` to
  a query: the driver writes it in another form, and the comparisons with
  the stored text are then wrong.
- **Ids** are `TEXT` UUIDv7 values. The repository makes them with
  `uuid.NewV7()` from the standard library.
- **Tables** are `STRICT`, so SQLite rejects a value of the wrong type.
- **Migrations.** The embedded files in `migrations/` run at startup in
  lexical order, each file in one transaction. The immediate transaction
  serializes two processes that migrate at the same time. Never edit an
  applied file. `just makemigration <name>` creates a new file with a
  timestamp prefix.

The `enforce_storage_contract` migration checks existing users, notes,
and sessions. It requires UUIDv7 resource ids, nonblank names and notes,
a nonempty password hash, an email of at most 254 bytes, and 64 lowercase
hex digits per session hash. SQLite rebuilds the three tables and checks
UTC timestamps with milliseconds. Allow disk space for the copies and
take a backup before the upgrade.
If imported rows violate a check, the migration rolls back. Correct the
source data before you retry. See the [database rules](.agents/rules/database.md).

### Back up and restore the database

`just backup <file>` (`/app backup <file>` in the image) writes a
consistent copy of the database with `VACUUM INTO`. The app can run and
write at the same time. The command does not apply the migrations, so
the binary of a new release can copy the database of the old one before
a deploy. It fails when the file exists, and when the database file at
`DATABASE_PATH` does not exist. Only the owner can read the
copy (mode 0600). The command runs `quick_check` and `foreign_key_check`
on the copy before reporting success. Allow time for an extra scan. Use
a fresh path without leftover WAL, SHM or journal files. Never copy the live file with `cp`: the copy can miss
the commits in the WAL file, or catch a write in the middle.

In Docker, write the copy to a host directory that uid 65532 owns. A
one-off container opens the volume next to the running app:

```bash
sudo install -d -o 65532 -g 65532 -m 700 /srv/app-backups
docker compose run --rm -T -v /srv/app-backups:/backups api backup "/backups/app-$(date +%F-%H%M).db"
```

To make a backup each night, add these lines to the crontab of root
(`sudo crontab -e`). Here `/srv/app` is the project directory. Cron
reads `%` as a line break, so write `\%`. The second line deletes the
copies that are older than 14 days:

```
0 3 * * * cd /srv/app && docker compose run --rm -T -v /srv/app-backups:/backups api backup "/backups/app-$(date +\%F-\%H\%M).db"
30 3 * * * find /srv/app-backups -name 'app-*.db' -mtime +14 -delete
```

Copy the files to another machine too: a backup on the same disk does
not survive the loss of the server.

Stop every process using the database before restoring. Keep the current
file and all its sidecars together for recovery. On the host, use a fresh
directory and point `DATABASE_PATH` at the restored file before restarting.

```bash
mkdir -m 700 data/restore-1 &&
  install -m 600 backups/app-2026-12-05.db data/restore-1/app.db
```

For Docker, stop the app and restore into a fresh volume. Mount the new
volume at `/data` in Compose and recreate the service with the compatible
image. Verify the migration ledger and a known row before resuming writes.

```bash
docker compose stop api
docker volume create app_restore_1
docker run --rm -v app_restore_1:/data -v /srv/app-backups:/backups:ro busybox sh -ec \
  'mkdir /data/restored && cp /backups/app-2026-12-05-0300.db /data/restored/app.db && chmod 600 /data/restored/app.db && chown -R 65532:65532 /data/restored'
```

Set `DATABASE_PATH=/data/restored/app.db` in the container.

Test a restore before you depend on the backups.

## Build a feature

This walkthrough adds a `toy` feature. The full checklist is in
[`.agents/rules/core.md`](.agents/rules/core.md).

1. **Schema.** Run `just makemigration create_toys` and write the SQL.
   Use a `STRICT` table. Check the UUIDv7 format of the `TEXT` id and
   the UTC format of each `TEXT` timestamp. Use the default
   `strftime('%Y-%m-%dT%H:%M:%fZ', 'now')`. Use `TEXT` with a `CHECK`
   for each enum. Add an index on the owner plus the list order.
   Migrations are append-only: to change a table, add a new file.
2. **Copy.** Copy `internal/note/` to `internal/toy/` and rename the
   types.
3. **Rules.** Put the validation and the decisions in `service.go`. Each
   method takes `ctx`, then the owner id, then the resource id. Return the
   feature's `ValidationError` for bad input.
4. **SQL.** Write the queries in `sqlite.go` with `@name` placeholders
   and `sql.Named(...)`. The repository makes each new id with
   `uuid.NewV7()` and passes each time with `database.FormatTime`. Each
   list query has a `LIMIT`. Ownership is a `WHERE ... AND user_id =
   @user_id` condition, so a foreign row looks the same as a missing row.
   The repository translates `sql.ErrNoRows` and a unique violation
   (`*sqlite.Error` with the code `SQLITE_CONSTRAINT_UNIQUE`) into the
   sentinels of the feature.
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
and has no `repository.go` or `sqlite.go`.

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
  A transaction holds the write lock of the whole file, so every other
  writer waits. Call the model first, then write the result.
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

Background jobs run on a small queue in the same SQLite file: the table
`queue_messages` ([`migrations/0004_create_queue.sql`](migrations/0004_create_queue.sql)).
[`internal/platform/queue`](internal/platform/queue) sends, runs, and
retries the messages. The worker runs in the server process: `serve` in
[`cmd/api/main.go`](cmd/api/main.go) starts it next to the HTTP server.
There is no worker process, no broker, and no extra Go module.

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
2. **Claim.** The worker asks for due messages each second. It takes the
   due message with the oldest `run_at`. One statement moves `run_at`
   forward by a lease and counts the run, so the message is not due while
   it runs. The lease is the longest handler timeout plus 1 minute.
3. **Handle.** The worker calls the handler of the message type. The
   context of the handler ends at the timeout of its type. The messages
   run one after another, in `run_at` order.
4. **Store.** A done message is deleted. A failed message gets a new
   `run_at` after a backoff, and `last_error` keeps the error text. A
   message with no retries left becomes a dead letter: the row keeps
   `dead_at` and `last_error`.
5. **Crash.** A crash leaves the claimed row in the table. The message
   becomes due again when its lease ends.
6. **Maintain.** Each minute, the worker deletes the dead letters that
   are older than 7 days.

### Send a message

A feature sends a message in the repository method that writes its rows,
in the same transaction. The message then exists only when the rows exist:

```go
// internal/toy/sqlite.go
err := database.WithTx(ctx, r.db, func(tx *sql.Tx) error {
	// ... INSERT INTO toys ...
	_, err := queue.Send(ctx, tx, "toy.send_receipt", receipt{ToyID: id}) // ids, never secrets
	return err
})
```

`queue.Send(ctx, db, type, payload)` encodes the payload as JSON and
returns the id of the message. A message type has the form
`<feature>.<action>`, with 1 to 100 characters: `a-z`, `0-9`, `_`, and
`.`. A message has no delay: it is due at once.

### Handle a message

A feature registers its handlers and its schedules in `jobs.go`, as it
registers its routes in `http.go`. The session cleanup is the example
([`internal/auth/jobs.go`](internal/auth/jobs.go)):

```go
const deleteExpiredType = "auth.delete_expired_sessions"

func Jobs(w *queue.Worker, svc *Service) {
	w.Handle(deleteExpiredType, time.Minute, handleDeleteExpired(svc))
	w.Schedule(deleteExpiredType, time.Hour, 0) // every hour, on the hour (UTC)
}
```

`app.NewWorker` ([`internal/app/worker.go`](internal/app/worker.go)) calls
the `Jobs` function of each feature. It is the wiring point of the jobs, as
`newHandler` connects the routes. `cmd/api` runs the worker
with `w.Run(ctx)`. Tests call `w.RunDue(ctx)`: it runs one pass without a
wait.

### Retries, schedules, and shutdown

- **Retries.** A handler error runs the message again after a backoff:
  15 s, 30 s, 1 min, and so on, up to 1 hour, plus up to 25 % random
  jitter. After 10 retries (about 3 hours, so a job outlives a short
  outage of a provider), the message becomes a dead letter with the
  error text in `last_error`. `queue.Permanent(err)` makes it a dead
  letter at once, for example for a bad payload. A panic and a timeout
  count as errors.
- **A message that never finishes.** Each claim counts a run, also a run
  that a crash stopped (for example, out of memory). A message that did
  not finish in 11 runs becomes a dead letter, and its handler does not
  run again. So a message that crashes the process cannot stop the queue.
- **A type without a handler** also retries and then becomes a dead
  letter. Register a handler for each type that the code sends.
- **Schedules.** `Schedule(type, every, offset)` sends one message in
  each slot, in UTC. `every = 24h` and `offset = 3h` send it daily at
  03:00 UTC. A weekly slot starts on Monday. The payload is
  `{"slot": "<RFC 3339>"}`. The row of the type in `queue_schedules`
  keeps the last slot, and an upsert sends each slot once, also after a
  restart. The worker sends the current slot when it starts. It does not
  send the slots that it missed while the process did not run. A failed
  slot retries with the backoff (about 3 hours in total with 10
  retries), so with a short interval it can run after the next slot.
- **Shutdown.** On SIGTERM, the worker takes no new message and gives the
  running handler 10 s. Then it ends the context of the handler. The
  stopped message returns to the queue at once, and the stopped run does
  not count, so a deploy cannot make a dead letter. The compose
  `stop_grace_period` of the `api` service is 15 s for this reason.

### One process, one file

The queue is simple because the app is one process with one file. Keep
these points in mind:

- **Delivery is at least once.** A crash during a run delivers the
  message again after its lease. Write each handler so that a second run
  is safe: check the state first, use an upsert, or send the message id
  as the idempotency key to an external service. An id never comes
  back for a new message (`AUTOINCREMENT`).
- **One message at a time.** The worker runs the messages one after
  another, so a slow handler delays the rest of the queue.
- **One writer at a time.** The worker writes to the same file as the
  HTTP handlers. Keep the transactions of a handler short. A handler that
  calls a model makes the call first and then writes the result.
- **One replica.** Run one process only. SQLite is one file on one host,
  and the rate limits count in the memory of the process.
- **Payloads and logs.** Store ids in a payload, not secrets or private
  text. The worker logs the message id, the type, the retry count, and
  the error type. The log omits the message and payload. `last_error` stores the error text, so
  keep private text out of the handler errors.

### Operate the queue

`queue_messages_total` in `just metrics` counts the results. Read the
queue with the `sqlite3` CLI on the database file. The two read queries also work on a backup. The
`UPDATE` must run on the live file: open the CLI as
[The database](#the-database) shows.

```sql
-- The due messages.
SELECT count(*) FROM queue_messages
WHERE dead_at IS NULL AND run_at <= strftime('%Y-%m-%dT%H:%M:%fZ', 'now');

-- The dead letters and their errors.
SELECT id, type, runs, last_error, dead_at FROM queue_messages
WHERE dead_at IS NOT NULL ORDER BY id;

-- Run one dead letter again (here the message with the id 42).
UPDATE queue_messages
SET dead_at = NULL, runs = 0, last_error = NULL, run_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
WHERE id = 42;
```

Set alerts on these signals:

- **A message became a dead letter.** The worker logs `message failed;
  it goes to the dead letter queue` at ERROR. The maintenance deletes a
  dead letter after 7 days, so the alert must come before that.
- **The queue falls behind.** The count of due messages grows.
- **A query of the worker failed.** The worker logs `running the due
  messages` at ERROR and tries again after 5 seconds.

Know these limits before you depend on the queue:

- **A handler must return when its context ends.** Go cannot stop a
  goroutine from the outside. A handler that ignores its context blocks
  the worker until the process exits. At shutdown, the worker logs `the
  worker did not stop in time` at ERROR.
- **Latency.** An idle worker starts a message within about 1 second
  after the commit. A busy worker first runs the messages that are due
  earlier.
- **Not included:** priorities, delayed messages, unique messages,
  parallel handlers, a cancel operation, and an admin page. Add one only
  when a feature needs it.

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
 "duration_ms":0.14,"bytes":5120,"db_queries":2,"db_ms":0.08,"request_id":"FFRO…","user_id":"0199…"}
```

A query of 100 ms or more writes a `slow query` warning with its SQL
(never its arguments). In SQLite, a slow `BEGIN IMMEDIATE` or a slow write
is usually a wait for the write lock. A request of 1 s or more writes `slow request`. An error
is never silent: each failed request and job writes an ERROR record with
its id, and `log_records_total` counts it.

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

**Debug.** `just app` also writes JSON logs to `.logs/api.jsonl` and
serves `/metrics` on `localhost:6060`:

```bash
just activity      # Summarize the last 1000 requests by route.
just errors        # Show WARN and ERROR records.
just trace <id>    # all records of one request or one job message
just slow 100      # everything that took 100 ms or more
just metrics       # the counters of the app
```

**Performance budgets.** `just budget` runs the full app on a real SQLite
file with 10,000 notes and measures the p95 latency, the queries per
request, and the memory per request of the main pages, the slow queries,
the WARN and ERROR records, the heap, the binary size, and the assets.
`perf/budgets.json` sets a ceiling for each value; a value above it fails
`just ci`. The report compares each value with `perf/baseline.json`:

| Metric | Baseline | This run | Impact | Ceiling | |
|---|--:|--:|--:|--:|:-:|
| GET /notes, 10,000 notes: p95 latency | 0.09 ms | 0.10 ms | +0.01 ms (+11.1%) | 2.00 ms | ✅ |
| GET /notes, 10,000 notes: queries per request | 2 | 2 | 0 | 2 | ✅ |
| Binary size | 13.9 MiB | 13.9 MiB | 0.0 MiB | 15.0 MiB | ✅ |

The budgets show a coding agent what this project optimizes, and they
give it a test that it can run. `just budget-accept` stores the values of
the last run as the new baseline.

## Testing

```bash
just test                        # go test -race -count=1 -shuffle=on ./...
just test -run TestNotes         # extra arguments go to go test
just architecture                # Check imports without a database.
just routes                      # List the HTTP routes and their guards.
just ci                          # Run all checks, including performance budgets.
```

The tests need no Docker and no database server. The race detector is
always on, and the tests run in a random order. A failed run prints its
seed: `just test -shuffle=<seed>` runs that order again.

### A database per test

```go
db := testdb.New(t) // a fresh, migrated SQLite file in t.TempDir()
```

`testdb.New` creates a database file in the temporary directory of the
test and applies the migrations. It opens the file with `database.Open`,
so the tests get the production settings, for example the foreign keys
and the busy timeout. Each test owns its file, so it can commit freely
and run with `t.Parallel()`. There is no shared state and no rollback
trick. `testdb.NewAt(t, path)` takes the path of the file, for a test
that opens the file a second time (for example through `cmd/api`).

### What to test where

| Layer | Where | Checks |
|---|---|---|
| User flows | `internal/app/<feature>_test.go` | status codes, redirects, and HTML through the full `app.New` handler, on the htmx path and the no-JS path |
| Security invariants | `internal/app/security_test.go`, `auth_test.go` | headers, CSRF, body cap, unified 404, cookie flags, login rate limit |
| Business rules + SQL | `internal/<feature>/service_test.go` | validation, ownership, pages — against a real SQLite file |
| Model features | `internal/chat`, `internal/triage` | prompt, caps, and decisions with a stub provider, no database |
| Provider adapters | `internal/platform/llm/anthropic`, `llm/chatcompletions`, `systemone/typesafe` | request mapping, response parsing, errors without the key — against `httptest.Server` |
| Job queue | `internal/platform/queue`, `internal/app/worker_test.go` | send, retries, dead letters, crashes, schedules, maintenance, shutdown — against a real SQLite file |
| Platform | `internal/platform/*`, `cmd/api` | database settings, migrator, middleware, config, SSE, startup, backup |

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
| `ENVIRONMENT` | `production` | `development`, `staging`, or `production`. Unset means production: `DATABASE_PATH` is required, the cookie is `Secure`, and HSTS is on. The `just` recipes (also `just compose`) default to `development`. |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error`. `debug` also logs every SQL query. |
| `LOG_FORMAT` | `text` in development, else `json` | `json` or `text`. |
| `LOG_FILE` | – | Also write each record as a JSON line to this file. It starts empty at each start. `just app` uses `.logs/api.jsonl`. |
| `HOST` / `PORT` | `localhost` / `8080` | The bind address. The Docker image sets `HOST=0.0.0.0`. |
| `DATABASE_PATH` | – (development: `data/app.db`) | The path of the SQLite file. The app creates the file and its directory. The path must not contain `?`. The Docker image sets `/data/app.db`. Keep the file on a local disk. |
| `CLIENT_IP_HEADER` | – | The header in which a trusted proxy sends the client address (`X-Forwarded-For`). The rate limits use its last address. Leave it empty without a proxy. `docker-compose.yml` sets `X-Forwarded-For`, because it opens the port only on 127.0.0.1. |
| `DEBUG_ADDR` | – | A loopback `host:port` for `/metrics`, pprof, and expvar (`localhost:6060`). Never expose it. `just app` uses `localhost:6060`. |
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
just migrate                          # apply migrations (startup does this too)
just makemigration create_toys_table  # new migration file (timestamp-named)
just adduser bob@example.com "Bob"    # create an account, prints the password
just resetpassword bob@example.com    # new password for a lost one, ends all sessions
just backup backup.db                 # a consistent copy of the database, also while the app runs
just theme "#2563eb"                  # new accent color in style.css and the favicon
just vulncheck                        # govulncheck
just budget / budget-accept           # performance budgets / accept the new baseline
just errors / trace <id> / slow 250   # read the logs of the running app
just metrics                          # the metrics of the app
```

`just ci` runs lint (`just architecture`, `go vet`, `go fix -diff`, staticcheck, errcheck,
exhaustive, sloglint, deadcode, `go mod tidy -diff`, `go mod verify`,
gofmt), types, cognitive complexity (gocognit, at most 10), race tests
on SQLite files in a random order (`-shuffle=on`), the performance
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
| [`database.md`](.agents/rules/database.md) | repositories, SQL, times and ids, keyset pages, transactions, concurrency, the queue tables, backups, migrations |
| [`testing.md`](.agents/rules/testing.md) | a real database per test, what to test where, the checks |
| [`security.md`](.agents/rules/security.md) | sessions, passwords, CSRF, headers, rate limits, the production checklist |
| [`observability.md`](.agents/rules/observability.md) | the log schema, errors that are never silent, metrics, debugging, the performance budgets |

Third-party code (the SQLite driver, htmx, the Inter font, the vendored
skills) is listed in [`docs/third-party.md`](docs/third-party.md).

## Working with AI agents

[AGENTS.md](AGENTS.md) maps each task to a rule and an example. Read
the relevant files before an edit. Keep the instructions in one place.
Do not add a separate `CLAUDE.md` or `.claude/` directory.

## Before production

The template deliberately has no public registration, no reset page, and
no generic unit of work: `api adduser` and `api resetpassword` manage the
accounts. The app runs as one process on one host:

- **One process on one VPS.** Run one replica only, behind a TLS proxy:
  one container with compose, or one systemd service (see [Run with
  systemd, without Docker](#run-with-systemd-without-docker)). The
  login, chat, and triage rate limits count in the memory of the
  process.
- **The compose settings.** Without values in `.env`, compose runs the
  app as production (a Secure cookie and HSTS) and reads the client
  address from `X-Forwarded-For`. Its port is open only on 127.0.0.1,
  so only the proxy on the host can send that header. The compose file
  restarts the app after a crash or a reboot and keeps at most 30 MB of
  logs.
- **A TLS proxy.** For example, Caddy on the host gets the certificate
  and sends `X-Forwarded-For`. A proxy that does not send it needs
  `CLIENT_IP_HEADER` with its header, or all clients share one rate
  limit:

  ```
  example.com {
  	reverse_proxy 127.0.0.1:8080
  }
  ```

  A proxy must pass the `Host` header unchanged: when a browser sends no
  `Sec-Fetch-Site`, the CSRF guard compares `Host` with `Origin`.
- **A local disk.** Keep the database file on a local disk, not on a
  network share: SQLite needs working file locks.
- **Backups.** Make backups with `api backup <file>` (see [Back up and
  restore the database](#back-up-and-restore-the-database)), copy them to
  another machine, and test a restore.
- **Shutdown.** Give the process a stop grace period of at least 15 s, so
  a running job can finish. The compose file sets it.
- **Probes.** Point an uptime monitor at `/livez` (liveness, no
  database) through the proxy. `/readyz` pings the connection pool; with
  SQLite in the process, it fails only when the pool is closed.
- **Alerts.** Set the alerts from [Operate the queue](#operate-the-queue).

Before a public deployment, work through "Not Included — Add Before
Production" in [`.agents/rules/security.md`](.agents/rules/security.md):
TLS, a model budget, metrics, and backups.

### Deploy an update with Docker

On the server, in the project directory:

```bash
docker compose run --rm -T -v /srv/app-backups:/backups api backup "/backups/app-pre-deploy-$(date +%F-%H%M).db"
docker image tag <project>-api <project>-api:previous
git pull
VERSION="$(git rev-parse --short=12 HEAD)" docker compose up -d --build   # VERSION goes to the logs
docker compose logs -f api
```

- The backup runs with the old image, before the new release changes
  the schema. `docker compose images` shows the image name.
- The new process applies the migrations at startup. Each file runs in
  one transaction. A failure rolls back only that file. The process
  exits, and the restart policy starts it again in a loop. The log
  shows the error of the file.
- To go back, start the previous image:

  ```bash
  docker image tag <project>-api:previous <project>-api
  docker compose up -d --no-build
  ```

  A failure rolls back only that file. Earlier files stay committed.
  Inspect `schema_migrations` and check compatibility before starting an
  older image. Fix the pending file and retry, or restore a tested
  pre-deploy copy. Restoring loses subsequent writes.
- The build of the SQLite driver needs much memory. In a container with
  1 CPU and 1 GB, it used all the memory and took 40 s. On a small VPS,
  add swap, or build the image on another machine.

### Run with systemd, without Docker

The binary is static and holds the migrations, the templates, and the
assets. The database is one file. So a server needs only the binary, a
user, and these unit files:

```ini
# /etc/systemd/system/app.service
[Unit]
Description=app
After=network-online.target
Wants=network-online.target

[Service]
User=app
Group=app
ExecStart=/usr/local/bin/app
EnvironmentFile=/etc/app.env
Environment=DATABASE_PATH=/var/lib/app/app.db
# systemd creates /var/lib/app for the user app with the mode 0700.
StateDirectory=app
StateDirectoryMode=0700
Restart=on-failure
# The worker gives a running job 10 s, then 2 s more.
TimeoutStopSec=15s
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes

[Install]
WantedBy=multi-user.target
```

```ini
# /etc/systemd/system/app-backup.service
[Unit]
Description=app backup

[Service]
Type=oneshot
User=app
Group=app
Environment=DATABASE_PATH=/var/lib/app/app.db
# systemd reads %% as %.
ExecStart=/bin/sh -c 'exec /usr/local/bin/app backup "/var/backups/app/app-$(date +%%F-%%H%%M).db"'
ExecStartPost=/usr/bin/find /var/backups/app -name app-*.db -mtime +14 -delete
```

```ini
# /etc/systemd/system/app-backup.timer
[Unit]
Description=app backup each night

[Timer]
OnCalendar=*-*-* 03:00:00
Persistent=true

[Install]
WantedBy=timers.target
```

`/etc/app.env` holds the settings and the keys. systemd reads it as
root, so give it the mode 0600:

```bash
ENVIRONMENT=production
CLIENT_IP_HEADER=X-Forwarded-For
# HOST=localhost and PORT=8080 are the defaults: the proxy on the host
# connects to 127.0.0.1:8080.
# LLM_MODEL=anthropic/claude-opus-5-5
# ANTHROPIC_API_KEY=
```

Build the binary on your machine, and set up the server once:

```bash
just build && scp bin/api server:/tmp/app        # on your machine
sudo install -m 755 /tmp/app /usr/local/bin/app  # on the server
sudo useradd --system --no-create-home --shell /usr/sbin/nologin app
sudo install -d -o app -g app -m 700 /var/backups/app
sudo install -m 600 /dev/null /etc/app.env       # then write the settings
sudo systemctl daemon-reload
sudo systemctl enable --now app.service app-backup.timer
sudo -u app env DATABASE_PATH=/var/lib/app/app.db /usr/local/bin/app adduser bob@example.com "Bob"
journalctl -u app -f
```

To deploy an update, make a backup with the old binary, keep the old
binary, and restart:

```bash
sudo systemctl start app-backup.service
sudo cp /usr/local/bin/app /usr/local/bin/app.previous
sudo install -m 755 /tmp/app /usr/local/bin/app
sudo systemctl restart app
```

Check the applied migrations before reverting to `app.previous`. Earlier
files remain committed if a later file fails. Use a compatible binary
or restore the pre-deploy copy. systemd stops the restarts
after 5 failures in 10 s, and `systemctl status app` shows the error.

