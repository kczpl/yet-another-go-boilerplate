package app_test

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kczpl/yet-another-go-boilerplate/internal/app"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/database"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/metrics"
)

// The performance budgets show what this project optimizes: the latency
// of the main pages, the queries per request, the memory, and the size of
// the binary and the assets. perf/budgets.json sets a ceiling for each
// value. A value above its ceiling fails the run. perf/baseline.json
// keeps the accepted values, so the report shows the impact of a change.
// Run it with `just budget`; accept new values with `just budget-accept`.
// See .agents/rules/observability.md "Performance Budgets".
const (
	perfDir = "../../perf"
	// seededNotes is the size of the notes list. The list pages must stay
	// fast with many rows: the keyset query reads one page by an index.
	seededNotes = 10_000
	// The run sends warmupRequests unmeasured requests and then
	// measuredRequests measured requests for each scenario.
	warmupRequests   = 20
	measuredRequests = 300
	// defaultTolerance is the growth over the baseline that the report
	// marks as a regression. The run still passes below the ceiling.
	defaultTolerance = 0.25
)

type budget struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Unit      string   `json:"unit"`
	Ceiling   float64  `json:"ceiling"`
	Tolerance *float64 `json:"tolerance,omitempty"`
}

type budgetFile struct {
	Budgets []budget `json:"budgets"`
}

// scenario is one kind of request that the run repeats.
type scenario struct {
	id      string
	request func() *http.Request
}

func TestPerformanceBudgets(t *testing.T) {
	if os.Getenv("PERF_BUDGETS") != "1" {
		t.Skip("set PERF_BUDGETS=1 or run just budget: the race detector of just test distorts the values")
	}
	var logs logSink
	reg := metrics.New()
	c := newObservedClient(t, &logs, reg, app.Models{})
	c.register("perf@example.com", "Perf", "s3cret-pass")
	deepCursor := seedNotes(t, c.db, "perf@example.com")
	_ = logs.records(t)
	warningsBefore := warnings(reg)
	slowBefore := reg.Value("db_slow_queries_total")

	results := map[string]float64{}
	for _, s := range []scenario{
		{"dashboard", func() *http.Request { return newRequest(http.MethodGet, "/me", nil) }},
		{"notes_first_page", func() *http.Request { return newRequest(http.MethodGet, "/notes", nil) }},
		{"notes_deep_page", func() *http.Request {
			return newRequest(http.MethodGet, "/notes?after="+url.QueryEscape(deepCursor), nil)
		}},
		{"note_create", func() *http.Request {
			req := newRequest(http.MethodPost, "/notes", url.Values{"text": {"A note from the performance run."}})
			req.Header.Set("HX-Request", "true")
			return req
		}},
	} {
		measureScenario(t, c, &logs, s, results)
	}

	results["db.slow_queries"] = reg.Value("db_slow_queries_total") - slowBefore
	results["logs.warnings_and_errors"] = warnings(reg) - warningsBefore
	runtime.GC()
	results["process.heap_live_mib"] = reg.Value("go_heap_live_bytes") / (1 << 20)
	results["build.binary_mib"] = binarySize(t) / (1 << 20)
	results["static.assets_kib"] = staticSize(t) / (1 << 10)

	checkBudgets(t, results)
}

