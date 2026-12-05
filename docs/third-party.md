The application vendors htmx 2.0.11 without changes.

- Source: https://github.com/bigskysoftware/htmx/tree/v2.0.11
- File: `internal/platform/web/static/htmx.min.js`
- License: [Zero-Clause BSD](https://github.com/bigskysoftware/htmx/blob/v2.0.11/LICENSE)
- SHA-256: `d6fdc75f204e6bdefa99b69bf1e6d4ac69b8a364f77929f45c13476b4000f717`

To update htmx, copy the distribution file from a release tag, record its
version and checksum here, and verify forms and CSP in a browser.

The application embeds the Inter font 4.001 in two weights.

- Source: https://github.com/rsms/inter (the variable font `Inter.ttf`)
- Files: `internal/platform/web/static/fonts/inter-regular.woff2` (400)
  and `inter-medium.woff2` (500)
- License: SIL Open Font License 1.1. A copy is in
  `docs/third-party/inter/LICENSE`.
- Changes: fontTools made a static font for each weight, kept only the
  Latin letters (also the Polish letters), and wrote WOFF2. The font names
  stay the same. The Android template has the same two fonts as TTF.

The agent skills under `.agents/skills/` come from spf13/go-skills. Their
source and update instructions are in `.agents/skills/README.md`. They are
development guidance and do not enter the application binary.

## Go modules

The application has one direct Go module:

- `modernc.org/sqlite` v1.62.0 (the SQLite driver for `database/sql`,
  BSD-3-Clause). It contains SQLite 3.54 (public domain), translated
  from C to Go, so the build needs no C compiler (`CGO_ENABLED=0`).

The code that talks to a network service adds no module:

- `internal/platform/llm/anthropic` (Anthropic and Bedrock),
  `internal/platform/llm/chatcompletions` (Mistral, xAI, local servers),
  and `internal/platform/systemone/typesafe` use `net/http`. They use no
  SDK of a vendor.
- Bedrock uses the Anthropic adapter with a Bedrock API key and the
  `/anthropic` path of the Bedrock endpoint. It does not use the AWS SDK.
- The job queue (`internal/platform/queue`) is a table in the same
  SQLite file. It adds no Go module.
- The ids are UUIDv7 from the standard library package `uuid`.

The driver adds 9 indirect modules: `modernc.org/libc`,
`modernc.org/mathutil`, `modernc.org/memory`, `golang.org/x/sys`,
`github.com/dustin/go-humanize`, `github.com/google/uuid`,
`github.com/mattn/go-isatty`, `github.com/ncruces/go-strftime`, and
`github.com/remyoudompheng/bigfft`. `govulncheck` in `just ci` checks
all of them.

To update the driver, pick a release that is at least two weeks old, run
`go get modernc.org/sqlite@<version>` and `go mod tidy`, update the
version here, and run `just ci`.

An earlier version used `github.com/anthropics/anthropic-sdk-go`. The SDK
added 16 indirect modules, for example OpenTelemetry and
`invopop/jsonschema`, so the adapter now calls the Messages API with
`net/http`. Do not add an SDK of a vendor without a discussion first (see
`.agents/rules/core.md`, "Add a Provider").
