# AGENTS.md

A minimal, feature-based Go web service template: stdlib `net/http`,
SQLite through `database/sql` and the pure Go driver `modernc.org/sqlite`,
server-rendered HTML with vendored htmx, embedded SQL migrations,
background jobs on a small queue table in the same SQLite file,
`log/slog` with one log schema, Prometheus metrics on the standard
library, performance budgets, and tests against a real database. One process runs the HTTP
server and the worker on one host. There are no frameworks, no ORM, and
no DI container: `internal/app` wires everything explicitly.

## Starting a new project

Use the branch from the request. Choose `postgres` for PostgreSQL or
`sqlite` for SQLite. The `main` branch contains the shared packages only.

1. Clone the selected application branch in a temporary directory, or
   use a local checkout of that branch. Verify the branch before export.
2. Export `git archive HEAD` into a new empty directory. Never copy a
   working directory, its Git history, local secrets or database files.
3. Change the module name in `go.mod` and `tools.mod`, all Go imports
   and references in the docs. Keep the agent rules, tests and tool pins.
4. Initialize a new Git repository in the destination. Run `just fmt`
   and `just ci` there. Follow the application README for startup.

If this checkout has a `maintenance/` directory, change shared code on
`main`. Merge it into the application branches on request. Check each
application with `just ci` and the three branches with `just templates`.
These branch checks apply only to the template repository.

This file is for coding agents. `README.md` explains the same project to
people. The rules in `.agents/rules/` are the single source of truth; when
this file and a rule differ, the rule is correct.

## Hard Rules

Never break these rules. The rule file in brackets gives the reason and
the details.

- Do not add a dependency. The only direct dependency is the SQLite
  driver `modernc.org/sqlite`. A model
  provider calls its API with `net/http`; never add the SDK of a
  provider. The job queue is a table in the SQLite file; do not add a
  queue module. [core.md]
- Features never import each other. `internal/platform` never imports a
  feature. Only `internal/app` wires features: `app.go` the routes,
  `worker.go` the jobs. [core.md]
- Handlers parse, call the service, and render. Business rules live in
  `service.go`. SQL lives only in `sqlite*.go`. A service never opens a
  transaction. [core.md, database.md]
- Never edit or rename an applied migration. Create a new file with
  `just makemigration <name>`. [database.md]
- Browser routes use only GET and POST. Never change state in a GET
  handler. [http.md]
- Wrap every authenticated route as
  `auth.RequireIdentity(web.E(logger, h))`. Read the user only from
  `auth.IdentityFromContext`. Enforce ownership in SQL. [security.md]
- Do not weaken the middleware chain, the security headers, the CSP, the
  CSRF guard, the body cap, or the cookie flags. Never delete a security
  test to make a change pass. [security.md]
- No inline `<script>`, no inline `style=`, no CDN tag. Never use
  `template.HTML` with user data; model output is user data. [security.md]
- The look comes from `style.md`; the Android template has the same
  values. A template uses the classes of `static/style.css` and never sets
  a color, a font, or a size. Change the accent only with `just theme`.
  [style.md]
- Only `config.Load` reads the environment. [core.md]
- A job handler returns when its ctx ends, and a second run of the job is
  safe. Send a message only with `queue.Send`, in the transaction of the
  write. Never put a secret or private text in a payload.
  [core.md, database.md]
- Never pass a `time.Time` to a query: pass `database.FormatTime(t)` and
  read with `database.ScanTime(&t)`. Never copy the live database file:
  use `api backup`. [database.md]
- Never log a key, a password, a token, a prompt, a state, or an answer.
  [security.md]
- An error is never silent: return it to a boundary that logs it. Log
  with the keys of the log schema and each duration as `*_ms` with
  `logging.Millis`. [observability.md]
- Keep each value of `perf/budgets.json` below its ceiling. Raise a
  ceiling only on purpose, in the same commit, with the reason.
  [observability.md]
- Tests never call a live model and never mock the database. [testing.md]
- Do not add a `CLAUDE.md` or a `.claude/` directory. Claude Code then
  reads `CLAUDE.md` instead of this file.
- Write every comment in Simplified Technical English (see Comments).

## Find the Rule for a Task

