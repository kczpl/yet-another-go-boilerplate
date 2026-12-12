// Package metrics keeps the counters, the gauges, and the histograms of
// one process in memory. It writes them in the Prometheus text format, so
// each common collector can read them, and a person or an agent can read
// them with curl. It uses only the standard library.
//
// A nil *Registry is valid: it discards every value. Tests that do not
// check metrics pass nil.
package metrics

import (
	"bytes"
	"fmt"
	"io"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

type kind string

const (
	kindCounter   kind = "counter"
	kindGauge     kind = "gauge"
	kindHistogram kind = "histogram"
)

// DurationBuckets returns the upper bounds in seconds of a histogram of
// durations: from 1 ms to 10 s.
func DurationBuckets() []float64 {
	return []float64{0.001, 0.0025, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}
}

// Registry holds the metrics of one process.
type Registry struct {
	mu       sync.Mutex
	families map[string]*family
	started  time.Time
}

// New returns a registry with the runtime metrics of the process: the
// goroutines, the memory, the garbage collector, and the uptime.
func New() *Registry {
	r := &Registry{families: map[string]*family{}, started: time.Now()}
	registerRuntime(r)
	return r
}

type family struct {
	name    string
	help    string
	kind    kind
	labels  []string
	buckets []float64
	fn      func() float64

	mu     sync.Mutex
	series map[string]*series
}

type series struct {
	values []string
	value  float64
	counts []uint64
	sum    float64
	count  uint64
}

// add registers a family. A second family with the same name is a bug in
// the wiring, so add panics at startup.
func (r *Registry) add(f *family) *family {
	if r == nil {
		return nil
	}
	f.series = map[string]*series{}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.families[f.name]; ok {
		panic("metrics: duplicate metric " + f.name)
	}
	r.families[f.name] = f
	return f
}

// get returns the series of the label values. A wrong number of values
// is a bug that each test of the caller finds, so get panics.
func (f *family) get(values []string) *series {
	if len(values) != len(f.labels) {
		panic(fmt.Sprintf("metrics: %s wants %d label values, got %d", f.name, len(f.labels), len(values)))
	}
	key := strings.Join(values, "\xff")
	s, ok := f.series[key]
	if !ok {
		s = &series{values: slices.Clone(values)}
		if f.kind == kindHistogram {
			s.counts = make([]uint64, len(f.buckets))
		}
		f.series[key] = s
	}
	return s
}

// Counter is a value that only goes up, for example a number of requests.
type Counter struct{ f *family }

// Counter registers a counter. Keep the label values few: a route
// pattern, not a path; a status code, not an id.
func (r *Registry) Counter(name, help string, labels ...string) *Counter {
	return &Counter{r.add(&family{name: name, help: help, kind: kindCounter, labels: labels})}
}

// Add adds v to the series of the label values.
func (c *Counter) Add(v float64, values ...string) {
	if c == nil || c.f == nil {
		return
	}
	c.f.mu.Lock()
	defer c.f.mu.Unlock()
	c.f.get(values).value += v
}

// Inc adds 1 to the series of the label values.
func (c *Counter) Inc(values ...string) { c.Add(1, values...) }

// Gauge is a value that goes up and down, for example a number of
// connections.
type Gauge struct{ f *family }

// Gauge registers a gauge.
func (r *Registry) Gauge(name, help string, labels ...string) *Gauge {
	return &Gauge{r.add(&family{name: name, help: help, kind: kindGauge, labels: labels})}
}

// Set sets the series of the label values to v.
func (g *Gauge) Set(v float64, values ...string) {
	if g == nil || g.f == nil {
		return
	}
	g.f.mu.Lock()
	defer g.f.mu.Unlock()
	g.f.get(values).value = v
}

// Histogram counts observations in buckets, for example the durations of
// requests. A collector computes the percentiles from the buckets.
type Histogram struct{ f *family }

// Histogram registers a histogram with the upper bounds of its buckets in
// ascending order. Use DurationBuckets() for durations in seconds.
func (r *Registry) Histogram(name, help string, buckets []float64, labels ...string) *Histogram {
	return &Histogram{r.add(&family{name: name, help: help, kind: kindHistogram, labels: labels, buckets: slices.Clone(buckets)})}
}

// Observe adds v to the series of the label values.
func (h *Histogram) Observe(v float64, values ...string) {
	if h == nil || h.f == nil {
		return
	}
	h.f.mu.Lock()
	defer h.f.mu.Unlock()
	s := h.f.get(values)
	s.sum += v
	s.count++
	if i, _ := slices.BinarySearch(h.f.buckets, v); i < len(s.counts) {
		s.counts[i]++
	}
}

// GaugeFunc registers a gauge that calls f at each read, for example the
// size of a pool. f must be fast and safe for concurrent use.
func (r *Registry) GaugeFunc(name, help string, f func() float64) {
	r.add(&family{name: name, help: help, kind: kindGauge, fn: f})
}

// CounterFunc registers a counter that calls f at each read. f must be
// fast and safe for concurrent use.
func (r *Registry) CounterFunc(name, help string, f func() float64) {
	r.add(&family{name: name, help: help, kind: kindCounter, fn: f})
}

// Value returns the current value of one series: the value of a counter
// or a gauge, or the count of a histogram. It returns 0 for a series
// without a value. Tests and the performance budgets read metrics with it.
func (r *Registry) Value(name string, values ...string) float64 {
	if r == nil {
		return 0
	}
	r.mu.Lock()
	f, ok := r.families[name]
	r.mu.Unlock()
	if !ok {
		return 0
	}
	if f.fn != nil {
		return f.fn()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.series[strings.Join(values, "\xff")]
	switch {
	case !ok:
		return 0
	case f.kind == kindHistogram:
		return float64(s.count)
	default:
		return s.value
	}
}

// Handler serves the metrics in the Prometheus text format.
func (r *Registry) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		_ = r.WriteText(w) // The client left; there is nobody to tell.
	})
}

