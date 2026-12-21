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

// Repo implements Repository against SQLite. All SQL of the feature lives
// in this file. Repo translates driver errors into the package sentinels;
// nothing above this file sees driver error types.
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

// Insert implements Repository.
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

// GetByID implements Repository.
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

// GetByEmail implements Repository.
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

// Update implements Repository.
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

// UpdatePassword implements Repository.
func (r *Repo) UpdatePassword(ctx context.Context, email, passwordHash string) (User, error) {
	u, err := scanUser(r.db.QueryRowContext(ctx, `
		UPDATE users
		SET password_hash = @password_hash, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')
		WHERE lower(email) = lower(@email)
		RETURNING `+userColumns,
		sql.Named("email", email),
		sql.Named("password_hash", passwordHash)))
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("updating the password: %w", err)
	}
	return u, nil
}

func isUniqueViolation(err error) bool {
	sqliteErr, ok := errors.AsType[*sqlite.Error](err)
	return ok && sqliteErr.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE
}