| Task | Read | Start from |
|---|---|---|
| Add a feature | core.md "New Feature Checklist" | copy `internal/note/` |
| Add a feature that calls a model | core.md "Model Providers" | copy `internal/chat/` (LLM) or `internal/triage/` (System One) |
| Add a model provider | core.md "Add a Provider" | `internal/platform/llm/anthropic/`, `internal/platform/systemone/typesafe/` |
| Add an API with the Chat Completions shape | core.md "Add a Provider" | one `chatcompletions.New` in `newLLM` (`internal/app/models.go`) |
| Add a background or a scheduled job | core.md "Background Jobs" | `internal/auth/jobs.go`, `internal/app/worker.go` |
| Add or change a route, a handler, a template | http.md | `internal/note/http.go` |
| Change the look: colors, accent, font, shapes, a component | style.md | `internal/platform/web/static/style.css`, `just theme "#2563eb"` |
| Stream a response (SSE) | http.md "Streaming (SSE)" | `internal/chat/http.go`, `internal/platform/web/sse.go` |
| Change the schema | database.md "Migrations" | `just makemigration <name>` |
| Write a list query | database.md "Queries at Scale" | `note.Service.List`, `note.Repo.ListByUser` |
| Call another feature's logic | core.md "Dependency Direction" | a consumer-side interface, wired in `newHandler` |
| Add a config variable | core.md "Dependency Injection" | `internal/platform/config/settings.go` |
| Add a rate limit | security.md "Rate Limits" | `internal/app/app.go` |
| Write or fix tests | testing.md | `internal/app/client_test.go`, `internal/note/service_test.go` |
| Touch sessions, passwords, headers, CSRF | security.md | `internal/auth/`, `internal/user/password.go` |
| Debug an error or a slow request | observability.md "Debug a Problem" | `just activity`, `just errors`, `just trace <id>`, `just slow`, `just metrics` |
| Add a log record or a metric | observability.md | `internal/platform/logging/`, `internal/platform/metrics/` |
| A budget fails, or a feature adds a hot page | observability.md "Performance Budgets" | `perf/budgets.json`, `internal/app/budget_test.go` |
| Design a new package or an exported API | `.agents/skills/go/SKILL.md` | the local rules win where they differ |
| Review a design before a larger change | `.agents/skills/go-spec-reviewer/SKILL.md` | a new feature, provider, or cross-feature interface |

## Rules & Skills

The `@` lines below import all seven rules, so Claude Code loads them
together with this file. An agent that does not expand `@` imports must
read the relevant rule before it edits code. The `paths:` frontmatter of a
rule lists the files that the rule covers.

- @.agents/rules/core.md — package layout, dependencies, services, model providers, errors, logging
- @.agents/rules/http.md — middleware chain, handlers, htmx fragments and redirects, SSE, templates, auth
- @.agents/rules/style.md — the look of the pages: colors, accent, theme, type, shapes, spacing, the CSS classes, htmx and the look
- @.agents/rules/database.md — repositories, SQL, keyset pages, transactions, timeouts, migrations
- @.agents/rules/testing.md — a real database per test, the test helpers, what to test where, the checks
- @.agents/rules/security.md — sessions, passwords, input, headers, rate limits, the production checklist
- @.agents/rules/observability.md — the log schema, errors that are never silent, metrics, debugging, the performance budgets

Agents do not discover the skills in `.agents/skills/` automatically. Read
a skill file when the table above points to it.

## Verify Before You Finish

A task is done only when all these checks pass:

1. `gofmt -l -w .`
2. `just lint` — `just architecture`, `go vet`, `go fix -diff`, staticcheck, errcheck,
   exhaustive, sloglint, deadcode, `go mod tidy -diff`, `go mod verify`,
   and the gofmt check. Run `go fix ./...` to apply the modernizers.
   core.md "Development Checks" tells how to fix each finding.
3. `just types` — compiles the code and the tests without running them.
4. `just complexity` — cognitive complexity must be 10 or less.
5. `just test` — each test gets its own SQLite file, so the tests need
   no Docker. The tests run in a random order;
   `just test -shuffle=<seed>` repeats a failed order.
6. `just budget` — the performance budgets. Each value must stay below
   its ceiling in `perf/budgets.json`. Put the report in the pull request
   when a value changes.

`just ci` also builds the production binary and runs govulncheck. When a template, `style.css`, or an
htmx flow changes, also check the page in a browser, in the light and the
dark theme: httptest cannot see a CSP
violation or a broken swap. When a check cannot run (for example, a tool
is not available), report that. Never report a check that did not run as
passed.

## Comments

Write all comments in ASD-STE100 Simplified Technical English (STE). STE is
a controlled natural language that is designed to simplify and clarify
technical documentation. Apply the core STE rules:

- Write one instruction or one idea per sentence.
- Use the active voice. Use the passive voice only when the actor is
  unknown or irrelevant.
- Use simple verb forms only: imperative, simple present, simple past,
  simple future.
- Do not use gerunds as nouns. Keep noun clusters to 3 words or fewer.
- Use plain, common words. Use one consistent term per concept.
- Write full sentences with a subject, a verb, and articles.

