package triage

import (
	"embed"
	"errors"
	"log/slog"
	"net/http"

	"github.com/kczpl/yet-another-go-boilerplate/internal/auth"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/web"
)

//go:embed templates/*.html
var templatesFS embed.FS

var triageTmpl = web.MustPage(templatesFS, "templates/triage.html")

// Routes registers the triage page and limits model calls per client.
func Routes(mux *http.ServeMux, logger *slog.Logger, svc *Service, limiter *web.RateLimiter) {
	mux.Handle("GET /triage", auth.RequireIdentity(web.E(logger, handleTriagePage(svc))))
	mux.Handle("POST /triage", auth.RequireIdentity(web.E(logger, limiter.Limit(handleTriage(svc)))))
}

type triageData struct {
	web.Page
	Model    string
	Message  string
	Decision *Decision
	Error    string
}

func handleTriagePage(svc *Service) web.HandlerE {
	return func(w http.ResponseWriter, r *http.Request) error {
		return web.RenderSection(w, r, http.StatusOK, triageTmpl, "triage-section", triageData{
			Title:    "Triage",
			LoggedIn: true,
			Model:    svc.Model(),
		})
	}
}

// A redirect would lose the decision because the service does not store it.
func handleTriage(svc *Service) web.HandlerE {
	return func(w http.ResponseWriter, r *http.Request) error {
		if err := web.ParseForm(r); err != nil {
			return err
		}
		data := triageData{
			Title:    "Triage",
			LoggedIn: true,
			Model:    svc.Model(),
			Message:  r.PostFormValue("message"),
		}
		decision, err := svc.Triage(r.Context(), data.Message)
		if vErr, ok := errors.AsType[ValidationError](err); ok {
			data.Error = vErr.Error()
			return web.RenderSection(w, r, http.StatusUnprocessableEntity, triageTmpl, "triage-section", data)
		}
		if err != nil {
			return err
		}
		data.Decision = &decision
		return web.RenderSection(w, r, http.StatusOK, triageTmpl, "triage-section", data)
	}
}
