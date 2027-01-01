package app

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/llm"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/logging"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/metrics"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/systemone"
)

type modelMetrics struct {
	calls    *metrics.Counter
	duration *metrics.Histogram
	tokens   *metrics.Counter
}

// The wrappers measure calls from all features and omit the request text.
func observeModels(m Models, logger *slog.Logger, reg *metrics.Registry) Models {
	buckets := append(metrics.DurationBuckets(), 15, 30, 60, 90, 120)
	mm := &modelMetrics{
		calls:    reg.Counter("model_calls_total", "Number of model calls by kind, model, and outcome.", "kind", "model", "outcome"),
		duration: reg.Histogram("model_call_duration_seconds", "Duration of model calls by kind and model.", buckets, "kind", "model"),
		tokens:   reg.Counter("model_tokens_total", "Number of billed tokens by model and direction (input, output).", "model", "direction"),
	}
	if m.LLM != nil {
		m.LLM = observedLLM{next: m.LLM, logger: logger, m: mm}
	}
	if m.SystemOne != nil {
		m.SystemOne = observedSystemOne{next: m.SystemOne, logger: logger, m: mm}
	}
	return m
}

func outcome(err error) string {
	switch {
	case err == nil:
		return "ok"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "canceled"
	default:
		return "error"
	}
}

// The error boundary logs the type of the cause. This record includes only the outcome.
func (mm *modelMetrics) record(ctx context.Context, logger *slog.Logger, kind, model string, took time.Duration, err error, usage llm.Usage, attrs ...slog.Attr) {
	result := outcome(err)
	mm.calls.Inc(kind, model, result)
	mm.duration.Observe(took.Seconds(), kind, model)
	mm.tokens.Add(float64(usage.InputTokens), model, "input")
	mm.tokens.Add(float64(usage.OutputTokens), model, "output")
	attrs = append([]slog.Attr{
		slog.String("kind", kind),
		slog.String("model", model),
		slog.String("outcome", result),
		slog.Float64("duration_ms", logging.Millis(took)),
		slog.Int("input_tokens", usage.InputTokens),
		slog.Int("output_tokens", usage.OutputTokens),
	}, attrs...)
	logger.LogAttrs(ctx, slog.LevelInfo, "model call", attrs...)
}

type observedLLM struct {
	next   llm.Provider
	logger *slog.Logger
	m      *modelMetrics
}

func (o observedLLM) Stream(ctx context.Context, req llm.Request, onText func(string) error) (llm.Response, error) {
	start := time.Now()
	var firstText time.Duration
	resp, err := o.next.Stream(ctx, req, func(text string) error {
		if firstText == 0 {
			firstText = time.Since(start)
		}
		return onText(text)
	})
	o.m.record(ctx, o.logger, "llm", req.Model, time.Since(start), err, resp.Usage,
		slog.Float64("first_text_ms", logging.Millis(firstText)),
		slog.String("stop_reason", string(resp.StopReason)))
	return resp, err
}

type observedSystemOne struct {
	next   systemone.Provider
	logger *slog.Logger
	m      *modelMetrics
}

func (o observedSystemOne) Ask(ctx context.Context, req systemone.Request) (systemone.Response, error) {
	start := time.Now()
	resp, err := o.next.Ask(ctx, req)
	usage := llm.Usage{InputTokens: resp.Usage.InputTokens, OutputTokens: resp.Usage.OutputTokens}
	o.m.record(ctx, o.logger, "systemone", req.Model, time.Since(start), err, usage,
		slog.String("model_version", resp.Model),
		slog.Int("questions", len(req.Questions)))
	return resp, err
}
