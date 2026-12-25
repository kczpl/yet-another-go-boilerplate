package app_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/kczpl/yet-another-go-boilerplate/internal/app"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/metrics"
)

// logSink keeps the JSON log lines of a test. A handler can log from
// another goroutine, so the writes take a lock.
type logSink struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *logSink) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

// records parses the lines and empties the sink.
func (s *logSink) records(t *testing.T) []map[string]any {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []map[string]any
	sc := bufio.NewScanner(&s.buf)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		var rec map[string]any
		if err := json.Unmarshal(sc.Bytes(), &rec); err != nil {
			t.Fatalf("a log line is not JSON: %q: %v", sc.Text(), err)
		}
		out = append(out, rec)
	}
	if err := sc.Err(); err != nil {
		t.Fatalf("reading log records: %v", err)
	}
	s.buf.Reset()
	return out
}

// findRecord returns the first record with msg and the given fields.
func findRecord(records []map[string]any, msg string, fields map[string]any) map[string]any {
	for _, rec := range records {
		if rec["msg"] != msg {
			continue
		}
		match := true
		for k, v := range fields {
			if rec[k] != v {
				match = false
			}
		}
		if match {
			return rec
		}
	}
	return nil
}

// TestLogsFollowTheSchema checks the records that an agent reads to see
// what the app does: the request record with the route, the user, and the
// queries, and the record of a model call.
func TestLogsFollowTheSchema(t *testing.T) {
	t.Parallel()
	var logs logSink
	reg := metrics.New()
	c := newObservedClient(t, &logs, reg, app.Models{})
	c.register("ada@example.com", "Ada", "s3cret-pass")
	_ = logs.records(t)
	// The login hashes a password on purpose. Under the race detector, it
	// can take more than a second and write a "slow request" warning.
	before := warnings(reg)

	wantStatus(t, c.get("/notes"), http.StatusOK)
	wantStatus(t, c.htmxPost("/triage", url.Values{"message": {"The invoice is wrong."}}), http.StatusOK)
	records := logs.records(t)

	notes := findRecord(records, "request", map[string]any{"route": "GET /notes"})
	if notes == nil {
		t.Fatalf("no request record for GET /notes: %v", records)
	}
	if id, _ := notes["user_id"].(string); id == "" {
		t.Errorf("the request record has no user_id: %v", notes)
	}
	if q, _ := notes["db_queries"].(float64); q < 2 {
		t.Errorf("db_queries = %v, want the session query and the list query", notes["db_queries"])
	}
	for _, key := range []string{"request_id", "duration_ms", "db_ms", "bytes", "status"} {
		if _, ok := notes[key]; !ok {
			t.Errorf("the request record has no %s: %v", key, notes)
		}
	}

	call := findRecord(records, "model call", map[string]any{"kind": "systemone", "model": "fake/uniform", "outcome": "ok"})
	if call == nil {
		t.Fatalf("no model call record: %v", records)
	}
	if call["request_id"] == nil || call["user_id"] == nil {
		t.Errorf("the model call record has no request_id or user_id: %v", call)
	}
	if strings.Contains(logsText(records), "The invoice is wrong.") {
		t.Error("the log contains the message of the user")
	}

	if got := reg.Value("http_requests_total", "GET /notes", "200"); got != 1 {
		t.Errorf("http_requests_total{GET /notes,200} = %v, want 1", got)
	}
	if got := reg.Value("model_calls_total", "systemone", "fake/uniform", "ok"); got != 1 {
		t.Errorf("model_calls_total = %v, want 1", got)
	}
	if got := warnings(reg) - before; got != 0 {
		t.Errorf("a normal flow wrote %v warnings or errors: %v", got, records)
	}
}

// TestRequestRecordsNameTheRoute checks the route of the requests that no
// feature handles. An agent must see the difference between an unknown
// page and a request that a middleware stopped.
func TestRequestRecordsNameTheRoute(t *testing.T) {
	t.Parallel()
	var logs logSink
	reg := metrics.New()
	c := newObservedClient(t, &logs, reg, app.Models{})

	wantStatus(t, c.get("/static/style.css"), http.StatusOK)
	wantStatus(t, c.get("/does-not-exist"), http.StatusNotFound)
	req := newRequest(http.MethodPost, "/notes", url.Values{"text": {"x"}})
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	wantStatus(t, c.send(req), http.StatusForbidden)
	records := logs.records(t)

	tests := []struct {
		path   string
		status float64
		route  string
	}{
		{"/static/style.css", 200, "GET /static/"},
		{"/does-not-exist", 404, "/"},
		{"/notes", 403, "unmatched"},
	}
	for _, tt := range tests {
		rec := findRecord(records, "request", map[string]any{"path": tt.path, "status": tt.status})
		if rec == nil {
			t.Errorf("no request record for %s: %v", tt.path, records)
			continue
		}
		if rec["route"] != tt.route {
			t.Errorf("%s: route = %v, want %q", tt.path, rec["route"], tt.route)
		}
	}
	if got := reg.Value("http_requests_total", "unmatched", "403"); got != 1 {
		t.Errorf("http_requests_total{unmatched,403} = %v, want 1", got)
	}
}

// TestErrorsAreNeverSilent checks that a failed request writes an ERROR
// record with its request id and counts it, while the client gets only
// the opaque page.
func TestErrorsAreNeverSilent(t *testing.T) {
	t.Parallel()
	var logs logSink
	reg := metrics.New()
	c := newObservedClient(t, &logs, reg, app.Models{SystemOne: brokenModel{}})
	c.register("ada@example.com", "Ada", "s3cret-pass")
	_ = logs.records(t)
	errorsBefore := reg.Value("log_records_total", "error")

	rec := c.postForm("/triage", url.Values{"message": {"hello"}})
	wantStatus(t, rec, http.StatusInternalServerError)
	records := logs.records(t)

	failure := findRecord(records, "request error", map[string]any{"level": "ERROR", "status": 500.0})
	if failure == nil {
		t.Fatalf("no ERROR record for the failed request: %v", records)
	}
	if failure["request_id"] != rec.Header().Get("X-Request-ID") {
		t.Errorf("request_id = %v, want the X-Request-ID of the response %q", failure["request_id"], rec.Header().Get("X-Request-ID"))
	}
	if findRecord(records, "model call", map[string]any{"outcome": "error"}) == nil {
		t.Errorf("no model call record with the outcome error: %v", records)
	}
	if got := reg.Value("model_calls_total", "systemone", "fake/uniform", "error"); got != 1 {
		t.Errorf("failed model calls = %v, want 1", got)
	}
	if got := reg.Value("log_records_total", "error") - errorsBefore; got != 1 {
		t.Errorf("log_records_total{error} = %v, want 1", got)
	}
	if got := reg.Value("http_requests_total", "POST /triage", "500"); got != 1 {
		t.Errorf("http_requests_total{POST /triage,500} = %v, want 1", got)
	}
}

// warnings returns the number of WARN and ERROR records so far.
func warnings(reg *metrics.Registry) float64 {
	return reg.Value("log_records_total", "warn") + reg.Value("log_records_total", "error")
}

func logsText(records []map[string]any) string {
	b, _ := json.Marshal(records)
	return string(b)
}
