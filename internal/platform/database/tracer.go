package database

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/logging"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/metrics"
)

// slowQuery is the duration after which a query gets a "slow query"
// warning. A query of this app reads a few rows by an index and takes
// well under 1 ms, so 100 ms points to a missing index, a long write
// transaction, or a load problem.
const slowQuery = 100 * time.Millisecond

// maxLoggedSQL caps the SQL text in a record. A migration file can have
// many kilobytes.
const maxLoggedSQL = 500

// beginSQL is the SQL text that the tracer records for the start of a
// transaction. Each transaction takes the write lock at BEGIN (see Open),
// so a slow BEGIN IMMEDIATE is a wait for the write lock.
const beginSQL = "BEGIN IMMEDIATE"

// tracer observes each query of the database. It never logs the
// arguments or the driver error: they can contain private data. The SQL
// text is safe, because the SQL of the app is constant and uses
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
		duration: reg.Histogram("db_query_duration_seconds", "Duration of database queries, BEGIN IMMEDIATE included.", metrics.DurationBuckets()),
		errors:   reg.Counter("db_query_errors_total", "Number of database queries that returned an error, cancellations excluded."),
		slow:     reg.Counter("db_slow_queries_total", "Number of database queries that took 100 ms or more."),
	}
}

// record adds one query to the logging.Stats of ctx and to the metrics,
// and logs it when it is slow or the level is DEBUG.
func (t *tracer) record(ctx context.Context, query string, took time.Duration, err error) {
	if errors.Is(err, driver.ErrSkip) {
		// database/sql runs the query again in another way.
		return
	}
	logging.StatsFrom(ctx).AddQuery(took)
	t.duration.Observe(took.Seconds())
	failed := err != nil
	if failed && !errors.Is(err, context.Canceled) {
		t.errors.Inc()
	}
	switch {
	case took >= slowQuery:
		t.slow.Inc()
		t.logger.WarnContext(ctx, "slow query", "sql", compactSQL(query), "duration_ms", logging.Millis(took), "failed", failed)
	case t.logger.Enabled(ctx, slog.LevelDebug):
		t.logger.DebugContext(ctx, "query", "sql", compactSQL(query), "duration_ms", logging.Millis(took), "failed", failed)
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

// tracingConnector opens the connections of the driver and wraps each
// one, so the tracer sees each query. database/sql has no tracer hook;
// modernc.org/sqlite documents this wrap (sqlite.NewConnector).
type tracingConnector struct {
	driver.Connector
	t *tracer
}

func (c tracingConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return &tracedConn{conn: conn, t: c.t}, nil
}

// tracedConn forwards each optional interface of the connection, as the
// documentation of sqlite.NewConnector requires. Without them,
// database/sql falls back to the methods without a context. The queries
// of a prepared statement are not traced: the app does not prepare
// statements.
type tracedConn struct {
	conn driver.Conn
	t    *tracer
}

var (
	_ driver.ConnBeginTx        = (*tracedConn)(nil)
	_ driver.ConnPrepareContext = (*tracedConn)(nil)
	_ driver.ExecerContext      = (*tracedConn)(nil)
	_ driver.QueryerContext     = (*tracedConn)(nil)
	_ driver.Pinger             = (*tracedConn)(nil)
	_ driver.SessionResetter    = (*tracedConn)(nil)
	_ driver.Validator          = (*tracedConn)(nil)
)

// Unwrap returns the connection of the driver. sqlite.Limit needs it.
func (c *tracedConn) Unwrap() driver.Conn { return c.conn }

func (c *tracedConn) Prepare(query string) (driver.Stmt, error) { return c.conn.Prepare(query) }

func (c *tracedConn) Close() error { return c.conn.Close() }

// Begin exists for the driver.Conn interface. database/sql calls BeginTx.
func (c *tracedConn) Begin() (driver.Tx, error) {
	return c.BeginTx(context.Background(), driver.TxOptions{})
}

func (c *tracedConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	b, ok := c.conn.(driver.ConnBeginTx)
	if !ok {
		return nil, errors.New("database: the driver has no BeginTx")
	}
	start := time.Now()
	tx, err := b.BeginTx(ctx, opts)
	c.t.record(ctx, beginSQL, time.Since(start), err)
	return tx, err
}

func (c *tracedConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	if p, ok := c.conn.(driver.ConnPrepareContext); ok {
		return p.PrepareContext(ctx, query)
	}
	return c.conn.Prepare(query)
}

func (c *tracedConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	e, ok := c.conn.(driver.ExecerContext)
	if !ok {
		return nil, driver.ErrSkip
	}
	start := time.Now()
	res, err := e.ExecContext(ctx, query, args)
	c.t.record(ctx, query, time.Since(start), err)
	return res, err
}

// QueryContext measures a query until the caller closes its rows.
// SQLite can fail after it returns the first row.
func (c *tracedConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	q, ok := c.conn.(driver.QueryerContext)
	if !ok {
		return nil, driver.ErrSkip
	}
	start := time.Now()
	rows, err := q.QueryContext(ctx, query, args)
	// If another driver has different column methods, pass its rows
	// through and measure only the initial call.
	result, ok := rows.(sqliteRows)
	if err != nil || !ok {
		c.t.record(ctx, query, time.Since(start), err)
		return rows, err
	}
	return &tracedRows{sqliteRows: result, t: c.t, ctx: ctx, query: query, start: start}, nil
}

// sqliteRows keeps the column information that the SQLite driver supplies.
type sqliteRows interface {
	driver.RowsColumnTypeDatabaseTypeName
	driver.RowsColumnTypeLength
	driver.RowsColumnTypeNullable
	driver.RowsColumnTypePrecisionScale
	driver.RowsColumnTypeScanType
}

type tracedRows struct {
	sqliteRows
	t     *tracer
	ctx   context.Context
	query string
	start time.Time
	err   error
}

func (r *tracedRows) Next(dest []driver.Value) error {
	err := r.sqliteRows.Next(dest)
	if err != nil && err != io.EOF {
		r.err = err
	}
	return err
}

func (r *tracedRows) Close() error {
	err := r.sqliteRows.Close()
	r.t.record(r.ctx, r.query, time.Since(r.start), errors.Join(r.err, err))
	return err
}

func (c *tracedConn) Ping(ctx context.Context) error {
	if p, ok := c.conn.(driver.Pinger); ok {
		return p.Ping(ctx)
	}
	return nil
}

func (c *tracedConn) ResetSession(ctx context.Context) error {
	if r, ok := c.conn.(driver.SessionResetter); ok {
		return r.ResetSession(ctx)
	}
	return nil
}

func (c *tracedConn) IsValid() bool {
	if v, ok := c.conn.(driver.Validator); ok {
		return v.IsValid()
	}
	return true
}

// registerPoolMetrics adds the state of the connection pool. When
// db_pool_acquired_conns stays at db_pool_max_conns and
// db_pool_empty_acquire_total grows, requests wait for a connection.
func registerPoolMetrics(reg *metrics.Registry, db *sql.DB) {
	reg.GaugeFunc("db_pool_acquired_conns", "Connections that a caller uses now.", func() float64 { return float64(db.Stats().InUse) })
	reg.GaugeFunc("db_pool_idle_conns", "Open connections that wait for a caller.", func() float64 { return float64(db.Stats().Idle) })
	reg.GaugeFunc("db_pool_total_conns", "All open connections of the pool.", func() float64 { return float64(db.Stats().OpenConnections) })
	reg.GaugeFunc("db_pool_max_conns", "The connection limit of the pool.", func() float64 { return float64(db.Stats().MaxOpenConnections) })
	reg.CounterFunc("db_pool_empty_acquire_total", "Acquires that waited because the pool had no idle connection.", func() float64 { return float64(db.Stats().WaitCount) })
	reg.CounterFunc("db_pool_empty_acquire_wait_seconds_total", "Total wait time of the acquires that found no idle connection.", func() float64 { return db.Stats().WaitDuration.Seconds() })
}
