---
paths:
  - "**/*_test.go"
  - "justfile"
  - "branch.just"
---

# Testing rules

- Use standard Go tests and t.Parallel when tests share no mutable state.
  Use t.Context for work that must stop with the test. Avoid sleeps.
- Run the shared HTTP handler with httptest. Exercise anonymous routes
  without repositories. For invalid input verify that validation stops
  the request before a database call.
- Use the fake model providers or an httptest server. Never call a live
  model. Test redaction, cancellation, error paths and stream limits.
- On the application branches use a private migrated database per test.
  Never mock the database. Test the same user flows in each application.
  Keep adapter-specific SQL and constraint tests on their own branch.
- Run `just fmt` and `just ci`. Reproduce a failed shuffle with
  `just test -shuffle=<seed>`. For HTML, CSS and htmx changes also test
  the running application in a browser in both themes.
- After a shared change run the checks on both applications, including
  the performance budgets. Keep all security and architecture checks.
