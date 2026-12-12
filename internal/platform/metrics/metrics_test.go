package metrics_test

import (
	"bytes"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/logging"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/metrics"
)

func TestWriteTextUsesThePrometheusFormat(t *testing.T) {
	t.Parallel()
	reg := metrics.New()
	requests := reg.Counter("http_requests_total", "Number of requests.", "route", "status")
	requests.Inc("GET /notes", "200")
	requests.Add(2, "GET /notes", "200")
	requests.Inc(`GET /"quoted"`, "500")
	reg.Gauge("build_info", "Version.", "version").Set(1, "abc")
	h := reg.Histogram("latency_seconds", "Latency.", []float64{0.1, 1})
	h.Observe(0.05)
	h.Observe(0.1)
	h.Observe(5)

	var out bytes.Buffer
	if err := reg.WriteText(&out); err != nil {
		t.Fatalf("WriteText: %v", err)
	}
	text := out.String()
	for _, want := range []string{
		"# HELP http_requests_total Number of requests.\n# TYPE http_requests_total counter\n",
		`http_requests_total{route="GET /notes",status="200"} 3` + "\n",
		`http_requests_total{route="GET /\"quoted\"",status="500"} 1` + "\n",
		`build_info{version="abc"} 1` + "\n",
		"# TYPE latency_seconds histogram\n",
		`latency_seconds_bucket{le="0.1"} 2` + "\n",
		`latency_seconds_bucket{le="1"} 2` + "\n",
		`latency_seconds_bucket{le="+Inf"} 3` + "\n",
		"latency_seconds_sum 5.15\n",
		"latency_seconds_count 3\n",
		"# TYPE go_goroutines gauge\n",
		"# TYPE process_uptime_seconds gauge\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("output has no %q:\n%s", want, text)
		}
	}
	if strings.Index(text, "build_info") > strings.Index(text, "http_requests_total") {
		t.Error("families are not sorted by name")
	}
}

func TestValueReadsOneSeries(t *testing.T) {
	t.Parallel()
	reg := metrics.New()
	c := reg.Counter("jobs_total", "Jobs.", "outcome")
	c.Inc("done")
	c.Inc("done")
	reg.Histogram("job_seconds", "Job time.", metrics.DurationBuckets()).Observe(0.2)
	reg.GaugeFunc("answer", "The answer.", func() float64 { return 42 })

	tests := []struct {
		name   string
		values []string
		want   float64
	}{
		{"jobs_total", []string{"done"}, 2},
		{"jobs_total", []string{"dead"}, 0},
		{"job_seconds", nil, 1},
		{"answer", nil, 42},
		{"missing", nil, 0},
	}
	for _, tt := range tests {
		if got := reg.Value(tt.name, tt.values...); got != tt.want {
			t.Errorf("Value(%s, %v) = %v, want %v", tt.name, tt.values, got, tt.want)
		}
	}
}

func TestNilRegistryDiscards(t *testing.T) {
	t.Parallel()
	var reg *metrics.Registry
	reg.Counter("a_total", "A.", "x").Inc("y")
	reg.Gauge("b", "B.").Set(1)
	reg.Histogram("c_seconds", "C.", metrics.DurationBuckets()).Observe(1)
	reg.GaugeFunc("d", "D.", func() float64 { return 1 })
	if got := reg.Value("a_total", "y"); got != 0 {
		t.Errorf("Value = %v, want 0", got)
	}
	if err := reg.WriteText(io.Discard); err != nil {
		t.Errorf("WriteText: %v", err)
	}
}

func TestRegistryRejectsADuplicateName(t *testing.T) {
	t.Parallel()
	reg := metrics.New()
	reg.Counter("a_total", "A.")
	defer func() {
		if recover() == nil {
			t.Error("a second metric with the same name did not panic")
		}
	}()
	reg.Gauge("a_total", "A again.")
}

func TestCountLogsCountsWarningsAndErrors(t *testing.T) {
	t.Parallel()
	reg := metrics.New()
	logger := metrics.CountLogs(logging.New(io.Discard, slog.LevelInfo, logging.JSON), reg).With("service", "test")
	logger.Info("fine")
	logger.Warn("odd")
	logger.Error("broken")
	logger.Error("broken again")
	if got := reg.Value("log_records_total", "warn"); got != 1 {
		t.Errorf("warn records = %v, want 1", got)
	}
	if got := reg.Value("log_records_total", "error"); got != 2 {
		t.Errorf("error records = %v, want 2", got)
	}
	if got := reg.Value("log_records_total", "info"); got != 0 {
		t.Errorf("info records = %v, want 0", got)
	}
}

// TestSlowScrapeAllowsUpdates stops the reader in the middle of a large
// metric. A request must still be able to update that metric.
func TestSlowScrapeAllowsUpdates(t *testing.T) {
	t.Parallel()
	reg := metrics.New()
	c := reg.Counter("active_total", "Test.", "route")
	c.Inc(strings.Repeat("x", 8192))
	reader, writer := io.Pipe()
	defer func() { _ = reader.Close() }()
	done := make(chan error, 1)
	go func() {
		done <- reg.WriteText(writer)
		_ = writer.Close()
	}()
	if _, err := reader.Read(make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	updated := make(chan struct{})
	go func() {
		c.Inc("other")
		close(updated)
	}()
	select {
	case <-updated:
	case <-time.After(2 * time.Second):
		t.Fatal("the collector blocked a counter update")
	}
	if _, err := io.Copy(io.Discard, reader); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
