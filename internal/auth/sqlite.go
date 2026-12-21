package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/database"
)

// Repo implements Repository against SQLite. All session SQL lives in
// this file.
type Repo struct {
	db *sql.DB
}

var _ Repository = (*Repo)(nil)

// NewRepo returns a Repo that runs its queries on db.
func NewRepo(db *sql.DB) *Repo {
	return &Repo{db: db}
}

// Insert implements Repository.
func (r *Repo) Insert(ctx context.Context, userID, tokenHash string, ttl time.Duration, keep int) error {
	err := database.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		// The SQL clock sets expires_at. Get compares against the same
		// clock. The modifier has the form "+3600.000 seconds".
		_, err := tx.ExecContext(ctx, `
			INSERT INTO sessions (token_hash, user_id, expires_at)
			VALUES (@token_hash, @user_id, strftime('%Y-%m-%dT%H:%M:%fZ', 'now', @ttl))`,
			sql.Named("token_hash", tokenHash),
			sql.Named("user_id", userID),
			sql.Named("ttl", fmt.Sprintf("%+.3f seconds", ttl.Seconds())))
		if err != nil {
			return err
		}
		// OFFSET skips the newest older sessions, which stay. This is not
		// pagination: the subquery reads at most keep + 1 rows of one user.
		// SQLite needs a LIMIT before OFFSET; -1 means no limit. Two
		// logins in one millisecond get the same created_at. The rowid
		// grows with each insert, so it breaks the tie.
		_, err = tx.ExecContext(ctx, `
			DELETE FROM sessions WHERE token_hash IN (
				SELECT token_hash FROM sessions
				WHERE user_id = @user_id AND token_hash <> @token_hash
				ORDER BY created_at DESC, rowid DESC
				LIMIT -1 OFFSET @older_to_keep
			)`,
			sql.Named("user_id", userID),
			sql.Named("token_hash", tokenHash),
			// The new session is one of the sessions to keep.
			sql.Named("older_to_keep", max(keep-1, 0)))
		return err
	})
	if err != nil {
		return fmt.Errorf("inserting session: %w", err)
	}
	return nil
}

// Get implements Repository.
func (r *Repo) Get(ctx context.Context, tokenHash string) (Session, error) {
	// SQL enforces expiry, in one place.
	var s Session
	err := r.db.QueryRowContext(ctx, `
		SELECT token_hash, user_id, created_at, expires_at
		FROM sessions
		WHERE token_hash = @token_hash
		  AND expires_at > strftime('%Y-%m-%dT%H:%M:%fZ', 'now')`,
		sql.Named("token_hash", tokenHash),
	).Scan(&s.TokenHash, &s.UserID, database.ScanTime(&s.CreatedAt), database.ScanTime(&s.ExpiresAt))
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, ErrNoSession
	}
	if err != nil {
		return Session{}, fmt.Errorf("getting session: %w", err)
	}
	return s, nil
}

// Delete implements Repository.
func (r *Repo) Delete(ctx context.Context, tokenHash string) error {
	_, err := r.db.ExecContext(ctx,
		"DELETE FROM sessions WHERE token_hash = @token_hash",
		sql.Named("token_hash", tokenHash))
	if err != nil {
		return fmt.Errorf("deleting session: %w", err)
	}
	return nil
}

// DeleteByUser implements Repository.
func (r *Repo) DeleteByUser(ctx context.Context, userID string) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM sessions WHERE user_id = @user_id", sql.Named("user_id", userID))
	return err
}

// DeleteExpired implements Repository.
func (r *Repo) DeleteExpired(ctx context.Context, limit int) (int, error) {
	res, err := r.db.ExecContext(ctx, `
		DELETE FROM sessions WHERE token_hash IN (
			SELECT token_hash FROM sessions
			WHERE expires_at <= strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
			ORDER BY expires_at
			LIMIT @limit
		)`,
		sql.Named("limit", limit))
	if err != nil {
		return 0, fmt.Errorf("deleting expired sessions: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("deleting expired sessions: %w", err)
	}
	return int(n), nil
}
