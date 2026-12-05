package auth

import (
	"context"
	"time"

	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/queue"
)

// deleteExpiredType is the message type of the session cleanup.
const deleteExpiredType = "auth.delete_expired_sessions"

// Jobs registers the background jobs of the package on w. The session
// cleanup runs once every hour.
func Jobs(w *queue.Worker, svc *Service) {
	w.Handle(deleteExpiredType, time.Minute, handleDeleteExpired(svc))
	w.Schedule(deleteExpiredType, time.Hour, 0)
}

// handleDeleteExpired removes the expired sessions. A second run of one
// slot finds no rows, so the handler is idempotent.
func handleDeleteExpired(svc *Service) queue.Handler {
	return func(ctx context.Context, _ queue.Message) error {
		_, err := svc.DeleteExpired(ctx)
		return err
	}
}