// measureScenario sends the requests of s and stores the p95 latency, the
// database queries per request, and the allocated memory per request. It
// also keeps the largest database time of one request across all
// scenarios. The query values come from the request records of the log,
// the same records that an agent reads.
func measureScenario(t *testing.T, c *client, logs *logSink, s scenario, results map[string]float64) {
	t.Helper()
	for range warmupRequests {
		sendOK(t, c, s)
	}
	_ = logs.records(t)

	latencies := make([]time.Duration, 0, measuredRequests)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for range measuredRequests {
		start := time.Now()
		sendOK(t, c, s)
		latencies = append(latencies, time.Since(start))
	}
	runtime.ReadMemStats(&after)

	var maxQueries, maxDBTime float64
	var summaries int
	for _, rec := range logs.records(t) {
		if rec["msg"] != "request" && rec["msg"] != "slow request" {
			continue
		}
		summaries++
		queries, ok := rec["db_queries"].(float64)
		dbTime, timed := rec["db_ms"].(float64)
		if !ok || !timed || queries < 1 {
			t.Fatalf("%s: missing query statistics in %v", s.id, rec)
		}
		maxQueries = max(maxQueries, queries)
		maxDBTime = max(maxDBTime, dbTime)
	}
	if summaries != measuredRequests {
		t.Fatalf("%s: got %d request records, want %d", s.id, summaries, measuredRequests)
	}
	results[s.id+".p95_ms"] = percentile(latencies, 0.95)
	results[s.id+".db_queries"] = maxQueries
	results["db.request_ms_max"] = max(results["db.request_ms_max"], maxDBTime)
	results[s.id+".alloc_kib"] = float64(after.TotalAlloc-before.TotalAlloc) / measuredRequests / (1 << 10)
}

func sendOK(t *testing.T, c *client, s scenario) {
	t.Helper()
	rec := c.send(s.request())
	if rec.Code != http.StatusOK {
		t.Fatalf("%s: status %d", s.id, rec.Code)
	}
}

// percentile returns the p quantile of ds in milliseconds.
func percentile(ds []time.Duration, p float64) float64 {
	sorted := slices.Clone(ds)
	slices.Sort(sorted)
	i := int(math.Ceil(p*float64(len(sorted)))) - 1
	return float64(sorted[max(i, 0)].Microseconds()) / 1000
}

// seedNotes inserts seededNotes notes for the user and returns the cursor
// of row 9,000, so the run can measure a deep page. SQLite has no
// generate_series, so a recursive CTE counts the rows. The ids have the
// form of a UUID, because the cursor of the HTTP layer checks it.
func seedNotes(t *testing.T, db *sql.DB, email string) string {
	t.Helper()
	_, err := db.ExecContext(t.Context(), `
		WITH RECURSIVE seq(g) AS (SELECT 1 UNION ALL SELECT g + 1 FROM seq WHERE g < @count)
		INSERT INTO notes (id, user_id, text, created_at)
		SELECT printf('%08x-0000-7000-8000-%012x', g, g), u.id, 'Seeded note ' || g,
		       strftime('%Y-%m-%dT%H:%M:%fZ', 'now', '-' || g || ' seconds')
		FROM users u, seq
		WHERE u.email = @email`, sql.Named("count", seededNotes), sql.Named("email", email))
	if err != nil {
		t.Fatalf("seeding notes: %v", err)
	}
	var createdAt time.Time
	var id string
	err = db.QueryRowContext(t.Context(), `
		SELECT n.created_at, n.id FROM notes n JOIN users u ON u.id = n.user_id
		WHERE u.email = @email
		ORDER BY n.created_at DESC, n.id DESC
		LIMIT 1 OFFSET 9000`, sql.Named("email", email)).Scan(database.ScanTime(&createdAt), &id)
	if err != nil {
		t.Fatalf("reading the deep cursor: %v", err)
	}
	return createdAt.UTC().Format(time.RFC3339Nano) + "_" + id
}

// binarySize builds the production binary as the Dockerfile does and
// returns its size in bytes.
func binarySize(t *testing.T) float64 {
	t.Helper()
	out := filepath.Join(t.TempDir(), "api")
	cmd := exec.CommandContext(t.Context(), "go", "build", "-trimpath", "-ldflags=-s -w", "-o", out, "../../cmd/api")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("building the binary: %v\n%s", err, output)
	}
	info, err := os.Stat(out)
	if err != nil {
		t.Fatalf("reading the binary size: %v", err)
	}
	return float64(info.Size())
}

// staticSize returns the size in bytes of all static assets: the first
// visit downloads them.
func staticSize(t *testing.T) float64 {
	t.Helper()
	var total int64
	err := filepath.WalkDir("../platform/web/static", func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		total += info.Size()
		return nil
	})
	if err != nil {
		t.Fatalf("reading the static assets: %v", err)
	}
	return float64(total)
}

