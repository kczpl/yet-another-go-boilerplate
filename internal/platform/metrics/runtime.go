package metrics

import (
	"context"
	"log/slog"
	rtmetrics "runtime/metrics"
	"strings"
	"time"
)

// registerRuntime adds the runtime metrics of the Go process. They answer
// the first questions of a slow or a large process: how many goroutines,
// how much memory, how much garbage collection.
func registerRuntime(r *Registry) {
	r.GaugeFunc("go_goroutines", "Number of live goroutines.", readRuntime("/sched/goroutines:goroutines"))
	r.GaugeFunc("go_heap_live_bytes", "Heap memory of the live objects after the last garbage collection. The value is 0 before the first collection.", readRuntime("/gc/heap/live:bytes"))
	r.GaugeFunc("go_memory_total_bytes", "All memory that the Go runtime got from the operating system.", readRuntime("/memory/classes/total:bytes"))
	r.CounterFunc("go_gc_cycles_total", "Number of completed garbage collection cycles.", readRuntime("/gc/cycles/total:gc-cycles"))
	r.GaugeFunc("process_uptime_seconds", "Time since the start of the process.", func() float64 {
		return time.Since(r.started).Seconds()
	})
}

// readRuntime returns a function that reads one runtime/metrics value.
func readRuntime(name string) func() float64 {
	return func() float64 {
		sample := []rtmetrics.Sample{{Name: name}}
		rtmetrics.Read(sample)
		switch sample[0].Value.Kind() {
		case rtmetrics.KindUint64:
			return float64(sample[0].Value.Uint64())
		case rtmetrics.KindFloat64:
			return sample[0].Value.Float64()
		case rtmetrics.KindFloat64Histogram, rtmetrics.KindBad:
			return 0
		}
		return 0
	}
}

// CountLogs returns logger with a counter of its warnings and errors
// (log_records_total). The counter makes a new error visible on a
// dashboard and in an alert, also when nobody reads the logs.
func CountLogs(logger *slog.Logger, r *Registry) *slog.Logger {
	if r == nil {
		return logger
	}
	c := r.Counter("log_records_total", "Number of log records at level WARN or higher.", "level")
	return slog.New(countHandler{logger.Handler(), c})
}

type countHandler struct {
	slog.Handler
	records *Counter
}

func (h countHandler) Handle(ctx context.Context, rec slog.Record) error {
	if rec.Level >= slog.LevelWarn {
		h.records.Inc(strings.ToLower(rec.Level.String()))
	}
	return h.Handler.Handle(ctx, rec)
}

func (h countHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return countHandler{h.Handler.WithAttrs(attrs), h.records}
}

func (h countHandler) WithGroup(name string) slog.Handler {
	return countHandler{h.Handler.WithGroup(name), h.records}
}
