---
paths:
  - "internal/**/postgres*.go"
  - "internal/**/repository*.go"
  - "internal/platform/database/**/*.go"
  - "migrations/*"
---

# Database Rules

## Repositories

- Per feature: the `Repository` interface lives in `repository.go` next to
  its consumer (`Service`); the pgx implementation `Repo` lives in
  `postgres.go` with `var _ Repository = (*Repo)(nil)`.
- Repos hold a `*pgxpool.Pool` and translate driver errors at this boundary:
  `pgx.ErrNoRows` → the feature's `ErrNotFound`-style sentinel, PgError
  `23505` → the conflict sentinel (`user.ErrEmailTaken`). Nothing above
  `postgres.go` imports pgx error types.
- Document error behavior on the interface methods
  (`// Get returns ... or ErrNoSession.`).
- Methods take `ctx` first, then the owner id, then the resource id:
  `Delete(ctx, userID, id string)`. Services use the same order (see
  core.md).

## SQL Conventions

- Plain SQL written out per query — no query builders, no ORM.
- Named placeholders via `pgx.NamedArgs` (`@user_id`), never positional `$1`
  in feature repos (small fixed queries in `platform` and `testdb` may use
  `$1`).
- Collect rows with `pgx.CollectRows` / `pgx.CollectExactlyOneRow` +
  `pgx.RowToStructByName[T]`; struct fields carry `db:` tags. Keep a
  `<name>Columns` const so every query selects the same columns.
- The `Query → Collect` pattern ignores the Query error on purpose
  (`rows, _ :=`) — Collect surfaces it.
- Writes use `RETURNING` when the caller needs the fresh row. Deletes and
  session inserts may return only an error. Every `UPDATE` sets
  `updated_at = now()`.
- Enforce ownership in SQL (`WHERE id = @id AND user_id = @user_id`), not in
  Go — zero rows affected means the feature's not-found sentinel.

## Queries at Scale

- **Every feature list query has a `LIMIT`.** Migration and test database
  catalogs are finite infrastructure metadata and are exempt. An unbounded
  list works in the demo and becomes an incident at scale.
- Paginate by keyset, never by `OFFSET`. OFFSET reads and discards every
  skipped row, and a concurrent insert moves rows between pages. The notes
  list is the canonical example:

  ```sql
  WHERE user_id = @user_id
    AND (created_at, id) < (@after_created_at, @after_id)
  ORDER BY created_at DESC, id DESC
  LIMIT @limit
  ```

  - The feature type `note.Cursor` holds the sort key of the last row
    (`created_at`, `id`). The zero Cursor means the first page.
  - `note.Service.List` asks for `pageSize + 1` rows. The extra row only
    tells it that a next page exists; it does not show the row.
  - `ListByUser` writes out two queries: the first page without the
    keyset condition, and the next pages with it. Do not build SQL from
    fragments to merge them.
  - The HTTP layer encodes the cursor as `<RFC3339Nano UTC>_<uuid>` in
    `?after=` and rejects a malformed value with 400
    (`internal/note/http.go`).
- OFFSET is acceptable only for a small bounded set that is not a page,
  for example the session cap in `internal/auth/postgres.go`, which reads
  at most 11 rows of one user.

- The keyset condition must match an index. The notes example already has
  the right shape: `(user_id, created_at DESC, id DESC)`. Give a new
  feature the same shape: index the owner column plus the list query's
  `ORDER BY` columns.

## Transactions

- `user.Repo.UpdatePasswordAndRevokeSessions` owns the password reset.
  Update the account first, then delete sessions by the returned user ID.
  The transaction must roll back both changes on a failure. Never pass
  a transaction to the CLI or end the sessions in a later service call.
  Keep `TestResetPasswordRollsBackOnSessionFailure` on the real database.

- **By default, a transaction stays inside one repository method.** An
  operation that needs several statements atomically is ONE repo method,
  and that method wraps the statements in `pgx.BeginFunc`. The feature
  example is `auth.Repo.Insert`: it inserts a session and applies the
  per-user session cap in one transaction. The infrastructure example is
  `internal/platform/database/migrate.go`.
- Never call a model or another network service inside a transaction.
  The transaction then holds a connection and its locks for the whole
  call. Call the model first, then write the result.
- Services do not manage database transactions. A service may call several
  repository methods to carry out a use case. Separate calls are not atomic.
  When writes must succeed together, expose one repository operation that
  owns the transaction. Do not expose `pgx.Tx` through service or feature
  repository interfaces.
- If a use case needs atomic writes across features, first document its
  transaction owner and a narrow coordination interface. Do not pass
  `pgx.Tx` through services. Do not merge unrelated features solely because
  they need one atomic operation. The template does not add a generic unit
  of work for a hypothetical future use case.

## Background Jobs

- Keep the sum of the API and worker connection pools below
  `max_connections`. Start `api worker` separately. Pass any model keys
  the worker needs to its environment. A worker claims due messages with
  `FOR UPDATE SKIP LOCKED`. Keep each claim and result within its lease.

- The tables `queue_messages` and `queue_schedules` belong to
  `internal/platform/queue`. Only that package reads and writes them. A
  feature sends a message only with `queue.Send` (see [jobs](jobs.md)).