// checkBudgets compares results with the ceilings and the baseline,
// writes perf/results.json and perf/report.md, and fails on a value above
// its ceiling, on a value without a budget, and on a budget without a
// value.
func checkBudgets(t *testing.T, results map[string]float64) {
	t.Helper()
	var budgets budgetFile
	readJSON(t, filepath.Join(perfDir, "budgets.json"), &budgets)
	baseline := map[string]float64{}
	if err := readJSONFile(filepath.Join(perfDir, "baseline.json"), &baseline); err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("reading the baseline: %v", err)
	}

	var report strings.Builder
	report.WriteString("## Performance budgets\n\n")
	report.WriteString("| Metric | Baseline | This run | Impact | Ceiling | |\n|---|--:|--:|--:|--:|:-:|\n")
	var failures []string
	known := map[string]bool{}
	for _, b := range budgets.Budgets {
		known[b.ID] = true
		value, ok := results[b.ID]
		if !ok {
			failures = append(failures, b.ID+": the run does not measure this budget")
			continue
		}
		mark := "✅"
		base, hasBase := baseline[b.ID]
		tolerance := defaultTolerance
		if b.Tolerance != nil {
			tolerance = *b.Tolerance
		}
		switch {
		case value > b.Ceiling:
			mark = "❌"
			failures = append(failures, fmt.Sprintf("%s: %s is above the ceiling %s", b.ID, format(value, b.Unit), format(b.Ceiling, b.Unit)))
		case hasBase && value > base*(1+tolerance) && value > base:
			mark = "⚠️"
		}
		fmt.Fprintf(&report, "| %s | %s | %s | %s | %s | %s |\n",
			b.Title, baselineText(base, hasBase, b.Unit), format(value, b.Unit), impact(value, base, hasBase, b.Unit), format(b.Ceiling, b.Unit), mark)
	}
	for id := range results {
		if !known[id] {
			failures = append(failures, id+": the run measures this value, but perf/budgets.json has no budget for it")
		}
	}
	slices.Sort(failures)
	report.WriteString("\n✅ within the ceiling · ⚠️ more than the tolerance above the baseline · ❌ above the ceiling\n")
	if len(failures) > 0 {
		report.WriteString("\n**Failures**\n\n- " + strings.Join(failures, "\n- ") + "\n")
	}

	writeFile(t, filepath.Join(perfDir, "report.md"), []byte(report.String()))
	resultJSON, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		t.Fatalf("encoding the results: %v", err)
	}
	writeFile(t, filepath.Join(perfDir, "results.json"), append(resultJSON, '\n'))
	t.Log("\n" + report.String())
	if len(failures) > 0 {
		t.Fatalf("the performance budgets failed:\n%s", strings.Join(failures, "\n"))
	}
}

func readJSON(t *testing.T, path string, v any) {
	t.Helper()
	if err := readJSONFile(path, v); err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
}

func readJSONFile(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

func writeFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("writing %s: %v", path, err)
	}
}

// format prints v with its unit: whole numbers for counts, decimals for
// measurements.
func format(v float64, unit string) string {
	switch unit {
	case "", "queries", "records":
		return fmt.Sprintf("%.0f", v)
	case "ms":
		return fmt.Sprintf("%.2f ms", v)
	default:
		return fmt.Sprintf("%.1f %s", v, unit)
	}
}

func baselineText(base float64, ok bool, unit string) string {
	if !ok {
		return "—"
	}
	return format(base, unit)
}

func impact(value, base float64, ok bool, unit string) string {
	if !ok {
		return "new"
	}
	diff := value - base
	if format(math.Abs(diff), unit) == format(0, unit) {
		return format(0, unit)
	}
	sign := "+"
	if diff < 0 {
		sign = "−"
	}
	text := sign + strings.TrimPrefix(format(math.Abs(diff), unit), "-")
	if base != 0 {
		text += fmt.Sprintf(" (%s%.1f%%)", sign, math.Abs(diff)/base*100)
	}
	return text
}
