package database

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/logging"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/metrics"
)

// slowQuery is the duration after which a query gets a "slow query"
// warning. A query of this app reads a few rows by an index and takes
// about 1 ms, so 100 ms points to a missing index, a lock, or a load
// problem.
const slowQuery = 100 * time.Millisecond

// maxLoggedSQL caps the SQL text in a record. A migration file can have
// many kilobytes.
const maxLoggedSQL = 500

// tracer observes each query of the pool (pgx.QueryTracer). It never logs
// the arguments or the driver error: they can contain private data. The
// SQL text is safe, because the SQL of the app is constant and uses
// parameters.
type tracer struct {
	logger   *slog.Logger
	duration *metrics.Histogram
	errors   *metrics.Counter
	slow     *metrics.Counter
}

func newTracer(logger *slog.Logger, reg *metrics.Registry) *tracer {
	return &tracer{
		logger:   logger,
		duration: reg.Histogram("db_query_duration_seconds", "Duration of database queries.", metrics.DurationBuckets()),
		errors:   reg.Counter("db_query_errors_total", "Number of database queries that returned an error, cancellations excluded."),
		slow:     reg.Counter("db_slow_queries_total", "Number of database queries that took 100 ms or more."),
	}
}

type acquireStartKey struct{}

func (t *tracer) TraceAcquireStart(ctx context.Context, _ *pgxpool.Pool, _ pgxpool.TraceAcquireStartData) context.Context {
	if logging.StatsFrom(ctx) == nil {
		return ctx
	}
	return context.WithValue(ctx, acquireStartKey{}, time.Now())
}

func (t *tracer) TraceAcquireEnd(ctx context.Context, _ *pgxpool.Pool, _ pgxpool.TraceAcquireEndData) {
	if start, ok := ctx.Value(acquireStartKey{}).(time.Time); ok {
		logging.StatsFrom(ctx).AddPoolWait(time.Since(start))
	}
}

type queryStartKey struct{}

type queryStart struct {
	at  time.Time
	sql string
}

func (t *tracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	return context.WithValue(ctx, queryStartKey{}, queryStart{at: time.Now(), sql: data.SQL})
}

func (t *tracer) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryEndData) {
	start, ok := ctx.Value(queryStartKey{}).(queryStart)
	if !ok {
		return
	}
	took := time.Since(start.at)
	logging.StatsFrom(ctx).AddQuery(took)
	t.duration.Observe(took.Seconds())
	failed := data.Err != nil
	if failed && !errors.Is(data.Err, context.Canceled) {
		t.errors.Inc()
	}

	switch {
	case took >= slowQuery:
		t.slow.Inc()
		t.logger.WarnContext(ctx, "slow query",
			"sql", compactSQL(start.sql), "duration_ms", logging.Millis(took),
			"rows", data.CommandTag.RowsAffected(), "failed", failed)
	case t.logger.Enabled(ctx, slog.LevelDebug):
		t.logger.DebugContext(ctx, "query",
			"sql", compactSQL(start.sql), "duration_ms", logging.Millis(took),
			"rows", data.CommandTag.RowsAffected(), "failed", failed)
	}
}

// compactSQL puts sql on one line and caps its length.
func compactSQL(sql string) string {
	s := strings.Join(strings.Fields(sql), " ")
	if len(s) > maxLoggedSQL {
		s = strings.ToValidUTF8(s[:maxLoggedSQL], "") + "..."
	}
	return s
}

// registerPoolMetrics adds the state of the connection pool. When
// db_pool_acquired_conns stays at db_pool_max_conns and
// db_pool_empty_acquire_total grows, requests wait for a connection.
func registerPoolMetrics(reg *metrics.Registry, pool *pgxpool.Pool) {
	reg.GaugeFunc("db_pool_acquired_conns", "Connections that a caller uses now.", func() float64 { return float64(pool.Stat().AcquiredConns()) })
	reg.GaugeFunc("db_pool_idle_conns", "Open connections that wait for a caller.", func() float64 { return float64(pool.Stat().IdleConns()) })
	reg.GaugeFunc("db_pool_total_conns", "All open connections of the pool.", func() float64 { return float64(pool.Stat().TotalConns()) })
	reg.GaugeFunc("db_pool_max_conns", "The connection limit of the pool.", func() float64 { return float64(pool.Stat().MaxConns()) })
	reg.CounterFunc("db_pool_empty_acquire_total", "Acquires that waited because the pool had no idle connection.", func() float64 { return float64(pool.Stat().EmptyAcquireCount()) })
	reg.CounterFunc("db_pool_empty_acquire_wait_seconds_total", "Total wait time of the acquires that found no idle connection.", func() float64 { return pool.Stat().EmptyAcquireWaitTime().Seconds() })
}
