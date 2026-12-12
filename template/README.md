# Maintain both templates

Keep two branches in one clone. `main` uses PostgreSQL. `sqlite` uses
SQLite on one host. Each branch builds and runs on its own. A project
created with `just new` has no link to this repository.

## Start a project

Run one command from either template. The destination must be new.

```bash
just new main example.org/orders ../orders
just new sqlite example.org/notebook ../notebook
```

The generator reads a commit, so local edits stay in the template. It uses
the local branch if it contains the fetched remote history. If the branch
has no local copy, it uses `origin/main` or `origin/sqlite`. Use a normal
clone with both branches and run `git fetch origin` to refresh these refs.

The new repository starts on `main` with no commits or remotes. The
generator sets both module files and all Go imports. It omits the template
tools, local logs, databases and secrets. Follow the new README to run the
app. Review the first commit in the new repository.

## Change the shared code

The canonical list is the `core` array in [core.sh](core.sh). It includes
the Go features, HTTP and service tests, page templates, assets, model
providers, logging, metrics, route and worker assembly, performance tests
and common development commands. New features belong to both templates.

1. Make a focused commit on `main`. A fix can start on `sqlite` too.
2. In a clean checkout of the other branch, run `just core-pick <sha>`.
   Use a single commit with one parent. This stages only the shared patch.
   Git refuses a conflicting patch. Review it with `git diff --cached`.
3. Implement any matching schema, repository, configuration or job changes
   for that branch. Keep its own migrations and tests. Run `just ci` in
   each checkout. Commit the second change.
4. Run `just templates` after both local branches include the commits.
   This compares each branch with the checkout and builds a new project
   from each. The check requires Git, Bash, Go, just, tar and sed.
   It needs no database server.

`just core-check <ref>` compares against any commit, including a feature
branch during review. It reports added, removed, modified and untracked
shared paths. A normal app build or `just ci` never needs the other branch.

## Keep the database boundary small

| Shared files | Branch files |
|---|---|
| Feature types, service, repository interface, HTTP and HTML | `postgres*.go` or `sqlite*.go`, including SQL fixtures |
| Service and request tests, budgets and import rules | Test database, schema and queue tests, budget limits |
| App assembly and model providers | Process startup, configuration, database and queue packages, job registration |
| `justfile` and tool versions | `database.just`, migrations, driver modules, deployment and runbooks |

`database.DB` names the concrete pool on each branch. The database driver
never enters a service. Add a corresponding repository and migration on
each branch that needs storage. Run `just makemigration` separately in
each checkout. Never merge all of one database branch into the other.
