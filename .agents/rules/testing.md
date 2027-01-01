---
paths:
  - "**/*_test.go"
  - "justfile"
  - "branch.just"
---

# Testing rules

Test the behavior at the smallest level that can expose a failure. Add a
regression test with each fix. Use the same public contract on both
application branches. Keep setup local and failures easy to diagnose.

| Behavior | Test boundary |
|---|---|
| Validation, decisions and limits | Table tests in the feature. Use an unset dependency when the call must stop before any I/O. |
| Provider protocol and cancellation | Fake providers or `httptest.Server`. Never call a live model. Check redaction and stream limits. |
| Routes, middleware and error pages | `httptest` with `newHandler` in `internal/app`. Leave repositories unset for anonymous paths. |
| Ownership, constraints and transactions | The real adapter with a private migrated database from `testdb.New(t)`. Never mock the database. |
| Authenticated workflows and commands | `app.New` and the real services in `internal/app` on each application branch. |
| Logs and metrics | Inspect structured fields, counts and labels. Test failures and the absence of private data. |

- `TestProtectedRoutesWithoutSession` discovers literal routes and checks
  redirects, headers and status for browser and htmx requests. Give a
  reason for each public exception. Add samples for new path parameters.
  Cover plain forms, htmx swaps, invalid input and foreign IDs. Validation
  must prevent the write. A form may need a read to render its page.
- Check transactions with a real failure after the first write. Verify
  all prior data remains intact. Test constraints with direct invalid
  writes. Keep adapter-specific setup in the driver test file.
- Use standard Go tests and `t.Parallel` for independent cases.
  Use `t.Context` and `t.Cleanup`. Prefer synchronization or
  `testing/synctest` to delays. Use `t.Setenv` only in serial tests.
- Run `just fmt` and `just ci`. Reproduce a race suite shuffle with
  `just test -shuffle=<seed>`. Retain all security checks. Applications
  also run [performance budgets](observability.md). For UI changes test
  the complete application in both themes with and without JavaScript.
