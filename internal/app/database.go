package app

import (
	"context"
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
	repos := repositories{
		users:    user.NewRepo(db),
		notes:    note.NewRepo(db),
		sessions: auth.NewRepo(db),
		ping:     func(ctx context.Context) error { return database.Ping(ctx, db) },
	}
	return newHandler(logger, cfg, repos, models, reg)
}
