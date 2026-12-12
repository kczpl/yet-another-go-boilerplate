package app

import (
	"log/slog"

	"github.com/kczpl/yet-another-go-boilerplate/internal/auth"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/config"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/database"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/metrics"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/queue"
)

// NewWorker creates the worker and registers the jobs of each feature.
// Create each service here and pass it to the Jobs function of the feature.
// The worker sends its metrics to reg if reg is not nil.
func NewWorker(logger *slog.Logger, cfg config.Config, db *database.DB, reg *metrics.Registry) *queue.Worker {
	sessions := auth.NewService(auth.NewRepo(db), sessionTTL, !cfg.Development())

	w := queue.NewWorker(db, logger, reg)
	auth.Jobs(w, sessions)
	return w
}