- **Send in the transaction of the write.** When a write must start a job,
  send the message in the same repository method and the same
  transaction. A rollback then removes the message too, and the job never
  sees a row that does not exist:

  ```go
  // internal/toy/postgres.go
  err := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
  	// INSERT INTO toys ... RETURNING id
  	_, err := queue.Send(ctx, tx, "toy.send_receipt", receipt{ToyID: id})
  	return err
  })
  ```

  `*pgxpool.Pool`, `*pgxpool.Conn`, and `pgx.Tx` satisfy `queue.DB`. A
  job that does not follow a write is a repository method that calls
  `queue.Send(ctx, r.db, ...)`.
- A worker sees a message after the commit, usually within a second.
  Never send a message and wait for its handler in one transaction.
- A job handler that calls a model or another service makes the call
  first and then writes the result in a short transaction (see
  Transactions).
- Each statement of a job still has the 5 s `statement_timeout`. A job
  that changes many rows works in batches with a `LIMIT`, for example
  `auth.Service.DeleteExpired` (1000 rows per statement).
- A dead letter stays in `queue_messages` with `dead_at` and `last_error`
  for 7 days. To inspect and replay one:

  ```sql
  SELECT id, type, runs, last_error, dead_at FROM queue_messages
  WHERE dead_at IS NOT NULL ORDER BY id;

  UPDATE queue_messages
  SET dead_at = NULL, runs = 0, last_error = NULL, run_at = now()
  WHERE id = @id;
  ```

- To see the due messages, run
  `SELECT count(*) FROM queue_messages WHERE dead_at IS NULL AND run_at <= now()`.

## Timeouts

- `database.Connect` sets `statement_timeout = 5s` on every pool
  connection. PostgreSQL then cancels a slow statement, so it cannot hold
  a pool connection for the whole request. To change the limit, add
  `statement_timeout` to `DATABASE_URL` (`?statement_timeout=30s`; `0`
  disables it).
- Pass the request context to every query. When the client disconnects,
  pgx cancels the query.
- Work that is slow by design sets its own limit in its transaction:
  `SET LOCAL statement_timeout = 0`. The migrator does this for the
  advisory lock and for each migration file, so a long migration does not
  fail at 5s. The value goes back to the default when the transaction
  ends.

## IDs

- UUIDv7 primary keys generated by PostgreSQL: `DEFAULT uuidv7()`.
- In Go, ids are plain `string` — pgx converts uuid ↔ string both ways.
  Use the standard library package `uuid` to validate path parameters.
  See `isUUIDv7` in `internal/note/http.go`. Treat invalid ids as not found.

## Constraints on application data

- Use the `enforce_storage_contract` migration as the example for new
  tables. Check UUIDv7 on each resource key. A foreign key inherits the
  allowed values from its parent. Sessions use the 64 lowercase hex
  digits of a SHA-256 hash as their key.
- Count bytes for the 254-byte email limit. Count characters for names
  and notes. Reject empty password hashes and blank names and notes.
  The service trims Unicode whitespace. SQL also rejects text that
  contains only ASCII whitespace.
- Use `DEFAULT uuidv7()` and `CHECK ((uuid_extract_version(id) = 7) IS TRUE)`.
  The function can return NULL for a different variant. Use finite
  `timestamptz` values for times that Go reads as `time.Time`.
- Test a new constraint with direct SQL in `internal/app/schema_test.go`.
  Keep the service validation tests too.

## Migrations

- With separate roles, run `api migrate` as owner and set `MIGRATION_MODE=check`
  for API and worker. Check only reads the filenames in `schema_migrations`.
- Embedded in `migrations/` and applied by default on startup and by `testdb`, in
  lexical filename order, each file in one transaction, under an advisory
  lock (`internal/platform/database/migrate.go`).
- Create files only with `just makemigration <name>` — it prefixes a UTC
  timestamp (`20260828143000_add_toys.sql`) plus a descriptive name to reduce
  collisions across branches. The generator refuses to overwrite a file;
  identical names created in the same second can still collide. The migrator applies every file that is
  not yet recorded, so a file merged late still runs.
- **Append-only**: never edit or rename an applied migration; add a new
  file. Roll forward with a new migration — there are no down migrations.
- Plain SQL only — no goose/tool directives.
- One file may hold multiple statements (simple protocol). But no
  `CREATE INDEX CONCURRENTLY` — it cannot run inside a transaction.
- Schema style: `timestamptz` everywhere; `text` + `CHECK` instead of ENUMs;
  case-insensitive uniqueness via `UNIQUE INDEX ... (lower(email))`;
  `ON DELETE CASCADE` for owned rows; index foreign keys, matching the
  list query's `ORDER BY` when possible.
- The migrator records filenames, not per-file checksums. Code review must
  enforce the append-only rule. `migrations.Hash` invalidates test templates;
  it does not detect edits in a deployed database.
- Mirror any value `CHECK` in Go (see `maxTextLength` in
  `internal/note/service.go`) and keep the two in sync.

## Integration tests and operations

- `just test` starts the `postgres-test` compose service. Override its
  port with `POSTGRES_TEST_PORT`. Use `testdb.New(t)` for a private clone
  of the migrated template. Its name includes the migration hash. The
  production connection settings also apply to tests.
- The API and worker apply migrations at startup. Both need DDL rights.
  To use restricted runtime roles, run migrations in a separate deploy step.
  Monitor the connection budget and test restores from a backup.
