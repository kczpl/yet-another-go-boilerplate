---
paths:
  - "**/*.go"
---

# Go core rules

## New feature checklist

1. Choose one package for one feature. Keep its types, errors, service,
   handlers, templates and tests together. Add only the files it needs.
   Split large files by operation under the same prefix, e.g. `http_share.go`.
2. Start from the closest example. Use `internal/note` for stored data,
   `internal/user` for account commands, `internal/triage` for a stateless
   decision and `internal/chat` for a stream. See [models](models.md) and
   [jobs](jobs.md) for providers and background work.
3. Build the service and register its routes in `internal/app/app.go`.
   Use `just routes` to inspect the method, pattern, package and guards.
   Add a test of the public behavior. Verify both error and success paths.
4. For persistence, define the smallest interface the service consumes in
   `repository.go`. Implement it in `postgres*.go` and `sqlite*.go` on the
   respective branches. Connect it in `internal/app/database.go` and test
   the same contract on both. See [database](database.md).

## Boundaries

- Handlers own HTTP, parsing, status codes and presentation. Services
  own validation and business decisions. Repositories own queries,
  ownership filters and transactions. One atomic change is one operation
  for the caller. Translate driver errors in the adapter.
- Features may import `auth` for identity and sessions. For other features,
  define a small interface at the consumer and connect it in `internal/app`.
  Platform packages never import features. Use constructors and explicit
  arguments. Avoid global state, generic base services and extra layers.
- Keep HTTP imports in `http*.go`. The auth middleware and session cookie
  code are the exceptions. Keep configuration out of features. Pass only
  the settings each feature uses. `config.Load` reads through `getenv`.
  Keep common settings in `internal/platform/config/settings.go` and
  database settings in each application's `config.go`. Default to production.
- In the applications, `cmd/api` owns startup and shutdown. Keep `main`
  small. Inject the environment and output into `run`. Check the command
  and arguments in `parseCommand` before any database work. Reject an
  unknown command. Keep the same handler for tests and production.
- Pass `context.Context` first to blocking calls. Propagate cancellation
  and set deadlines for external work. A goroutine needs an owner, a way
  to stop and a way to report its result. Wait for it on shutdown.
- Wrap errors with context and `%w`. Use `errors.Is` or `errors.AsType`.
  Handle expected results locally. Log unexpected failures once at the
  boundary. Check output errors when loss matters, including CLI passwords.
- Prefer the standard library. Remove unreachable code. Extract a helper
  when several callers share the same contract. Keep different business
  decisions local even when their code looks similar.

## Development checks

Prefer a type or an API that prevents a mistake. Use `just architecture`
for imports and [tests](testing.md) for behavior. Use logs and metrics
for runtime effects. Document the reason and any remaining review steps.

- `just architecture` checks every Go file, including tests and build
  tags. Add allowed and forbidden cases in `TestArchitectureRules` for
  each new boundary. Fix a violation at the reported import.
- `just lint` runs the import checks, Go analyzers, module checks and
  gofmt. Fix the cause of each finding. Keep exclusions narrow and
  document them. Use `go fix ./...` for Go modernizers.
- `just types` compiles packages and tests without a database.
  `just complexity` limits cognitive complexity to 10 outside test files.
- Keep the Go version in `go.mod`, `tools.mod`, `.tool-versions` and
  application images in sync. Update tools with
  `go get -tool -modfile=tools.mod <package>@<version>`. Do not run
  `go mod tidy` on `tools.mod`.
