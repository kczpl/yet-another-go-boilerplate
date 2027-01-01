# Go web service templates

Pick the database when you start a project. Each application branch has
one driver, its own migrations, and a complete server.

| Branch | Use it for | How it runs |
| --- | --- | --- |
| [postgres](https://github.com/kczpl/yet-another-go-boilerplate/tree/postgres) | A PostgreSQL service | pgx, separate worker processes, Docker for integration tests |
| [sqlite](https://github.com/kczpl/yet-another-go-boilerplate/tree/sqlite) | An application on one host | A local SQLite file, a pure Go driver, a worker in the API process |
| `main` | Development of the shared code | Go packages and tests, no executable or database |

## Starting a new project

Give an agent the repository URL, the branch, the new Go module path and
an empty destination. For example, send this request.

> Start github.com/kczpl/orders in ../orders from the postgres branch of
> https://github.com/kczpl/yet-another-go-boilerplate. Follow AGENTS.md.
> Use a new Git repository and run just ci.

Use `sqlite` for the file database. The agent can also follow these steps
in a local clone.

1. Select the application branch. Export its committed files with
   `git archive HEAD` into an empty directory. This leaves out local data,
   Git history and the checks for template maintainers.
2. In the new directory, change the module path in `go.mod`, `tools.mod`,
   Go imports and documentation. Keep the agent rules, tests and tool pins.
3. Run `git init`, `just fmt` and `just ci`. Follow **Quickstart** in the
   exported README to run the application.

## Working on the core

`internal/app/app.go` connects feature services to the HTTP routes.
Features own their types, business rules, repository interfaces, HTML
and handlers. `internal/platform` contains configuration, middleware,
structured logs, Prometheus metrics, the private debug listener and model
providers. The core uses only the standard library. Development tools
have a separate module.

Use the Go version in `.tool-versions` and install `just`. Run `just ci`
for the import checks, linters, type checks, complexity limit, build,
shuffled race tests and vulnerability scan. The tests use no database
or model keys. The scanner needs access to its advisory database.

## Maintaining the branches

CI runs on pull requests and pushes to the three branches. The separate
Template exports workflow runs weekly or on demand after the branches
are in sync. It needs Git, Perl, Go, just and Docker with Compose. Each
export gets a new module path and runs static checks, the build and race
tests. The exported CI workflow has no dependency on the template.
The default Dependabot file also schedules Go module updates on both
application branches. Exported applications track their own default branch.

1. Change shared code on `main`. Run `just ci` and commit the change.
2. In each application checkout, run `git merge main`. Add any storage
   changes and integration tests there. Run `just ci` on each branch.
   This also builds the binary and checks the performance budgets.
3. Run `just templates` after both commits. It checks ancestry, compares
   the shared files with `main`, and compares the common integration
   tests between the two applications. It reads local branches first
   and falls back to fetched branches under `origin`.

Use `just core-check` on an application branch to compare the working tree
with `main`. On `main`, use `just core-check postgres` or
`just core-check sqlite`. The [check script](maintenance/check.sh)
defines the shared paths. Run these checks in the template repository.
An exported application needs only its own branch files.

Merge in one direction, from `main` into each application. Keep drivers,
the database configuration, migrations, queues, command entry points,
deployment files and integration tests on the application branches.
