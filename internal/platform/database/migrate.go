package database

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"time"
)

// Migrate applies each new *.sql file from fsys in lexical order, one
// transaction per file. It records applied filenames in schema_migrations.
// Migrations are append-only: never edit an applied file.
//
// Each transaction takes the write lock at its start (see Open), so two
// processes that migrate at the same time apply each file once.
//
// The files run with foreign_keys off, on one connection. SQLite changes
// a column type or a constraint only when a migration builds the table
// again: create the new table, copy the rows, drop the old table, and
// rename the new one. With foreign_keys on, the drop would delete the
// rows of the child tables through ON DELETE CASCADE. Before each commit,
// Migrate checks all foreign keys and rolls back a file that breaks one.
func Migrate(ctx context.Context, db *sql.DB, fsys fs.FS) error {
	files, err := fs.Glob(fsys, "*.sql")
	if err != nil {
		return fmt.Errorf("listing migrations: %w", err)
	}
	slices.Sort(files)

	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("getting a connection: %w", err)
	}
	defer conn.Close()
	// SQLite ignores this pragma inside a transaction, so set it first.
	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
		return fmt.Errorf("turning foreign keys off: %w", err)
	}
	// Register the restore after the Close, so it runs before the Close.
	defer restoreForeignKeys(conn)

	if _, err := conn.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			filename   TEXT PRIMARY KEY NOT NULL,
			applied_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
		) STRICT`); err != nil {
		return fmt.Errorf("creating schema_migrations table: %w", err)
	}
	for _, file := range files {
		if err := applyMigration(ctx, conn, fsys, file); err != nil {
			return fmt.Errorf("applying migration %s: %w", file, err)
		}
	}
	return nil
}

// applyMigration applies file when schema_migrations does not have it.
// The check, the SQL of the file, the foreign key check, and the record
// are one transaction. SQLite runs DDL in a transaction too, so a failed
// file leaves nothing behind.
func applyMigration(ctx context.Context, conn *sql.Conn, fsys fs.FS, file string) error {
	return withTx(ctx, conn, func(tx *sql.Tx) error {
		var applied bool
		err := tx.QueryRowContext(ctx,
			"SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE filename = ?)", file,
		).Scan(&applied)
		if err != nil || applied {
			return err
		}
		script, err := fs.ReadFile(fsys, file)
		if err != nil {
			return fmt.Errorf("reading migration: %w", err)
		}
		// Exec runs every statement of the file.
		if _, err := tx.ExecContext(ctx, string(script)); err != nil {
			return err
		}
		if err := checkForeignKeys(ctx, tx); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO schema_migrations (filename) VALUES (?)", file)
		return err
	})
}

// checkForeignKeys returns an error when a row refers to a missing row.
func checkForeignKeys(ctx context.Context, tx *sql.Tx) error {
	var table, parent string
	err := tx.QueryRowContext(ctx,
		`SELECT "table", parent FROM pragma_foreign_key_check() LIMIT 1`,
	).Scan(&table, &parent)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("checking foreign keys: %w", err)
	}
	return fmt.Errorf("a row of %s refers to a missing row of %s", table, parent)
}

// restoreForeignKeys turns foreign keys on again before the connection
// goes back to the pool. When that fails, it discards the connection, so
// the pool never gives out a connection without foreign keys.
func restoreForeignKeys(conn *sql.Conn) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = ON"); err != nil {
		_ = conn.Raw(func(any) error { return driver.ErrBadConn })
	}
}
