package web

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/logging"
)

//go:embed error.html
var errorFS embed.FS

// errorTmpl renders the shared error page inside the layout.
var errorTmpl = MustPage(errorFS, "error.html")

// HTTPError is an error with an HTTP status. Msg is safe to send to the
// client. Err is the internal cause. Logs show only its type.
type HTTPError struct {
	Status int
	Msg    string
	Err    error
}

// Error returns the message and, when it exists, the internal cause.
func (e *HTTPError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %v", e.Msg, e.Err)
	}
	return e.Msg
}

// Unwrap returns the internal cause.
func (e *HTTPError) Unwrap() error { return e.Err }

// BadRequest builds a 400 with a client-safe message.
func BadRequest(msg string) *HTTPError {
	return &HTTPError{Status: http.StatusBadRequest, Msg: msg}
}

// NotFound builds a 404 with a client-safe message.
func NotFound(msg string) *HTTPError {
	return &HTTPError{Status: http.StatusNotFound, Msg: msg}
}

// TooManyRequests builds a 429 with a client-safe message.
func TooManyRequests(msg string) *HTTPError {
	return &HTTPError{Status: http.StatusTooManyRequests, Msg: msg}
}

// HandlerE is a handler that returns its error instead of writing the error
// response itself. Wrap it with E.
type HandlerE func(w http.ResponseWriter, r *http.Request) error

// E adapts a HandlerE to http.Handler. A returned error goes through
// RespondError, so every endpoint fails in the same format. When the
// handler already started the response (for example an event stream), the
// status is gone. E then only logs the error.
func E(logger *slog.Logger, h HandlerE) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		err := h(rec, r)
		switch {
		case err == nil:
		case !rec.wroteHeader:
			RespondError(logger, rec, r, err)
		case r.Context().Err() != nil:
			// The client closed the connection. This is normal for a
			// stream, so it is not an error.
			logger.InfoContext(r.Context(), "client left before the response ended",
				"method", r.Method, "error_type", logging.ErrorType(err))
		default:
			logger.ErrorContext(r.Context(), "error after response start",
				"method", r.Method, "status", rec.status, "error_type", logging.ErrorType(err))
		}
	})
}

// RespondError writes the unified error response. An *HTTPError keeps its
// status and message; every other error becomes an opaque 500. JSON clients
// (Accept: application/json) get a JSON envelope. Everyone else gets the
// shared error page. Only Msg reaches the client.
func RespondError(logger *slog.Logger, w http.ResponseWriter, r *http.Request, err error) {
	httpErr, ok := errors.AsType[*HTTPError](err)
	if !ok {
		httpErr = &HTTPError{Status: http.StatusInternalServerError, Err: err}
	}
	msg := httpErr.Msg
	if msg == "" {
		msg = strings.ToLower(http.StatusText(httpErr.Status))
	}

	// A plain 4xx is normal traffic, and the request log already shows its
	// status. Log only server faults and errors with an internal cause.
	if httpErr.Status >= 500 || httpErr.Err != nil {
		logger.ErrorContext(r.Context(), "request error",
			"method", r.Method,
			"status", httpErr.Status,
			"error_type", logging.ErrorType(err),
		)
	}

	if strings.Contains(r.Header.Get("Accept"), "application/json") {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(httpErr.Status)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]any{"status": httpErr.Status, "message": msg},
		})
		return
	}
	renderErr := RenderPage(w, httpErr.Status, errorTmpl, errorData{
		Title:      http.StatusText(httpErr.Status),
		Status:     httpErr.Status,
		StatusText: http.StatusText(httpErr.Status),
		Msg:        msg,
	})
	if renderErr != nil {
		// The error page itself did not render. Fall back to plain text,
		// so the client still gets the right status.
		logger.ErrorContext(r.Context(), "rendering error page", "error_type", logging.ErrorType(renderErr))
		http.Error(w, msg, httpErr.Status)
	}
}

type errorData struct {
	Page
	Status     int
	StatusText string
	Msg        string
}