This rule applies to Go comments, SQL comments, template comments, and
shell comments. Go doc comments still start with the symbol name
(`// New builds ...`).

## Architecture

Request flow: `internal/app` (middleware + mux) → `internal/<feature>/http.go`
→ `service.go` → `repository.go` ← `sqlite.go`

Job flow: `cmd/api` (`serve`) → `app.NewWorker` → `internal/<feature>/jobs.go`
→ `service.go` → `repository.go` ← `sqlite.go`

Job life cycle: one row in `queue_messages`. Only `internal/platform/queue`
reads and writes `queue_messages` and `queue_schedules`.

- `queue.Send` (in the transaction of the write) or a schedule slot adds
  a row. A feature needs no migration for its jobs.
- The worker runs in the server process. Each second it sends the due
  schedule slots and claims the due messages one at a time, in `run_at`
  order. A claim is one statement: it moves `run_at` to the end of a
  lease (the longest handler timeout + 1 minute) and counts the run.
- Done: the row is deleted. Failure: a retry after a backoff (15 s,
  doubled, up to 1 h, plus jitter). After 10 retries (about 3 h), or for
  `queue.Permanent`, the row becomes a dead letter (`dead_at`,
  `last_error`).
- A crash leaves the claimed row; it is due again when the lease ends.
  After 11 runs that did not finish, the worker makes it a dead letter
  without a handler run.
- SIGTERM gives a running handler 10 s. A stopped message returns to the
  queue at once, without the cost of a retry.
- The maintenance (each minute) deletes dead letters after 7 days.
- A handler that ignores ctx blocks the worker until the process exits.
  A type without a handler retries and then becomes a dead letter.
- The rules: core.md "Background Jobs" and database.md "Background Jobs".
  Monitoring queries: README "Operate the queue".

```
cmd/api/          main, run(), serve() (HTTP server + worker), subcommands
                  (migrate, adduser, backup), debug listener (/metrics,
                  pprof, expvar)
migrations/       embedded SQL, append-only
perf/             budgets.json (ceilings), baseline.json (accepted values)
internal/
  platform/       shared infrastructure; imports no feature
    config/       Config, Load(getenv), Validate
    debug/        private listener for metrics, pprof and expvar
    database/     Open (SQLite settings), WithTx, the time text, Backup,
                  migrator
    logging/      slog, the log schema, context-carried attributes, work stats
    metrics/      counters, gauges, histograms; the Prometheus text format
    queue/        jobs on a SQLite table: Send, Worker (Handle, Schedule,
                  Run, RunDue), retries, dead letters
    llm/          text models: Provider, Router, Fake; anthropic/ (Claude,
                  Bedrock), chatcompletions/ (Mistral, xAI, local servers);
                  both on net/http
    systemone/    System One models: Provider, Router, Fake; typesafe/
    web/          templates, errors, middleware, rate limiter, SSE, assets
                  (style.css, the Inter fonts, htmx)
  app/            the only wiring point: newHandler (routes), NewWorker (jobs);
                  models.go: model providers
  auth/           sessions; knows users only as ids; jobs.go: hourly cleanup
  user/           login + the /me dashboard
  note/           list with keyset pages — copy it for a new feature
  chat/           LLM example: streams the answer over SSE (no storage)
  triage/         System One example: routes a message (no storage)
  testdb/         a private, migrated SQLite file per test
```

## Commands

```bash
just compose         # the app in Docker; the SQLite file is in the app_data volume
just app             # the app (server + worker) on the host; data/app.db
just test            # go test -race -shuffle=on ./... (no Docker)
just test -run TestNotes   # extra arguments go to go test
just budget          # performance budgets; prints the report table
just budget-accept   # accept the last budget run as the new baseline
just ci              # lint + types + complexity + build + test + budget + vulncheck
just activity        # Summarize the last 1000 requests by route.
just errors          # WARN and ERROR records of the running app
just trace <id>      # all records of one request_id or message_id
just slow 250        # records that took 250 ms or more
just metrics         # the metrics of the app (server and worker)
just architecture    # Check the imports without a database.
just fmt / lint / types / complexity / build / migrate
just makemigration create_toys_table
just theme "#2563eb"                 # new accent color
just adduser bob@example.com "Bob"   # prints a generated password once
just backup backups/app-$(date +%F).db  # a consistent copy while the app runs
go doc database/sql.DB.QueryRowContext       # the API of a symbol
go doc -src modernc.org/sqlite.Error.Code    # its source
```

Read the API of a package with `go doc` before you call it. Do not guess
a signature from memory: the module cache holds the exact version that
`go.mod` pins.

The app runs at `http://localhost:8080`. Create an account with
`just adduser`, then log in. Without model keys in `.env`, the chat and
triage cards on `/me` use the fake models.
