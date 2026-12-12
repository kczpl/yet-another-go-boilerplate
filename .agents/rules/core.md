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
suggests it. Keep the shared code on the standard library.

## New Feature Checklist

1. Copy the shape of `internal/note`. Keep types, services, HTTP handlers,
   templates and the consumer's repository interface in the feature.
2. Pass repositories to `newHandler` in `internal/app/app.go`. Register
   the service and its routes there. Keep guards in the feature's Routes.
3. Add database-free tests here. Implement the repository, register it
   in `internal/app/database.go`, and test it on both application branches.
   Keep the adapter, queue, SQL, migrations and test databases there.
4. Run `just ci` and follow the branch workflow in the README.

## Dependency Direction

- Features never import one another. A feature can use the auth guard
  and identity. Use a consumer interface for other cross-feature calls.
- Platform packages never import features. Only `internal/app` connects
  features and selects providers. Use explicit constructors. Do not use
  global application state, a DI framework, an ORM or an SDK.
- Handlers parse a request, call a service and render a response. Services
  own the business rules. Keep SQL and transactions out of services.
- Only `config.Load` reads environment variables through its argument.
  Keep common settings and validation in `internal/platform/config/settings.go`.
  Each application adds its database settings in `config.go`. Default to
  production. Keep the debug listener on a loopback address.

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
  a job: the job queue retries it with a backoff.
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
3. Add the key to the shared settings. On each application branch
   update the example environment and the deployment configuration.
4. Register the provider in `newLLM` or `newSystemOne` only when its key
   or endpoint is set. Name the key in the startup error.
5. Test the request mapping, the response parsing, and the error path
   against an `httptest.Server`. Tests never call a live model.

Do not add the SDK of a provider. An SDK adds many indirect modules, and
an adapter on `net/http` has about 200 lines. When an API cannot work
without an SDK (for example, a signature scheme of a cloud), ask first.
Then keep the SDK import inside the provider package, and record the
dependency in `docs/third-party.md`.

## Errors and logs

Return errors to the caller. Wrap them with context and `%w`. Map an
expected business error at the HTTP boundary. Use `web.E` and the shared
log schema. See observability.md and security.md.

## Use Current Go

- Keep the Go version in `go.mod`, `tools.mod` and `.tool-versions` in sync.
  Update the application modules and container images on both branches.
- Use: `any`, `for i := range n`, `min`/`max`, `cmp.Or` for defaults,
  `slices`/`maps`, `math/rand/v2`, `errors.Join`, `crypto/pbkdf2`,
  `http.CrossOriginProtection`, `http.MaxBytesHandler`.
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
  runs it first. It reads Go imports, including tests and files with
  build tags. Keep database imports out of the core.
  A failure gives the file, line, and import. Fix the dependency there.
  Add a case to `TestArchitectureRules` for a new rule.

- `just types` compiles all packages and tests with the Go compiler. Go does
  not need a separate type checker. The recipe does not run tests or use a DB.
- `just complexity` uses pinned gocognit with `-exact-recursion`. Cognitive complexity must be <= 10
  in the shared code. Test functions
  are excluded because sequential assertions do not model application flow.
  Keep tests readable; do not split them merely to lower a score.
- `just lint` runs these analyzers next to `go vet` and staticcheck. Fix
  the code. Do not weaken a check to make it pass:
  - errcheck finds an error that the code does not use. Handle or
    return the error. `errcheck-exclude.txt` lists the calls that may
    drop their error (a write to stdout or a response, a deferred
    `Close`). Add a call there only with a reason. errcheck also accepts
    `_ = f()`. Use a blank only if a later call returns the
    error or the error has no use.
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
- `just ci` runs lint, types, complexity, build, race tests and
  govulncheck. Both application branches also check performance budgets.
  Use `go get -tool -modfile=tools.mod <package>@<version>` to update a
  tool. Keep tools out of the application module.
