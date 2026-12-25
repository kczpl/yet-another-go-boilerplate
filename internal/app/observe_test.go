package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/llm"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/logging"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/metrics"
)

type testLLM struct {
	delay time.Duration
	err   error
}

func (m testLLM) Stream(_ context.Context, _ llm.Request, onText func(string) error) (llm.Response, error) {
	time.Sleep(m.delay)
	resp := llm.Response{Text: "private answer", Usage: llm.Usage{InputTokens: 7, OutputTokens: 3}}
	if err := onText(resp.Text); err != nil {
		return resp, err
	}
	return resp, m.err
}

func TestModelObservation(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		outcome string
		err     error
	}{
		{"ok", nil},
		{"timeout", fmt.Errorf("provider: %w", context.DeadlineExceeded)},
		{"canceled", fmt.Errorf("provider: %w", context.Canceled)},
		{"error", errors.New("private error")},
	} {
		t.Run(tt.outcome, func(t *testing.T) {
			var logs strings.Builder
			logger := logging.New(&logs, slog.LevelInfo, logging.JSON)
			reg := metrics.New()
			m := observeModels(Models{LLM: testLLM{err: tt.err}}, logger, reg)
			req := llm.Request{Model: "fake/echo", System: "private prompt"}
			var text string
			resp, err := m.LLM.Stream(t.Context(), req, func(chunk string) error {
				text += chunk
				return nil
			})
			if !errors.Is(err, tt.err) || text != "private answer" || resp.Text != text {
				t.Fatalf("unexpected stream result: %v, %v", resp, err)
			}
			var record struct{ Msg, Outcome string }
			if err := json.Unmarshal([]byte(logs.String()), &record); err != nil {
				t.Fatalf("expected one log record: %v", err)
			}
			if record.Msg != "model call" || record.Outcome != tt.outcome || strings.Contains(logs.String(), "private") {
				t.Error("model log has an invalid outcome or contains private data")
			}
			if reg.Value("model_calls_total", "llm", req.Model, tt.outcome) != 1 ||
				reg.Value("model_call_duration_seconds", "llm", req.Model) != 1 ||
				reg.Value("model_tokens_total", req.Model, "input") != 7 ||
				reg.Value("model_tokens_total", req.Model, "output") != 3 {
				t.Error("expected one call, one duration and the reported token counts")
			}
		})
	}
}

func TestSlowModelBuckets(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		reg := metrics.New()
		logger := slog.New(slog.DiscardHandler)
		m := observeModels(Models{LLM: testLLM{delay: 11 * time.Second}}, logger, reg)
		if _, err := llm.Generate(t.Context(), m.LLM, llm.Request{Model: "fake/echo"}); err != nil {
			t.Fatal(err)
		}
		var scrape strings.Builder
		if err := reg.WriteText(&scrape); err != nil {
			t.Fatal(err)
		}
		for bound, count := range map[int]int{10: 0, 15: 1, 30: 1, 60: 1, 90: 1, 120: 1} {
			line := fmt.Sprintf(`model_call_duration_seconds_bucket{kind="llm",model="fake/echo",le="%d"} %d`+"\n", bound, count)
			if !strings.Contains(scrape.String(), line) {
				t.Errorf("missing %s", line)
			}
		}
	})
}
