package user

import "context"

// Repository stores accounts and enforces unique email addresses.
type Repository interface {
	// Insert returns ErrEmailTaken if the email is already registered.
	Insert(ctx context.Context, email, name, passwordHash string) (User, error)
	// GetByID returns ErrNotFound for unknown ids.
	GetByID(ctx context.Context, id string) (User, error)
	// GetByEmail ignores the case of the email. It returns ErrNotFound for
	// unknown emails.
	GetByEmail(ctx context.Context, email string) (User, error)
	// Update returns ErrNotFound or ErrEmailTaken.
	Update(ctx context.Context, id, email, name string) (User, error)
	// UpdatePasswordAndRevokeSessions commits both changes together.
	// It ignores the case of the email and returns ErrNotFound for an unknown account.
	UpdatePasswordAndRevokeSessions(ctx context.Context, email, passwordHash string) (User, error)
}
