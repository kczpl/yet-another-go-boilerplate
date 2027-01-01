package web

import (
	"cmp"
	"crypto/rand"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/logging"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/metrics"
)

// slowRequest is the duration after which the request record has the
// level WARN and the message "slow request". An event stream is slow by
// design, so it never gets the warning.
const slowRequest = time.Second

// HTTPMetrics holds the request metrics that LogRequests records.
type HTTPMetrics struct {
	active   atomic.Int64
	aborted  *metrics.Counter
	requests *metrics.Counter
	duration *metrics.Histogram
}

// NewHTTPMetrics registers the request metrics in reg. A nil reg discards
// them.
func NewHTTPMetrics(reg *metrics.Registry) *HTTPMetrics {
	m := &HTTPMetrics{
		aborted:  reg.Counter("http_aborted_requests_total", "Requests that aborted before the handler returned.", "route"),
		requests: reg.Counter("http_requests_total", "Number of HTTP requests by route pattern and status code.", "route", "status"),
		duration: reg.Histogram("http_request_duration_seconds", "Duration of HTTP requests by route pattern.", metrics.DurationBuckets(), "route"),
	}
	reg.GaugeFunc("http_requests_in_flight", "Requests that the server handles now.", func() float64 { return float64(m.active.Load()) })
	return m
}

// LogRequests logs one summary record per request and records the request
// metrics. It propagates X-Request-ID: it reuses an incoming id of at most
// 64 bytes or creates one, echoes the id in the response header, and adds
// it to the log context. Later log records repeat this attribute.
//
// The record has the route pattern, the status, the duration, the size of
// the body, and the number and the time of the database queries. It also
// gets the attributes that inner middleware adds with logging.WithAttrs,
// for example user_id.
func LogRequests(logger *slog.Logger, m *HTTPMetrics, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID := r.Header.Get("X-Request-ID")
		if requestID == "" || len(requestID) > 64 {
			requestID = rand.Text()
		}
		w.Header().Set("X-Request-ID", requestID)
		ctx := logging.WithAttrs(r.Context(), slog.String("request_id", requestID))
		ctx, _ = logging.WithStats(ctx)
		r = r.WithContext(ctx)

		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		m.active.Add(1)
		completed := false
		defer func() {
			m.active.Add(-1)
			m.record(logger, r, rec, time.Since(start), !completed)
		}()
		next.ServeHTTP(rec, r)
		completed = true
	})
}

// record also runs when a handler aborts a partial response. Keep the
// status that reached the client. A zero means that no header went out.
func (m *HTTPMetrics) record(logger *slog.Logger, r *http.Request, rec *statusRecorder, took time.Duration, aborted bool) {
	ctx := r.Context()
	stats := logging.StatsFrom(ctx)
	route := cmp.Or(stats.Route(), "unmatched")
	if aborted {
		m.aborted.Inc(route)
		if !rec.wroteHeader {
			rec.status = 0
		}
	}
	m.requests.Inc(route, strconv.Itoa(rec.status))
	m.duration.Observe(took.Seconds(), route)

	// Do not log health probes. They drown out real traffic. The
	// metrics still count them.
	if !aborted && (r.URL.Path == "/livez" || r.URL.Path == "/readyz") {
		return
	}
	level, msg := slog.LevelInfo, "request"
	if took >= slowRequest && !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/event-stream") {
		level, msg = slog.LevelWarn, "slow request"
	}
	queries, dbTime := stats.Queries()
	attrs := append(stats.Attrs(),
		slog.String("method", r.Method),
		slog.String("route", route),
		slog.Int("status", rec.status),
		slog.Float64("duration_ms", logging.Millis(took)),
		slog.Int64("bytes", rec.bytes),
		slog.Int("db_queries", queries),
		slog.Float64("db_ms", logging.Millis(dbTime)),
	)
	if aborted {
		attrs = append(attrs, slog.Bool("aborted", true))
	}
	logger.LogAttrs(ctx, level, msg, attrs...)
}

// RecordRoute serves h and records the route pattern of the request for
// the request log and the metrics. Wrap a mux whose patterns are the
// routes, or a handler that a mux calls. Do not wrap a mux that only
// passes requests to the next middleware: its pattern then hides the
// requests that the middleware stops ("unmatched").
func RecordRoute(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A mux sets r.Pattern on this request. The deferred call also runs
		// when a handler panics.
		defer func() { logging.StatsFrom(r.Context()).SetRoute(r.Pattern) }()
		h.ServeHTTP(w, r)
	})
}

// SecureHeaders sets the security response headers on every response. The
// CSP permits only same-origin content plus data: images (the favicon);
// htmx and the stylesheet come from /static, so 'self' covers them. Widen
// a directive only with a comment that says why.
//
// With hsts, browsers must use HTTPS for this host for one year. Enable it
// outside development: the app runs behind a TLS proxy there. Browsers
// ignore the header on plain HTTP responses. The header does not include
// subdomains, because the template does not know them.
func SecureHeaders(next http.Handler, hsts bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy",
			"default-src 'self'; img-src 'self' data:; frame-ancestors 'none'; form-action 'self'; base-uri 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		if hsts {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}

// PageHeaders prevents caches from storing private pages and fragments.
func PageHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Add("Vary", "HX-Request")
		w.Header().Add("Vary", "Accept")
		next.ServeHTTP(w, r)
	})
}

// RecoverPanics returns a unified 500 before the response starts. It
// aborts the connection if the handler already wrote part of a response.
func RecoverPanics(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		defer recoverResponse(logger, recorder, r)
		next.ServeHTTP(recorder, r)
	})
}

type handlerPanic struct{}

func (handlerPanic) Error() string { return "handler panic" }

func recoverResponse(logger *slog.Logger, w *statusRecorder, r *http.Request) {
	cause := recover()
	if cause == nil {
		return
	}
	if cause == http.ErrAbortHandler {
		panic(cause)
	}
	if w.wroteHeader {
		logger.ErrorContext(r.Context(), "panic after response", "error_type", logging.ErrorType(handlerPanic{}))
		panic(http.ErrAbortHandler)
	}
	RespondError(logger, w, r, handlerPanic{})
}

// statusRecorder captures the final status code for the request log. It
// also tells RecoverPanics and E if the response started.
type statusRecorder struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
	bytes       int64
}

func (r *statusRecorder) WriteHeader(status int) {
	if r.wroteHeader {
		return
	}
	if status >= 100 && status < 200 {
		r.ResponseWriter.WriteHeader(status)
		return
	}
	r.status = status
	r.wroteHeader = true
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Write(p []byte) (int, error) {
	if !r.wroteHeader {
		r.WriteHeader(http.StatusOK)
	}
	n, err := r.ResponseWriter.Write(p)
	r.bytes += int64(n)
	return n, err
}

// FlushError forwards a flush and records the implicit status.
func (r *statusRecorder) FlushError() error {
	if !r.wroteHeader {
		r.WriteHeader(http.StatusOK)
	}
	return http.NewResponseController(r.ResponseWriter).Flush()
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (r *statusRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}
