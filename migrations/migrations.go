// Package migrations embeds the SQL schema migrations. The embedded files
// are the single source of schema truth. database.Migrate applies them on
// app startup, and testdb applies them to each test database.
package migrations

import "embed"

// FS holds the migration files. database.Migrate applies them in lexical
// filename order, so keep the UTC timestamp prefix (just makemigration
// adds it). A timestamp and a descriptive name reduce collisions across
// branches. The generator refuses to overwrite an existing file.
//
//go:embed *.sql
var FS embed.FS
