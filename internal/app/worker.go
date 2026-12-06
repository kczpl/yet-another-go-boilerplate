package app

import (
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kczpl/yet-another-go-boilerplate/internal/auth"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/config"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/metrics"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/queue"
)

// NewWorker wires the background jobs of every feature and returns the
// worker. This is the wiring point of the jobs, as New is the wiring point
// of the routes: construct the service of a feature, then call its Jobs
// function below. The worker subcommand of cmd/api runs the result. reg
// gets the message metrics; a nil reg discards them.
func NewWorker(logger *slog.Logger, cfg config.Config, pool *pgxpool.Pool, reg *metrics.Registry) *queue.Worker {
	sessions := auth.NewService(auth.NewRepo(pool), sessionTTL, !cfg.Development())

	w := queue.NewWorker(pool, logger, reg)
	auth.Jobs(w, sessions)
	return w
}
