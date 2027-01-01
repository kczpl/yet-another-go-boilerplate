package logging

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// Stats collects the numbers of one unit of work: one request or one job
// message. web.LogRequests and the queue worker start it, the database
// tracer adds each query, and the summary record of the work ("request",
// "message done") shows the totals. A slow request then shows at once if
// the database caused the delay, and a request with many queries shows an
// N+1 problem.
//
// The methods of a nil *Stats do nothing, so code outside a request can
// call them.
type Stats struct {
	mu       sync.Mutex
	queries  int
	dbTime   time.Duration
	poolTime time.Duration
	route    string
	attrs    []slog.Attr
}

type statsKey struct{}

// WithStats returns a context with new Stats.
func WithStats(ctx context.Context) (context.Context, *Stats) {
	s := &Stats{}
	return context.WithValue(ctx, statsKey{}, s), s
}

// StatsFrom returns the Stats of ctx, or nil.
func StatsFrom(ctx context.Context) *Stats {
	s, _ := ctx.Value(statsKey{}).(*Stats)
	return s
}

// AddQuery adds one database query that took d.
func (s *Stats) AddQuery(d time.Duration) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.queries++
	s.dbTime += d
	s.mu.Unlock()
}

// AddPoolWait records one connection acquisition, including failed attempts.
// Keep it separate from SQL execution, which starts after acquisition.
func (s *Stats) AddPoolWait(d time.Duration) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.poolTime += d
	s.mu.Unlock()
}

// Queries returns the number of queries and their total time.
func (s *Stats) Queries() (int, time.Duration) {
	if s == nil {
		return 0, 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.queries, s.dbTime
}

// SetRoute records the route pattern that served the request, for example
// "POST /notes/{id}/delete". The first call wins: the innermost mux knows
// the most exact pattern, and it returns first.
func (s *Stats) SetRoute(pattern string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.route == "" {
		s.route = pattern
	}
	s.mu.Unlock()
}

// Route returns the route pattern, or "" before a mux matched one.
func (s *Stats) Route() string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.route
}

// Attrs returns scoped attributes and any measured pool acquisition time.
func (s *Stats) Attrs() []slog.Attr {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	attrs := append([]slog.Attr(nil), s.attrs...)
	if s.poolTime > 0 {
		attrs = append(attrs, slog.Float64("db_pool_wait_ms", Millis(s.poolTime)))
	}
	return attrs
}

func (s *Stats) addAttrs(attrs []slog.Attr) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.attrs = append(s.attrs, attrs...)
	s.mu.Unlock()
}
