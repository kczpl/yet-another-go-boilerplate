package note

import (
	"context"
	"embed"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"
	"uuid"

	"github.com/kczpl/yet-another-go-boilerplate/internal/auth"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/web"
)

//go:embed templates/*.html
var templatesFS embed.FS

var notesTmpl = web.MustPage(templatesFS, "templates/notes.html")

// Routes registers the note list and its forms.
func Routes(mux *http.ServeMux, logger *slog.Logger, svc *Service) {
	mux.Handle("GET /notes", auth.RequireIdentity(web.E(logger, handleNotes(svc))))
	mux.Handle("POST /notes", auth.RequireIdentity(web.E(logger, handleNoteAdd(svc))))
	// A plain HTML form needs POST to delete a note.
	mux.Handle("POST /notes/{id}/delete", auth.RequireIdentity(web.E(logger, handleNoteDelete(svc))))
}

type noteForm struct {
	Text string
}

type notesData struct {
	web.Page
	Notes []Note
	Form  noteForm
	Error string
	// After is the cursor of this page. It is empty on the first page.
	After string
	// Older is the cursor of the next page. It is empty on the last page.
	Older string
}

func handleNotes(svc *Service) web.HandlerE {
	return func(w http.ResponseWriter, r *http.Request) error {
		after, err := parseCursor(r.URL.Query().Get("after"))
		if err != nil {
			return web.BadRequest("invalid page cursor")
		}
		identity, _ := auth.IdentityFromContext(r.Context())
		data, err := loadNotes(r.Context(), svc, identity.UserID, after)
		if err != nil {
			return err
		}
		return web.RenderSection(w, r, http.StatusOK, notesTmpl, "notes-section", data)
	}
}

func handleNoteAdd(svc *Service) web.HandlerE {
	return func(w http.ResponseWriter, r *http.Request) error {
		if err := web.ParseForm(r); err != nil {
			return err
		}
		identity, _ := auth.IdentityFromContext(r.Context())
		form := noteForm{Text: r.PostFormValue("text")}

		_, err := svc.Add(r.Context(), identity.UserID, form.Text)
		if vErr, ok := errors.AsType[ValidationError](err); ok {
			data, err := loadNotes(r.Context(), svc, identity.UserID, Cursor{})
			if err != nil {
				return err
			}
			data.Form = form
			data.Error = vErr.Error()
			return web.RenderSection(w, r, http.StatusUnprocessableEntity, notesTmpl, "notes-section", data)
		}
		if err != nil {
			return err
		}
		// The new note is the newest, so the first page shows it.
		return notesChanged(w, r, svc, identity.UserID, Cursor{})
	}
}

func handleNoteDelete(svc *Service) web.HandlerE {
	return func(w http.ResponseWriter, r *http.Request) error {
		if err := web.ParseForm(r); err != nil {
			return err
		}
		after, err := parseCursor(r.PostFormValue("after"))
		if err != nil {
			return web.BadRequest("invalid page cursor")
		}
		identity, _ := auth.IdentityFromContext(r.Context())

		// A repeated delete must show the same page.
		// Treat invalid and foreign IDs as absent.
		if id := r.PathValue("id"); isUUIDv7(id) {
			err := svc.Delete(r.Context(), identity.UserID, id)
			if err != nil && !errors.Is(err, ErrNotFound) {
				return err
			}
		}
		return notesChanged(w, r, svc, identity.UserID, after)
	}
}

func loadNotes(ctx context.Context, svc *Service, userID string, after Cursor) (notesData, error) {
	notes, next, err := svc.List(ctx, userID, after)
	if err != nil {
		return notesData{}, err
	}
	return notesData{
		Title:    "My notes",
		LoggedIn: true,
		Notes:    notes,
		After:    formatCursor(after),
		Older:    formatCursor(next),
	}, nil
}

// Read the updated list only for htmx. A browser follows the redirect.
func notesChanged(w http.ResponseWriter, r *http.Request, svc *Service, userID string, after Cursor) error {
	if !web.IsHTMX(r) {
		target := "/notes"
		if !after.IsZero() {
			target += "?after=" + url.QueryEscape(formatCursor(after))
		}
		http.Redirect(w, r, target, http.StatusSeeOther)
		return nil
	}
	data, err := loadNotes(r.Context(), svc, userID, after)
	if err != nil {
		return err
	}
	return web.RenderSection(w, r, http.StatusOK, notesTmpl, "notes-section", data)
}

// formatCursor encodes c for a URL as <created_at>_<id>. The time keeps
// all its digits, so the page boundary stays exact. A zero c gives "".
func formatCursor(c Cursor) string {
	if c.IsZero() {
		return ""
	}
	return c.CreatedAt.UTC().Format(time.RFC3339Nano) + "_" + c.ID
}

func parseCursor(s string) (Cursor, error) {
	if s == "" {
		return Cursor{}, nil
	}
	createdAt, id, ok := strings.Cut(s, "_")
	if !ok || !isUUIDv7(id) {
		return Cursor{}, errors.New("malformed cursor")
	}
	t, err := time.Parse(time.RFC3339Nano, createdAt)
	if err != nil {
		return Cursor{}, err
	}
	return Cursor{CreatedAt: t, ID: id}, nil
}

// isUUIDv7 accepts only the lowercase UUIDv7 form that the database stores.
func isUUIDv7(s string) bool {
	id, err := uuid.Parse(s)
	return err == nil && id[6]>>4 == 7 && id[8]>>6 == 2 && id.String() == s
}
