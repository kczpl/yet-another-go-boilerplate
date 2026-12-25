package user

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repo stores accounts in PostgreSQL.
type Repo struct {
	db *pgxpool.Pool
}

var _ Repository = (*Repo)(nil)

// NewRepo returns a Repo that runs its queries on db.
func NewRepo(db *pgxpool.Pool) *Repo {
	return &Repo{db: db}
}

const userColumns = "id, email, name, password_hash, created_at, updated_at"

// Insert creates an account with a unique email address.
func (r *Repo) Insert(ctx context.Context, email, name, passwordHash string) (User, error) {
	rows, _ := r.db.Query(ctx, `
		INSERT INTO users (email, name, password_hash)
		VALUES (@email, @name, @password_hash)
		RETURNING `+userColumns,
		pgx.NamedArgs{
			"email":         email,
			"name":          name,
			"password_hash": passwordHash,
		})
	u, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[User])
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
	rows, _ := r.db.Query(ctx,
		"SELECT "+userColumns+" FROM users WHERE id = @id",
		pgx.NamedArgs{"id": id})
	u, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[User])
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("getting user by id: %w", err)
	}
	return u, nil
}

// GetByEmail ignores the case of the email address.
func (r *Repo) GetByEmail(ctx context.Context, email string) (User, error) {
	rows, _ := r.db.Query(ctx,
		"SELECT "+userColumns+" FROM users WHERE lower(email) = lower(@email)",
		pgx.NamedArgs{"email": email})
	u, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[User])
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("getting user by email: %w", err)
	}
	return u, nil
}

// Update changes the name and email address of the account.
func (r *Repo) Update(ctx context.Context, id, email, name string) (User, error) {
	rows, _ := r.db.Query(ctx, `
		UPDATE users
		SET email = @email, name = @name, updated_at = now()
		WHERE id = @id
		RETURNING `+userColumns,
		pgx.NamedArgs{
			"id":    id,
			"email": email,
			"name":  name,
		})
	u, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[User])
	if isUniqueViolation(err) {
		return User{}, ErrEmailTaken
	}
	if errors.Is(err, pgx.ErrNoRows) {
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
	err := pgx.BeginFunc(ctx, r.db, func(tx pgx.Tx) error {
		rows, _ := tx.Query(ctx, `
			UPDATE users
			SET password_hash = @password_hash, updated_at = now()
			WHERE lower(email) = lower(@email)
			RETURNING `+userColumns,
			pgx.NamedArgs{"email": email, "password_hash": passwordHash})
		var err error
		u, err = pgx.CollectExactlyOneRow(rows, pgx.RowToStructByName[User])
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "DELETE FROM sessions WHERE user_id = @user_id", pgx.NamedArgs{"user_id": u.ID})
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("changing the password and revoking sessions: %w", err)
	}
	return u, nil
}

func isUniqueViolation(err error) bool {
	pgErr, ok := errors.AsType[*pgconn.PgError](err)
	return ok && pgErr.Code == "23505"
}