// WriteText writes all metrics in the Prometheus text format, sorted by
// name.
func (r *Registry) WriteText(w io.Writer) error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	families := make([]*family, 0, len(r.families))
	for _, f := range r.families {
		families = append(families, f)
	}
	r.mu.Unlock()
	slices.SortFunc(families, func(a, b *family) int { return strings.Compare(a.name, b.name) })

	// A slow collector must never hold a lock that a request needs.
	var buf bytes.Buffer
	for _, f := range families {
		f.write(&buf)
		if _, err := buf.WriteTo(w); err != nil {
			return err
		}
	}
	return nil
}

func (f *family) write(w *bytes.Buffer) {
	fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s %s\n", f.name, f.help, f.name, f.kind)
	if f.fn != nil {
		fmt.Fprintf(w, "%s %s\n", f.name, formatFloat(f.fn()))
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	keys := make([]string, 0, len(f.series))
	for k := range f.series {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		s := f.series[k]
		if f.kind == kindHistogram {
			f.writeHistogram(w, s)
			continue
		}
		fmt.Fprintf(w, "%s%s %s\n", f.name, labelText(f.labels, s.values, "", ""), formatFloat(s.value))
	}
}

func (f *family) writeHistogram(w *bytes.Buffer, s *series) {
	var cumulative uint64
	for i, upper := range f.buckets {
		cumulative += s.counts[i]
		fmt.Fprintf(w, "%s_bucket%s %d\n", f.name, labelText(f.labels, s.values, "le", formatFloat(upper)), cumulative)
	}
	fmt.Fprintf(w, "%s_bucket%s %d\n", f.name, labelText(f.labels, s.values, "le", "+Inf"), s.count)
	fmt.Fprintf(w, "%s_sum%s %s\n", f.name, labelText(f.labels, s.values, "", ""), formatFloat(s.sum))
	fmt.Fprintf(w, "%s_count%s %d\n", f.name, labelText(f.labels, s.values, "", ""), s.count)
}

// labelText formats the labels of one sample. extraName adds one more
// label, for example le of a histogram bucket.
func labelText(names, values []string, extraName, extraValue string) string {
	if len(names) == 0 && extraName == "" {
		return ""
	}
	var b strings.Builder
	b.WriteByte('{')
	for i, name := range names {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(name)
		b.WriteString(`="`)
		b.WriteString(escapeLabel(values[i]))
		b.WriteByte('"')
	}
	if extraName != "" {
		if len(names) > 0 {
			b.WriteByte(',')
		}
		b.WriteString(extraName + `="` + extraValue + `"`)
	}
	b.WriteByte('}')
	return b.String()
}

// escapeLabel escapes a label value as the text format requires.
func escapeLabel(v string) string {
	if !strings.ContainsAny(v, "\\\"\n") {
		return v
	}
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(v)
}

func formatFloat(v float64) string {
	switch {
	case math.IsInf(v, 1):
		return "+Inf"
	case math.IsInf(v, -1):
		return "-Inf"
	default:
		return strconv.FormatFloat(v, 'g', -1, 64)
	}
}
