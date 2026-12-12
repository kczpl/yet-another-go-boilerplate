# AGENTS.md

This branch holds the shared Go packages of two web service templates.
Read the relevant rules in `.agents/rules/` before you edit code.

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

## Work on the templates

- Change shared code on `main`. Keep the core free of SQL, migrations,
  drivers, command entry points and deployment files. Do not add a Go
  dependency. Keep the check tools in `tools.mod`.
- Use the feature layout in `internal/note`. Put business rules in
  services. Define repository interfaces next to the services that call
  them. Connect services and routes in `internal/app/app.go`.
- Follow [core.md](.agents/rules/core.md) for imports, features and model
  providers. Use [database.md](.agents/rules/database.md) for the shared
  storage contract. Each database branch has its own detailed SQL rules.
- Read [http.md](.agents/rules/http.md), [security.md](.agents/rules/security.md)
  and [style.md](.agents/rules/style.md) for HTTP and UI changes. Keep
  the session, CSRF, header, body size and ownership checks. Never remove
  a security test to make a change pass.
- Follow [observability.md](.agents/rules/observability.md) for logs and
  metrics. Return errors to the boundary. Never log secrets or user text.
- Follow [testing.md](.agents/rules/testing.md). Never mock the database
  or call a live model in tests. Use `go doc` to check package APIs.
- For package design read `.agents/skills/go/SKILL.md`. For larger design
  reviews read `.agents/skills/go-spec-reviewer/SKILL.md`.
- Run `just fmt` and `just ci`. Report any check that could not run.
  For UI changes check both themes in a browser on a complete application.
- For a requested update of both templates, commit the core first. Merge
  `main` into `postgres` and `sqlite`. Run `just ci` in each application
  and `just templates` after both commits. Keep database changes on their
  application branch. Never merge either application back into `main`.
- Do not add `CLAUDE.md` or a `.claude/` directory.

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
