// Package debug serves the private metrics and profiles of a process.
package debug

import (
	"errors"
	"expvar"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/pprof"
	"time"

	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/metrics"
)

// StartServer serves h on addr. Config.Validate accepts only a
// loopback addr, because the profiles show internal data. The function
// opens the listener before it returns, so a bad addr stops the startup.
// The listener is optional, so a later serve error does not stop the
// process: it goes to the error log.
func StartServer(addr string, h http.Handler, logger *slog.Logger) (*http.Server, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("listening on the debug address: %w", err)
	}
	// There is no WriteTimeout: a CPU profile or a trace streams for as
	// many seconds as the request asks.
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
			logger.Error("debug server stopped", "error", err)
		}
	}()
	return srv, nil
}

// Handler serves the metrics of reg in the Prometheus text format
// (/metrics), the runtime profiles (pprof), and the expvar variables,
// which include the memory statistics. The pprof and expvar imports also
// register their routes on http.DefaultServeMux. The app never serves
// that mux, so only the debug listener exposes them.
func Handler(reg *metrics.Registry) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", reg.Handler())
	// The patterns have no method, because Symbol also accepts POST.
	// Index also serves the named profiles, for example /debug/pprof/heap.
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
	mux.Handle("GET /debug/vars", expvar.Handler())
	return mux
}
