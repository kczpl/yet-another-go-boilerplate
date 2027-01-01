---
paths:
  - "internal/**/sqlite*.go"
  - "internal/**/repository*.go"
  - "internal/platform/database/**/*.go"
  - "migrations/*"
---

# Database Rules

The app keeps its data in one SQLite file. `modernc.org/sqlite` is the
driver: it is pure Go, so the build needs no C compiler
(`CGO_ENABLED=0`). The code uses it through `database/sql`.

## Repositories

- Per feature: the `Repository` interface lives in `repository.go` next to
  its consumer (`Service`); the SQLite implementation `Repo` lives in
  `sqlite.go` with `var _ Repository = (*Repo)(nil)`.
- Repos hold a `*sql.DB` and translate driver errors at this boundary:
  `sql.ErrNoRows` → the feature's `ErrNotFound`-style sentinel, a
  `*sqlite.Error` with the code `sqlite3.SQLITE_CONSTRAINT_UNIQUE` → the
  conflict sentinel (`user.ErrEmailTaken`). Nothing above `sqlite.go`
  imports driver error types.
- Document error behavior on the interface methods
  (`// Get returns ... or ErrNoSession.`).
- Methods take `ctx` first, then the owner id, then the resource id:
  `Delete(ctx, userID, id string)`. Services use the same order (see
  core.md).

## SQL Conventions

- Plain SQL written out per query — no query builders, no ORM.
- Named placeholders `@user_id` with `sql.Named("user_id", v)`, never
  positional `?` in feature repos (small fixed queries in `platform` and
  in tests may use `?`).
- Keep a `<name>Columns` const so every query selects the same columns,
  and one scan function per feature that reads those columns in order
  (`scanNote`, `scanUser`). The shared structs have `db:` tags for pgx.
  SQLite ignores the tags and scans the columns in order.
- A list query uses `QueryContext`, `defer rows.Close()`, a `rows.Next()`
  loop, and a `rows.Err()` check after the loop. One row uses
  `QueryRowContext(...).Scan(...)`; `Scan` returns `sql.ErrNoRows`.
- Writes use `RETURNING` when the caller needs the fresh row. Deletes and
  session inserts may return only an error. Every `UPDATE` sets
  `updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')`.
- Enforce ownership in SQL (`WHERE id = @id AND user_id = @user_id`), not in
  Go — zero rows affected means the feature's not-found sentinel.

## Times and IDs

- A timestamp is TEXT in `database.TimeLayout`
  (`2006-01-02T15:04:05.000Z`): UTC, with milliseconds, always the same
  length. Text in this form sorts in time order, so SQL can compare and
  index it.
- The SQL clock is `strftime('%Y-%m-%dT%H:%M:%fZ', 'now')`. It writes the
  same form. Use it in `DEFAULT` clauses and for "now" in queries. A
  modifier moves it: `strftime('%Y-%m-%dT%H:%M:%fZ', 'now', '+1 hour')`.
- Pass a Go time as `database.FormatTime(t)`. **Never pass a `time.Time`
  to a query**: the driver writes it in another form, and the comparisons
  with the stored text are then wrong. Read a timestamp with
  `database.ScanTime(&t)`.
- The clock has milliseconds, so two rows can get the same time. An order
  by time needs a second key that grows with each insert: the id (a
  UUIDv7) or the `rowid` (the session cap in `internal/auth/sqlite.go`).
- The repository creates each id in Go as a UUIDv7:
  `uuid.NewV7().String()` (the standard library package `uuid`). The id
  column is `TEXT PRIMARY KEY NOT NULL`.
- In Go, ids are plain `string`. Validate path-parameter ids with the local
  `isUUIDv7` helper (see `internal/note/http.go`) and treat garbage as not
  found.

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
  for example the session cap in `internal/auth/sqlite.go`, which reads
  at most 11 rows of one user. SQLite needs a `LIMIT` before `OFFSET`:
  `LIMIT -1 OFFSET @n` means no limit.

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
  and that method wraps the statements in `database.WithTx`. The feature
  example is `auth.Repo.Insert`: it inserts a session and applies the
  per-user session cap in one transaction. The infrastructure example is
  `internal/platform/database/migrate.go`.
- Each transaction takes the write lock at `BEGIN` (`_txlock=immediate`,
  see Concurrency). Keep a transaction short: other writers wait for it.
- Never call a model or another network service inside a transaction.
  The transaction then holds the write lock for the whole call, and every
  other writer of the app waits. Call the model first, then write the
  result.
- Services do not manage database transactions. A service may call several
  repository methods to carry out a use case. Separate calls are not atomic.
  When writes must succeed together, expose one repository operation that
  owns the transaction. Do not expose `*sql.Tx` through service or feature
  repository interfaces.
