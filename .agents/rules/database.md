---
paths:
  - "internal/**/repository.go"
  - "internal/**/service.go"
  - "internal/**/http*.go"
---

# Storage contract

- Define a small repository interface in the feature that needs it.
  Pass the context first. Keep driver types, SQL and transactions out of
  the core. Translate database errors into feature errors at the adapter.
- Implement `UpdatePasswordAndRevokeSessions` as a single transaction.
  A failure to revoke sessions must leave the old password intact.
- Use canonical lowercase UUIDv7 strings for resource IDs in Go. Check
  the version and variant. Reject malformed IDs and cursors at the HTTP
  boundary. Store a session token only as its hash.
- Enforce ownership in every read and write. Return the same result for a
  missing row and a row that belongs to another user.
- Validate UTF-8, NUL, length and required values in Go. Match those
  rules with database constraints, including foreign keys and uniqueness.
  Use UTC instants and a stable tie breaker for keyset pages.
- On each application branch follow its database.md for native types,
  generation of IDs, timestamps, deadlines, queues and transactions.
  Add migrations in order. Never edit or rename an applied migration.
  Exercise constraints with direct invalid writes to a real database.
