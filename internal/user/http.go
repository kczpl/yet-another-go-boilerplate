package user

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

var (
	loginTmpl = web.MustPage(templatesFS, "templates/login.html")
	meTmpl    = web.MustPage(templatesFS, "templates/me.html")
)

// Routes registers the login and profile pages.
func Routes(mux *http.ServeMux, logger *slog.Logger, svc *Service, sessions *auth.Service, loginLimiter *web.RateLimiter) {
	mux.Handle("GET /{$}", web.E(logger, handleHome()))
	mux.Handle("GET /login", web.E(logger, handleLoginPage()))
	mux.Handle("POST /login", web.E(logger, loginLimiter.Limit(handleLogin(svc, sessions))))
	mux.Handle("GET /me", auth.RequireIdentity(web.E(logger, handleMe(svc))))
	mux.Handle("POST /me", auth.RequireIdentity(web.E(logger, handleMeUpdate(svc))))
}

type loginData struct {
	web.Page
	Email string
	Error string
}

type profileForm struct {
	Email string
	Name  string
}

type meData struct {
	web.Page
	User  User
	Form  profileForm
	Error string
	Saved bool
}

func handleHome() web.HandlerE {
	return func(w http.ResponseWriter, r *http.Request) error {
		if _, ok := auth.IdentityFromContext(r.Context()); ok {
			http.Redirect(w, r, "/me", http.StatusSeeOther)
			return nil
		}
		http.Redirect(w, r, "/login", http.StatusSeeOther)
		return nil
	}
}

func handleLoginPage() web.HandlerE {
	return func(w http.ResponseWriter, r *http.Request) error {
		if _, ok := auth.IdentityFromContext(r.Context()); ok {
			http.Redirect(w, r, "/me", http.StatusSeeOther)
			return nil
		}
		return web.RenderPage(w, http.StatusOK, loginTmpl, loginData{
			Title: "Log in",
		})
	}
}

func handleLogin(svc *Service, sessions *auth.Service) web.HandlerE {
	return func(w http.ResponseWriter, r *http.Request) error {
		if err := web.ParseForm(r); err != nil {
			return err
		}
		email := r.PostFormValue("email")

		u, err := svc.Authenticate(r.Context(), email, r.PostFormValue("password"))
		if errors.Is(err, ErrInvalidCredentials) {
			return web.RenderPage(w, http.StatusUnauthorized, loginTmpl, loginData{
				Title: "Log in",
				Email: email,
				Error: err.Error(),
			})
		}
		if err != nil {
			return err
		}
		if err := sessions.Start(r.Context(), w, u.ID); err != nil {
			return err
		}
		http.Redirect(w, r, "/me", http.StatusSeeOther)
		return nil
	}
}

func handleMe(svc *Service) web.HandlerE {
	return func(w http.ResponseWriter, r *http.Request) error {
		identity, _ := auth.IdentityFromContext(r.Context())
		u, err := svc.Get(r.Context(), identity.UserID)
		if err != nil {
			return err
		}
		return web.RenderPage(w, http.StatusOK, meTmpl, meData{
			Title:    "Home",
			LoggedIn: true,
			User:     u,
			Form:     profileForm{Email: u.Email, Name: u.Name},
			Saved:    r.URL.Query().Get("saved") == "1",
		})
	}
}

func handleMeUpdate(svc *Service) web.HandlerE {
	return func(w http.ResponseWriter, r *http.Request) error {
		if err := web.ParseForm(r); err != nil {
			return err
		}
		identity, _ := auth.IdentityFromContext(r.Context())
		form := profileForm{
			Email: r.PostFormValue("email"),
			Name:  r.PostFormValue("name"),
		}

		u, err := svc.UpdateProfile(r.Context(), identity.UserID, form.Email, form.Name)
		if err != nil {
			msg, ok := formError(err)
			if !ok {
				return err
			}
			// Keep the submitted values separate from the current profile.
			current, getErr := svc.Get(r.Context(), identity.UserID)
			if getErr != nil {
				return getErr
			}
			data := meData{
				Title:    "Home",
				LoggedIn: true,
				User:     current,
				Form:     form,
				Error:    msg,
			}
			return respondProfile(w, r, http.StatusUnprocessableEntity, data)
		}

		return respondProfile(w, r, http.StatusOK, meData{
			Title:    "Home",
			LoggedIn: true,
			User:     u,
			Form:     profileForm{Email: u.Email, Name: u.Name},
			Saved:    true,
		})
	}
}

func respondProfile(w http.ResponseWriter, r *http.Request, status int, data meData) error {
	if status == http.StatusOK && !web.IsHTMX(r) {
		http.Redirect(w, r, "/me?saved=1", http.StatusSeeOther)
		return nil
	}
	return web.RenderSection(w, r, status, meTmpl, "profile-section", data)
}

// formError maps service errors to a message that is safe to show in the
// form. The value ok is false for internal errors.
func formError(err error) (msg string, ok bool) {
	if vErr, ok := errors.AsType[ValidationError](err); ok {
		return vErr.Error(), true
	}
	if errors.Is(err, ErrEmailTaken) {
		return ErrEmailTaken.Error(), true
	}
	return "", false
}