- If a use case needs atomic writes across features, first document its
  transaction owner and a narrow coordination interface. Do not pass
  `*sql.Tx` through services. Do not merge unrelated features solely because
  they need one atomic operation. The template does not add a generic unit
  of work for a hypothetical future use case.

## Concurrency

`database.Open` sets these values on each connection:

| Setting | Value | Why |
|---|---|---|
| `journal_mode` | `WAL` | Readers do not wait for the writer. |
| `foreign_keys` | `on` | SQLite enforces `REFERENCES` and `ON DELETE CASCADE` only with it. |
| `busy_timeout` | 5 s | A writer waits this long for the write lock, then gets an error. |
| `synchronous` | `NORMAL` | A commit does not wait for fsync. A power loss can lose the last commits; the file stays consistent. |
| `journal_size_limit` | 64 MiB | SQLite can trim a large WAL when it resets the file. The active WAL can still grow. |
| `_txlock` | `immediate` | A transaction takes the write lock at `BEGIN`, so two transactions cannot deadlock on a lock upgrade. |

- SQLite lets one connection write at a time. A single `INSERT`,
  `UPDATE`, or `DELETE` takes the write lock for its own short
  transaction. This is enough for a small app: keep each write short.
- The pool has at most 10 connections (`maxOpenConns`).
- SQLite has no statement timeout. Pass the request context to every
  query: when the client disconnects, the driver interrupts the query.
- Run one process on one host. Keep the file on a local disk, not on a
  network share: SQLite needs working file locks. A second process on the
  same host is safe (for example `api adduser` while the server runs),
  because the write lock and the queue claim work across processes.
- The `sqlite3` CLI does not use these settings: it starts with no busy
  timeout and with `foreign_keys` off. Before a change by hand, run
  `.timeout 5000` and `PRAGMA foreign_keys = ON;`. Without them, a write
  fails when the app holds the lock, and `DELETE FROM users` keeps the
  sessions and the notes of the user.

## Background Jobs

- The API and worker share a process and one writer. Give the container
  at least 15 seconds for shutdown. Use `RunDue` to test one pass without
  a delay. A schedule upsert protects the slot across restarts.

- The tables `queue_messages` and `queue_schedules` belong to
  `internal/platform/queue`. Only that package reads and writes them. A
  feature sends a message only with `queue.Send` (see [jobs](jobs.md)).
- **Send in the transaction of the write.** When a write must start a job,
  send the message in the same repository method and the same
  transaction. A rollback then removes the message too, and the job never
  sees a row that does not exist:

  ```go
  // internal/toy/sqlite.go
  err := database.WithTx(ctx, r.db, func(tx *sql.Tx) error {
  	// INSERT INTO toys ... RETURNING id
  	_, err := queue.Send(ctx, tx, "toy.send_receipt", receipt{ToyID: id})
  	return err
  })
  ```

  `*sql.DB`, `*sql.Conn`, and `*sql.Tx` satisfy `queue.DB`. A job that
  does not follow a write is a repository method that calls
  `queue.Send(ctx, r.db, ...)`.
- The worker sees a message after the commit, usually within a second.
  Never send a message and wait for its handler in one transaction.
- A job handler that calls a model or another service makes the call
  first and then writes the result in a short transaction (see
  Transactions).
- A job that changes many rows works in batches with a `LIMIT`, for
  example `auth.Service.DeleteExpired` (1000 rows per statement). Each
  batch is a short write, so the requests can write between the batches.
- A dead letter stays in `queue_messages` with `dead_at` and
  `last_error` for 7 days. To inspect and replay one:

  ```sql
  SELECT id, type, runs, last_error, dead_at FROM queue_messages
  WHERE dead_at IS NOT NULL ORDER BY id;

  UPDATE queue_messages
  SET dead_at = NULL, runs = 0, last_error = NULL,
      run_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
  WHERE id = @id;
  ```

- To see the due messages, run
  `SELECT count(*) FROM queue_messages WHERE dead_at IS NULL AND run_at <= strftime('%Y-%m-%dT%H:%M:%fZ', 'now')`.

## Backups

- `api backup <file>` (`just backup <file>`) writes a consistent copy of
  the database to a new file with `VACUUM INTO` (`database.Backup`). The
  server can run and write at the same time. The command fails when the
  file exists. It also fails when the database file does not exist, so a
  wrong `DATABASE_PATH` does not give a backup of a new empty file. The copy has the mode `0600`, and `Backup` calls fsync on
  it. A failed backup removes its file, so a retry can use the same name.
- Verify the snapshot with quick_check and foreign_key_check. Restore into
  a fresh path with all writers stopped. A migration failure rolls back
  only the current file. Check earlier commits before reverting the binary.
