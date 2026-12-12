// Package database provides the PostgreSQL connection pool and the schema
// migrator. It knows nothing about the application's tables.
package database

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/metrics"
)

// DB is the concrete connection pool that the app passes to each repository.
type DB = pgxpool.Pool

// Ping checks the connection for the readiness probe.
func Ping(ctx context.Context, db *DB) error {
	return db.Ping(ctx)
}

// defaultStatementTimeout stops a slow query before it holds a pool
// connection for the whole request. The server cancels the statement, and
// the caller gets an error.
const defaultStatementTimeout = "5s"

// Connect opens a pgx pool and pings it. A service that cannot reach its
// database must not start. A tracer observes each query: it adds the
// query to the logging.Stats of the request or the job, records the query
// metrics in reg, warns about a slow query, and logs each query at debug
// level. Connect also registers the metrics of the pool in reg. A nil reg
// discards the metrics.
//
// Each connection gets statement_timeout = defaultStatementTimeout. To
// change it, add statement_timeout to the URL (for example
// ?statement_timeout=30s). The value 0 disables the limit.
func Connect(ctx context.Context, url string, logger *slog.Logger, reg *metrics.Registry) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		// A parse error can contain the password of a malformed URL.
		return nil, errors.New("invalid DATABASE_URL: check the connection string and pool settings")
	}
	if _, ok := cfg.ConnConfig.RuntimeParams["statement_timeout"]; !ok {
		cfg.ConnConfig.RuntimeParams["statement_timeout"] = defaultStatementTimeout
	}
	cfg.ConnConfig.Tracer = newTracer(logger, reg)

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("creating connection pool: %w", err)
	}

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("pinging database: %w", err)
	}
	registerPoolMetrics(reg, pool)
	return pool, nil
}
