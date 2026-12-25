package chat

import (
	"embed"
	"errors"
	"log/slog"
	"net/http"

	"github.com/kczpl/yet-another-go-boilerplate/internal/auth"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/llm"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/web"
)

//go:embed templates/*.html
var templatesFS embed.FS

var chatTmpl = web.MustPage(templatesFS, "templates/chat.html")

// Routes registers the chat page and limits questions per client.
func Routes(mux *http.ServeMux, logger *slog.Logger, svc *Service, limiter *web.RateLimiter) {
	mux.Handle("GET /chat", auth.RequireIdentity(web.E(logger, handleChat(svc))))
	mux.Handle("POST /chat", auth.RequireIdentity(web.E(logger, limiter.Limit(handleAsk(svc)))))
}

type chatData struct {
	web.Page
	Model    string
	Question string
	Answer   string
	Error    string
}

func handleChat(svc *Service) web.HandlerE {
	return func(w http.ResponseWriter, r *http.Request) error {
		return web.RenderSection(w, r, http.StatusOK, chatTmpl, "chat-section", chatData{
			Title:    "Chat",
			LoggedIn: true,
			Model:    svc.Model(),
		})
	}
}

func handleAsk(svc *Service) web.HandlerE {
	return func(w http.ResponseWriter, r *http.Request) error {
		if err := web.ParseForm(r); err != nil {
			return err
		}
		question := r.PostFormValue("question")
		if web.WantsEventStream(r) {
			return streamAnswer(w, r, svc, question)
		}
		return renderAnswer(w, r, svc, question)
	}
}

// streamAnswer sends the answer as events. "delta" carries a part of the
// answer. "done" ends a complete answer and carries the stop reason.
// "error" ends the answer and carries a message that is safe to show.
// After the stream starts, the status is already 200, so every error must
// become an "error" event.
func streamAnswer(w http.ResponseWriter, r *http.Request, svc *Service, question string) error {
	stream, err := web.NewEventStream(w)
	if err != nil {
		return err
	}
	resp, err := svc.Stream(r.Context(), question, func(text string) error {
		return stream.Send("delta", text)
	})
	if vErr, ok := errors.AsType[ValidationError](err); ok {
		return stream.Send("error", vErr.Error())
	}
	if err != nil {
		// web.E logs err. The client gets only the generic message.
		_ = stream.Send("error", "the answer failed, try again")
		return err
	}
	if notice := stopNotice(resp.StopReason); notice != "" {
		return stream.Send("error", notice)
	}
	return stream.Send("done", string(resp.StopReason))
}

// stopNotice returns the message for an answer that is not complete, and
// "" for a complete answer. A refusal can have no text at all, so the user
// must see why the answer is empty.
func stopNotice(reason llm.StopReason) string {
	switch reason {
	case llm.StopMaxTokens:
		return "the answer reached the length limit, so it is not complete"
	case llm.StopRefusal:
		return "the model declined to answer"
	case llm.StopEnd:
	}
	return ""
}

// A redirect would lose the answer because the service does not store it.
func renderAnswer(w http.ResponseWriter, r *http.Request, svc *Service, question string) error {
	// The model can answer after http.Server.WriteTimeout. Without this
	// call, the server then drops the page of a paid answer.
	if err := web.RemoveWriteDeadline(w); err != nil {
		return err
	}
	data := chatData{
		Title:    "Chat",
		LoggedIn: true,
		Model:    svc.Model(),
		Question: question,
	}
	resp, err := svc.Answer(r.Context(), question)
	if vErr, ok := errors.AsType[ValidationError](err); ok {
		data.Error = vErr.Error()
		return web.RenderSection(w, r, http.StatusUnprocessableEntity, chatTmpl, "chat-section", data)
	}
	if err != nil {
		return err
	}
	data.Answer = resp.Text
	data.Error = stopNotice(resp.StopReason)
	return web.RenderSection(w, r, http.StatusOK, chatTmpl, "chat-section", data)
}
