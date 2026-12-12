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

The core uses only the Go standard library. The check tools use tools.mod.
