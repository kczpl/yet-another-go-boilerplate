package app

import (
	"database/sql"
	"log/slog"

	"github.com/kczpl/yet-another-go-boilerplate/internal/auth"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/config"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/queue"
)

// NewWorker wires the background jobs of every feature and returns the
// worker. This is the wiring point of the jobs, as New is the wiring point
// of the routes: construct the service of a feature, then call its Jobs
// function below. cmd/api runs the result next to the HTTP server.
func NewWorker(logger *slog.Logger, cfg config.Config, db *sql.DB) *queue.Worker {
	sessions := auth.NewService(auth.NewRepo(db), sessionTTL, !cfg.Development())

	w := queue.NewWorker(db, logger)
	auth.Jobs(w, sessions)
	return w
}
