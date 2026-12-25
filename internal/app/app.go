// Package app connects the services and builds the HTTP handler for tests and production.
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
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/metrics"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/web"
	"github.com/kczpl/yet-another-go-boilerplate/internal/triage"
	"github.com/kczpl/yet-another-go-boilerplate/internal/user"
)

const sessionTTL = 7 * 24 * time.Hour

const (
	loginBurst    = 10
	loginInterval = 20 * time.Second

	// The chat and triage limits cap the cost of model calls.
	chatBurst    = 5
	chatInterval = 10 * time.Second

	triageBurst    = 10
	triageInterval = 5 * time.Second
)

const maxRequestBytes = 1 << 20

type repositories struct {
	users    user.Repository
	notes    note.Repository
	sessions auth.Repository
	ping     func(context.Context) error
}

func newHandler(logger *slog.Logger, cfg config.Config, repos repositories, models Models, reg *metrics.Registry) http.Handler {
	models = observeModels(models, logger, reg)
	users := user.NewService(repos.users)
	notes := note.NewService(repos.notes)
	chats := chat.NewService(models.LLM, cfg.LLMModel)
	triages := triage.NewService(models.SystemOne, cfg.SystemOneModel)
	sessions := auth.NewService(repos.sessions, sessionTTL, !cfg.Development())
	loginLimiter := web.NewRateLimiter(loginInterval, loginBurst, cfg.ClientIPHeader)
	chatLimiter := web.NewRateLimiter(chatInterval, chatBurst, cfg.ClientIPHeader)
	triageLimiter := web.NewRateLimiter(triageInterval, triageBurst, cfg.ClientIPHeader)

	pages := http.NewServeMux()
	auth.Routes(pages, logger, sessions)
	user.Routes(pages, logger, users, sessions, loginLimiter)
	note.Routes(pages, logger, notes)
	chat.Routes(pages, logger, chats, chatLimiter)
	triage.Routes(pages, logger, triages, triageLimiter)

	pages.Handle("/", web.E(logger, func(w http.ResponseWriter, r *http.Request) error {
		return web.NotFound("this page does not exist")
	}))

	// Reject cross-origin requests before the session lookup.
	var pageHandler = web.RecordRoute(pages)
	pageHandler = sessions.LoadIdentity(logger, pageHandler)
	pageHandler = http.NewCrossOriginProtection().Handler(pageHandler)
	pageHandler = web.PageHeaders(pageHandler)

	// Probes and static files bypass session checks.
	// Record each route separately so a CSRF rejection stays unmatched.
	root := http.NewServeMux()
	root.Handle("GET /livez", web.RecordRoute(handleLivez()))
	root.Handle("GET /readyz", web.RecordRoute(handleReadyz(repos.ping)))
	root.Handle("GET /static/", web.RecordRoute(web.Static()))
	root.Handle("/", pageHandler)

	var handler http.Handler = root
	handler = http.MaxBytesHandler(handler, maxRequestBytes)
	// A TLS proxy serves HTTPS outside development.
	handler = web.SecureHeaders(handler, !cfg.Development())
	handler = web.RecoverPanics(logger, handler)
	handler = web.LogRequests(logger, web.NewHTTPMetrics(reg), handler)
	return handler
}

// Probes use plain text and avoid repeated error logs during an outage.
// A restart cannot fix a database outage. Only readiness checks the database.
func handleLivez() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok"))
	})
}

func handleReadyz(ping func(context.Context) error) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := ping(ctx); err != nil {
			http.Error(w, "database unreachable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok"))
	})
}
