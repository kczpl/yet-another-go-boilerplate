package user

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"uuid"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/database"
)

// Repo stores accounts in SQLite.
type Repo struct {
	db *sql.DB
}

var _ Repository = (*Repo)(nil)

// NewRepo returns a Repo that runs its queries on db.
func NewRepo(db *sql.DB) *Repo {
	return &Repo{db: db}
}

const userColumns = "id, email, name, password_hash, created_at, updated_at"

// scanUser reads one row of userColumns.
func scanUser(row *sql.Row) (User, error) {
	var u User
	err := row.Scan(&u.ID, &u.Email, &u.Name, &u.PasswordHash,
		database.ScanTime(&u.CreatedAt), database.ScanTime(&u.UpdatedAt))
	return u, err
}

// Insert creates an account with a unique email address.
func (r *Repo) Insert(ctx context.Context, email, name, passwordHash string) (User, error) {
	u, err := scanUser(r.db.QueryRowContext(ctx, `
		INSERT INTO users (id, email, name, password_hash)
		VALUES (@id, @email, @name, @password_hash)
		RETURNING `+userColumns,
		sql.Named("id", uuid.NewV7().String()),
		sql.Named("email", email),
		sql.Named("name", name),
		sql.Named("password_hash", passwordHash)))
	if isUniqueViolation(err) {
		return User{}, ErrEmailTaken
	}
	if err != nil {
		return User{}, fmt.Errorf("inserting user: %w", err)
	}
	return u, nil
}

// GetByID finds the account with the given ID.
func (r *Repo) GetByID(ctx context.Context, id string) (User, error) {
	u, err := scanUser(r.db.QueryRowContext(ctx,
		"SELECT "+userColumns+" FROM users WHERE id = @id",
		sql.Named("id", id)))
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("getting user by id: %w", err)
	}
	return u, nil
}

// GetByEmail ignores the case of the email address.
func (r *Repo) GetByEmail(ctx context.Context, email string) (User, error) {
	u, err := scanUser(r.db.QueryRowContext(ctx,
		"SELECT "+userColumns+" FROM users WHERE lower(email) = lower(@email)",
		sql.Named("email", email)))
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("getting user by email: %w", err)
	}
	return u, nil
}

// Update changes the name and email address of the account.
func (r *Repo) Update(ctx context.Context, id, email, name string) (User, error) {
	u, err := scanUser(r.db.QueryRowContext(ctx, `
		UPDATE users
		SET email = @email, name = @name, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		WHERE id = @id
		RETURNING `+userColumns,
		sql.Named("id", id),
		sql.Named("email", email),
		sql.Named("name", name)))
	if isUniqueViolation(err) {
		return User{}, ErrEmailTaken
	}
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("updating user: %w", err)
	}
	return u, nil
}

// UpdatePasswordAndRevokeSessions commits the password change and session removal together.
func (r *Repo) UpdatePasswordAndRevokeSessions(ctx context.Context, email, passwordHash string) (User, error) {
	var u User
	err := database.WithTx(ctx, r.db, func(tx *sql.Tx) error {
		var err error
		u, err = scanUser(tx.QueryRowContext(ctx, `
			UPDATE users
			SET password_hash = @password_hash, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
			WHERE lower(email) = lower(@email)
			RETURNING `+userColumns,
			sql.Named("email", email),
			sql.Named("password_hash", passwordHash)))
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM sessions WHERE user_id = @user_id", sql.Named("user_id", u.ID))
		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("changing the password and revoking sessions: %w", err)
	}
	return u, nil
}

func isUniqueViolation(err error) bool {
	sqliteErr, ok := errors.AsType[*sqlite.Error](err)
	return ok && sqliteErr.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE
}