- `backup` does not apply the migrations. The binary of a new release
  can copy the database of the old release before the deploy.
- Never copy the live file with `cp`: the last commits can be in
  `app.db-wal`, and a copy during a write can be broken.
- Run the backup from cron or a systemd timer, and move the copy off the
  host. README "Back up and restore the database" has the Docker
  commands.
- Test a restore into a fresh path. Keep the old file and sidecars
  together until you have checked the restored data.

## Constraints on application data

- Use the `enforce_storage_contract` migration as the example for new
  tables. Check UUIDv7 on each resource key. A foreign key inherits the
  allowed values from its parent. Sessions use the 64 lowercase hex
  digits of a SHA-256 hash as their key.
- Count bytes for the 254-byte email limit. Count characters for names
  and notes. Reject empty password hashes and blank names and notes.
  The service trims Unicode whitespace. SQL also rejects text that
  contains only ASCII whitespace.
- Keep UUIDs lowercase and hyphenated. Check the version and variant.
  Reject NUL explicitly because `length(TEXT)` stops at NUL. For a time
  column, compare the UTC text with its normalized value with `IS`.
  A comparison with `=` can return NULL and let an invalid time pass.
- Test a new constraint with direct SQL in `internal/app/schema_test.go`.
  Keep the service validation tests too.

## Migrations

- Embedded in `migrations/` and applied on startup and by `testdb`, in
  lexical filename order, each file in one transaction
  (`internal/platform/database/migrate.go`). The transaction takes the
  write lock at `BEGIN`, so two processes that migrate at the same time
  apply each file once.
- Create files only with `just makemigration <name>` — it prefixes a UTC
  timestamp (`20260828143000_add_toys.sql`) plus a descriptive name to reduce
  collisions across branches. The generator refuses to overwrite a file;
  identical names created in the same second can still collide. The migrator applies every file that is
  not yet recorded, so a file merged late still runs.
- **Append-only**: never edit or rename an applied migration; add a new
  file. Roll forward with a new migration — there are no down migrations.
- Plain SQL only — no goose/tool directives. One file may hold multiple
  statements.
- Schema style:
  - `STRICT` on every table, so SQLite rejects a value of the wrong type.
  - Ids as `TEXT PRIMARY KEY NOT NULL`; timestamps as `TEXT` in
    `database.TimeLayout` with the SQL clock as `DEFAULT`.
  - `TEXT` + `CHECK` instead of ENUMs. `length()` counts characters.
  - Case-insensitive uniqueness via `UNIQUE INDEX ... (lower(email))`.
    SQLite `lower()` changes only ASCII letters, so the service lowercases
    the value first.
  - `ON DELETE CASCADE` for owned rows; index foreign keys, matching the
    list query's `ORDER BY` when possible.
  - `INTEGER PRIMARY KEY AUTOINCREMENT` only where an id must never come
    back after a delete (`queue_messages`).
- `ALTER TABLE` can add, rename, and drop a column. To change a type or a
  constraint, build the table again in one migration: create
  `<name>_new`, copy the rows, drop the old table, rename the new table,
  and create its indexes again. The migrator runs the files with
  `foreign_keys` off, so the drop does not delete the rows of the child
  tables. Before the commit, it checks all foreign keys and rolls back a
  file that breaks one.
- The migrator records filenames, not per-file checksums. Code review must
  enforce the append-only rule.
- Mirror any value `CHECK` in Go (see `maxTextLength` in
  `internal/note/service.go`) and keep the two in sync.

## Integration tests and operations

- `testdb.New(t)` creates a migrated file in a temporary directory.
  Use `testdb.NewAt(t, path)` when another process must open the same
  file. Keep the production pragmas in tests.
- A slow `BEGIN IMMEDIATE` includes the wait for the write lock. Query
  time includes the scan until the caller closes the rows. Check the
  lock duration and busy timeout before you change the pool size.
- Schedule backups, store copies off the host and monitor free disk space.

## The Database File

- The SQLite file holds all data: the password hashes, the session
  hashes, and the notes. Only the user of the app may read it.
  `database.Open` creates a missing file with the mode `0600` and a
  missing directory with the mode `0700`. SQLite gives the `-wal` and
  `-shm` files the mode of the file. The Docker image runs as the
  nonroot user (uid 65532), which owns `/data` with the mode `0700`. Run
  the app as its own user on the host too.
- `api backup` writes a full copy with the mode `0600`. Protect each
  backup like the file. `.gitignore` and `.dockerignore` exclude `data/`
  and `backups/`.
- Keep the file on a local disk. A network share can break the file
  locks of SQLite and the file with them.
