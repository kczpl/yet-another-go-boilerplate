// Package logging builds the one shared slog.Logger and makes it
// context-aware: attributes stored with WithAttrs (request_id, user_id)
// reach every record that a *Context method logs. On request paths, log
// with the *Context methods, never with plain Info/Error.
//
// The records follow one schema, so a person, a collector, and an agent
// can filter them with the same keys. .agents/rules/observability.md
// lists the keys.
package logging

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"runtime/debug"
	"slices"
	"time"
)

// Format selects the record encoding.
type Format int

const (
	// JSON is the format for log collectors and agents. Use it outside
	// development.
	JSON Format = iota
	// Text is the format for a developer terminal.
	Text
)

// New builds the application logger. This is the only constructor of a
// logger. Everything else receives it as a parameter. New also writes
// each record as one JSON line to each of copies (LOG_FILE), so an agent
// can read the logs of a process that runs in a terminal.
func New(w io.Writer, level slog.Level, format Format, copies ...io.Writer) *slog.Logger {
	opts := &slog.HandlerOptions{Level: level}
	var handler slog.Handler
	if format == Text {
		handler = slog.NewTextHandler(w, opts)
	} else {
		handler = slog.NewJSONHandler(w, opts)
	}
	if len(copies) > 0 {
		handlers := []slog.Handler{handler}
		for _, c := range copies {
			handlers = append(handlers, slog.NewJSONHandler(c, opts))
		}
		handler = slog.NewMultiHandler(handlers...)
	}
	return slog.New(contextHandler{handler})
}

// ErrorType classifies failures without formatting messages that may
// contain input, credentials or job payloads.
func ErrorType(err error) string {
	switch {
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline_exceeded"
	}
	for {
		cause := errors.Unwrap(err)
		if cause == nil {
			return fmt.Sprintf("%T", err)
		}
		err = cause
	}
}

// Millis converts d to milliseconds with microsecond precision. Log every
// duration with it under a key that ends in _ms, so each duration in the
// logs has the same unit and type.
func Millis(d time.Duration) float64 {
	return float64(d.Microseconds()) / 1000
}

// Version returns the version of the binary: the VCS revision (with
// "-dirty" for uncommitted changes) or the module version. It returns
// "devel" when the build has no version, for example a Docker build
// without the .git directory.
func Version() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "devel"
	}
	var revision, modified string
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			revision = s.Value
		case "vcs.modified":
			modified = s.Value
		}
	}
	switch {
	case revision != "" && modified == "true":
		return revision[:min(12, len(revision))] + "-dirty"
	case revision != "":
		return revision[:min(12, len(revision))]
	case info.Main.Version != "" && info.Main.Version != "(devel)":
		return info.Main.Version
	default:
		return "devel"
	}
}

type attrsKey struct{}

// WithAttrs returns a context that adds attrs to every record that is
// logged with it. Attrs accumulate across calls. When ctx carries Stats,
// the summary record of the request or the job also gets attrs, for
// example the user_id that a middleware adds after the request log
// started.
func WithAttrs(ctx context.Context, attrs ...slog.Attr) context.Context {
	existing, _ := ctx.Value(attrsKey{}).([]slog.Attr)
	// Copy on write: sibling requests can share the parent slice. Never
	// append into its spare capacity.
	merged := append(slices.Clip(existing), attrs...)
	StatsFrom(ctx).addAttrs(attrs)
	return context.WithValue(ctx, attrsKey{}, merged)
}

// contextHandler adds the context's attributes to each record.
type contextHandler struct {
	slog.Handler
}

func (h contextHandler) Handle(ctx context.Context, r slog.Record) error {
	if attrs, ok := ctx.Value(attrsKey{}).([]slog.Attr); ok {
		r.AddAttrs(attrs...)
	}
	return h.Handler.Handle(ctx, r)
}

func (h contextHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return contextHandler{h.Handler.WithAttrs(attrs)}
}

func (h contextHandler) WithGroup(name string) slog.Handler {
	return contextHandler{h.Handler.WithGroup(name)}
}
