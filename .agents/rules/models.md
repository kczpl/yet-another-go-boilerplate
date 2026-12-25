---
paths:
  - "internal/platform/llm/**"
  - "internal/platform/systemone/**"
  - "internal/app/models*.go"
  - "internal/app/observe*.go"
  - "internal/chat/**"
  - "internal/triage/**"
---

# Model Providers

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

## LLM

- `internal/platform/llm` has `Provider` (one `Stream(ctx, req, onText)`
  method), `Generate`, `Router`, and `Fake`.
- A feature owns its prompt and its cost caps: the system prompt, the
  input length, and `MaxTokens` live in its `service.go` (see
  `internal/chat`). `llm.Fake` rejects a request without `MaxTokens`, so
  a feature that forgets the cap fails its tests. The chat cap is 4096
  tokens. On a model with thinking, the thinking tokens count toward the
  cap too.

## System One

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

## Call a Model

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

## Add a Provider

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
