# AGENTS.md

Read the rules for the task before you edit. The local rules take
precedence over the vendored Go skills. Use `go doc` to check APIs.

| Task | Rules | Start here |
|---|---|---|
| Package design or a new feature | [core](.agents/rules/core.md) | `internal/note` and `internal/app/app.go` |
| Routes, forms or streams | [HTTP](.agents/rules/http.md) and [security](.agents/rules/security.md) | `just routes` and the feature's `http.go` |
| Templates and CSS | [style](.agents/rules/style.md) and [security](.agents/rules/security.md) | `internal/platform/web` |
| Storage and migrations | [database](.agents/rules/database.md) | The feature's `repository.go` and its adapter |
| Model providers | [models](.agents/rules/models.md) | `internal/app/models.go` |
| Jobs and schedules | [jobs](.agents/rules/jobs.md) and [database](.agents/rules/database.md) | `internal/auth/jobs.go` on an application branch |
| Logs, metrics or performance | [observability](.agents/rules/observability.md) | `internal/app/observe.go` |
| Tests and checks | [testing](.agents/rules/testing.md) | The nearest test for the same behavior |

- Read [.agents/skills/go/SKILL.md](.agents/skills/go/SKILL.md) for package
  design and [go-spec-reviewer](.agents/skills/go-spec-reviewer/SKILL.md)
  for a larger design review.
- Keep one responsibility per package. Use explicit dependencies. Put
  business rules in services and transactions in repository adapters.
- Preserve session and ownership checks, CSRF, headers, body limits and
  security tests. Never log secrets or user text. Return errors to the
  boundary that handles them.
- Use real test databases and fake models. Run `just fmt` and `just ci`.
  Report any check that could not run. For UI changes check both themes
  in a browser on a complete application.
- Do not add a Go dependency. Pin check tools in `tools.mod`. Do not add
  `CLAUDE.md` or a `.claude/` directory.

## Template repository

When `maintenance/` exists, change shared code and rules on `main`.
Keep SQL, drivers, migrations, command entry points and deployment files
on the application branches. For an update of both templates, commit
`main` first. Merge it into `postgres` and `sqlite`. Run `just ci` in
each application and `just templates` after both commits. Never merge
an application back into `main`.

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

## Comments

Keep Go package and API docs, tool directives, contracts, invariants
and reasons for surprising choices. Explain risks such as data loss,
privacy or a race. Prefer a clear name or a test for obvious behavior.
Remove stale or redundant prose when you change the code. No quota.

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
