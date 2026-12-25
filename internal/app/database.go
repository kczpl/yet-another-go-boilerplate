package app

import (
	"context"
	"io"
	"log/slog"
	"net/http"

	"github.com/kczpl/yet-another-go-boilerplate/internal/auth"
	"github.com/kczpl/yet-another-go-boilerplate/internal/note"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/config"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/database"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/metrics"
	"github.com/kczpl/yet-another-go-boilerplate/internal/user"
)

// New connects the HTTP handler to the database.
func New(logger *slog.Logger, cfg config.Config, db *database.DB, models Models, reg *metrics.Registry) http.Handler {
	return newHandler(logger, cfg, newRepositories(db), models, reg)
}

// AddUser creates an account and prints its generated password once.
func AddUser(ctx context.Context, db *database.DB, email, name string, stdout io.Writer) error {
	return addUser(ctx, user.NewService(user.NewRepo(db)), email, name, stdout)
}

// ResetPassword gives an account a new password, ends its sessions, and
// prints the password once.
func ResetPassword(ctx context.Context, db *database.DB, email string, stdout io.Writer) error {
	return resetPassword(ctx, user.NewService(user.NewRepo(db)), email, stdout)
}

func newRepositories(db *database.DB) repositories {
	return repositories{
		users:    user.NewRepo(db),
		notes:    note.NewRepo(db),
		sessions: auth.NewRepo(db),
		ping:     func(ctx context.Context) error { return database.Ping(ctx, db) },
	}
}
