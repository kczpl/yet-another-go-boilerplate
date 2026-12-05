package note

import (
	"context"
	"database/sql"
	"fmt"
	"uuid"

	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/database"
)

// Repo implements Repository against SQLite. All SQL of the feature lives
// in this file.
type Repo struct {
	db *sql.DB
}

var _ Repository = (*Repo)(nil)

// NewRepo returns a Repo that runs its queries on db.
func NewRepo(db *sql.DB) *Repo {
	return &Repo{db: db}
}

const noteColumns = "id, user_id, text, created_at, updated_at"

// scanNote reads one row of noteColumns. *sql.Row and *sql.Rows both
// have Scan.
func scanNote(row interface{ Scan(dest ...any) error }) (Note, error) {
	var n Note
	err := row.Scan(&n.ID, &n.UserID, &n.Text,
		database.ScanTime(&n.CreatedAt), database.ScanTime(&n.UpdatedAt))
	return n, err
}

// Insert implements Repository.
func (r *Repo) Insert(ctx context.Context, userID, text string) (Note, error) {
	n, err := scanNote(r.db.QueryRowContext(ctx, `
		INSERT INTO notes (id, user_id, text)
		VALUES (@id, @user_id, @text)
		RETURNING `+noteColumns,
		sql.Named("id", uuid.NewV7().String()),
		sql.Named("user_id", userID),
		sql.Named("text", text)))
	if err != nil {
		return Note{}, fmt.Errorf("inserting note: %w", err)
	}
	return n, nil
}

// ListByUser pages by keyset, never by OFFSET. OFFSET reads and discards
// every skipped row. The keyset condition starts directly at the cursor in
// the (user_id, created_at DESC, id DESC) index. The first page has no
// cursor, so it uses a separate query.
func (r *Repo) ListByUser(ctx context.Context, userID string, after Cursor, limit int) ([]Note, error) {
	var rows *sql.Rows
	var err error
	if after.IsZero() {
		rows, err = r.db.QueryContext(ctx,
			"SELECT "+noteColumns+` FROM notes
			WHERE user_id = @user_id
			ORDER BY created_at DESC, id DESC
			LIMIT @limit`,
			sql.Named("user_id", userID),
			sql.Named("limit", limit))
	} else {
		rows, err = r.db.QueryContext(ctx,
			"SELECT "+noteColumns+` FROM notes
			WHERE user_id = @user_id
			  AND (created_at, id) < (@after_created_at, @after_id)
			ORDER BY created_at DESC, id DESC
			LIMIT @limit`,
			sql.Named("user_id", userID),
			sql.Named("after_created_at", database.FormatTime(after.CreatedAt)),
			sql.Named("after_id", after.ID),
			sql.Named("limit", limit))
	}
	if err != nil {
		return nil, fmt.Errorf("listing notes: %w", err)
	}
	defer rows.Close()

	notes := make([]Note, 0, limit)
	for rows.Next() {
		n, err := scanNote(rows)
		if err != nil {
			return nil, fmt.Errorf("reading notes: %w", err)
		}
		notes = append(notes, n)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing notes: %w", err)
	}
	return notes, nil
}

// Delete implements Repository.
func (r *Repo) Delete(ctx context.Context, userID, id string) error {
	// The owner scope makes a foreign id delete zero rows, the same as an
	// unknown id.
	res, err := r.db.ExecContext(ctx,
		"DELETE FROM notes WHERE id = @id AND user_id = @user_id",
		sql.Named("id", id),
		sql.Named("user_id", userID))
	if err != nil {
		return fmt.Errorf("deleting note: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("deleting note: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
