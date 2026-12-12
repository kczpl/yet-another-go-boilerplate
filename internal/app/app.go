// Package app assembles the HTTP handler from all features. It is a
// package, not code in main, so tests build the same handler that
// production runs.
package app

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/kczpl/yet-another-go-boilerplate/internal/auth"
	"github.com/kczpl/yet-another-go-boilerplate/internal/chat"
	"github.com/kczpl/yet-another-go-boilerplate/internal/note"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/config"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/database"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/metrics"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/web"
	"github.com/kczpl/yet-another-go-boilerplate/internal/triage"
	"github.com/kczpl/yet-another-go-boilerplate/internal/user"
)

const sessionTTL = 7 * 24 * time.Hour

// A client can try 10 logins at once and after that one login every 20
// seconds (180 per hour). A person who mistypes a password does not reach
// the limit. A password guesser gets only a few thousand tries per day.
const (
	loginBurst    = 10
	loginInterval = 20 * time.Second
)

// Each chat question is a paid model call. A client can ask 5 questions at
// once and after that one question every 10 seconds (360 per hour).
const (
	chatBurst    = 5
	chatInterval = 10 * time.Second
)

// Each triage is a paid model call too. A System One call is short and
// cheap, so the limit is higher: 10 at once, then one every 5 seconds.
const (
	triageBurst    = 10
	triageInterval = 5 * time.Second
)

// maxRequestBytes caps every request body. The largest legitimate body in
// this app is a small HTML form; 1 MiB leaves generous room.
const maxRequestBytes = 1 << 20

// New wires every feature and returns the complete HTTP handler. This is
// the only wiring point: register a new feature here — construct its
// service, then call its Routes below. models serves the model calls; in
// production it comes from NewModels. A feature gets only the providers
// that it calls (models.LLM, models.SystemOne, or both), each with its
// default model from cfg. reg gets the request metrics and the model
// metrics; a nil reg discards them.
func New(logger *slog.Logger, cfg config.Config, db *database.DB, models Models, reg *metrics.Registry) http.Handler {
	models = observeModels(models, logger, reg)
	users := user.NewService(user.NewRepo(db))
	notes := note.NewService(note.NewRepo(db))
	chats := chat.NewService(models.LLM, cfg.LLMModel)
	triages := triage.NewService(models.SystemOne, cfg.SystemOneModel)
	sessions := auth.NewService(auth.NewRepo(db), sessionTTL, !cfg.Development())
	loginLimiter := web.NewRateLimiter(loginInterval, loginBurst, cfg.ClientIPHeader)
	chatLimiter := web.NewRateLimiter(chatInterval, chatBurst, cfg.ClientIPHeader)
	triageLimiter := web.NewRateLimiter(triageInterval, triageBurst, cfg.ClientIPHeader)

	// The pages mux holds every feature route. It sits behind the session
	// and CSRF middleware.
	pages := http.NewServeMux()
	auth.Routes(pages, logger, sessions)
	user.Routes(pages, logger, users, sessions, loginLimiter)
	note.Routes(pages, logger, notes)
	chat.Routes(pages, logger, chats, chatLimiter)
	triage.Routes(pages, logger, triages, triageLimiter)

	// The pattern "/" catches every request that no other route matches.
	// The unified 404 replaces the stdlib text response.
	pages.Handle("/", web.E(logger, func(w http.ResponseWriter, r *http.Request) error {
		return web.NotFound("this page does not exist")
	}))

	// Wrap the page middleware, innermost first. CrossOriginProtection
	// (stdlib) is the CSRF guard: it rejects cross-origin non-GET requests
	// by their Sec-Fetch-Site and Origin headers, so no tokens are
	// necessary. Do not remove it.
	var pageHandler = web.RecordRoute(pages)
	pageHandler = sessions.LoadIdentity(logger, pageHandler)
	pageHandler = http.NewCrossOriginProtection().Handler(pageHandler)
	pageHandler = web.PageHeaders(pageHandler)

	// The root mux keeps health probes and static assets outside the
	// session and CSRF middleware: they are anonymous GETs and must not
	// cost a database lookup.
	// RecordRoute wraps each handler of the root mux, not the mux: the
	// pattern "/" only passes the pages to their middleware. A request that
	// the middleware stops (a CSRF rejection) then has the route
	// "unmatched".
	root := http.NewServeMux()
	root.Handle("GET /livez", web.RecordRoute(handleLivez()))
	root.Handle("GET /readyz", web.RecordRoute(handleReadyz(db)))
	root.Handle("GET /static/", web.RecordRoute(web.Static()))
	root.Handle("/", pageHandler)

	// The outer middleware applies to every response, static assets and
	// error pages included.
	var handler http.Handler = root
	handler = http.MaxBytesHandler(handler, maxRequestBytes)
	// HSTS needs HTTPS. Outside development, a TLS proxy is in front of
	// the app (see security.md).
	handler = web.SecureHeaders(handler, !cfg.Development())
	handler = web.RecoverPanics(logger, handler)
	handler = web.LogRequests(logger, web.NewHTTPMetrics(reg), handler)
	return handler
}

// The probe handlers stay plain http.Handler values on purpose: probes
// expect a plain text body, and a database outage must not fill the error
// log through web.E on every probe.

// handleLivez reports that the process can serve HTTP. It does not use the
// database. An orchestrator restarts the process when this probe fails, and
// a restart does not repair a database outage.
func handleLivez() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok"))
	})
}

// handleReadyz reports that the process can serve requests: it pings the
// database. A load balancer stops sending traffic while this probe fails.
func handleReadyz(db *database.DB) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := database.Ping(ctx, db); err != nil {
			http.Error(w, "database unreachable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok"))
	})
}
