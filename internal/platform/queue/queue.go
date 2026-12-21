// Package queue runs background jobs on a table in PostgreSQL
// (queue_messages, migrations/*_create_queue.sql). The worker process
// (api worker) runs the jobs.
//
// A producer adds a message with Send, in the transaction that writes its
// rows. A worker claims the due messages in the order of their run time
// and runs the handler of each message type. It runs some messages at the
// same time, and many workers can share one database: each message goes to
// one of them.
//
// A failed message runs again after a backoff. After maxRetries failed
// retries, the message becomes a dead letter: the row keeps dead_at and
// the last error for 7 days. A schedule sends a message once in each
// interval.
//
// Delivery is at least once: a crash during a run delivers the message
// again after its lease. Write each handler so that a second run is safe.
package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

const (
	// maxNameLength caps a message type. The CHECK of queue_messages.type
	// has the same limit.
	maxNameLength = 100
	// maxErrorBytes caps the error text that a dead letter stores.
	maxErrorBytes = 2000
	// maxRetries is the number of retries after the first run. The next
	// failure makes the message a dead letter. With the backoff, the
	// retries of a message span about 3 hours, so a job outlives an outage
	// of a model provider.
	maxRetries = 10
)

// DB runs one query. *pgxpool.Pool, *pgxpool.Conn, and pgx.Tx satisfy it,
// so a feature can send a message in the transaction that writes its
// rows. The message then exists only when the transaction commits.
type DB interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Message is one message of the queue.
type Message struct {
	ID   int64
	Type string
	// Payload is the JSON that Send stored.
	Payload json.RawMessage
	// Retries counts the earlier runs that failed or did not finish. The
	// first run has 0.
	Retries int
	// CreatedAt is the time of the send.
	CreatedAt time.Time
}

// Handler handles one message. A nil error marks the message done. Any
// other error runs the message again after a backoff, until the retry
// limit makes it a dead letter. Wrap an error with Permanent to make the
// message a dead letter at once. The handler must return when ctx ends.
type Handler func(ctx context.Context, msg Message) error

// Send adds a message of type typ and returns its id. It encodes payload
// as JSON. A nil payload, also a typed nil, means {}. Store ids in the
// payload, not secrets or private text.
//
// A worker asks for due messages each second, so the message usually runs
// within a second after the commit.
func Send(ctx context.Context, db DB, typ string, payload any) (int64, error) {
	if !validName(typ) {
		return 0, fmt.Errorf("queue: invalid message type %q", typ)
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return 0, fmt.Errorf("queue: encoding the payload of %s: %w", typ, err)
	}
	// A nil payload encodes as null. A typed nil, such as a nil map, also
	// encodes as null. Both become {}.
	if string(data) == "null" {
		data = []byte("{}")
	}
	id, err := send(ctx, db, typ, data)
	if err != nil {
		return 0, fmt.Errorf("sending %s: %w", typ, err)
	}
	return id, nil
}

// Permanent marks err as final: the worker does not retry the message
// and makes it a dead letter at once. Use it for a failure that a retry
// cannot fix, for example a bad payload. Permanent(nil) returns nil.
func Permanent(err error) error {
	if err == nil {
		return nil
	}
	return &permanentError{err: err}
}

type permanentError struct {
	err error
}

func (e *permanentError) Error() string { return e.err.Error() }
func (e *permanentError) Unwrap() error { return e.err }

func isPermanent(err error) bool {
	var p *permanentError
	return errors.As(err, &p)
}

// validName accepts 1 to 100 characters: a-z, 0-9, "_", and ".".
func validName(name string) bool {
	if name == "" || len(name) > maxNameLength {
		return false
	}
	for _, c := range name {
		if !('a' <= c && c <= 'z' || '0' <= c && c <= '9' || c == '_' || c == '.') {
			return false
		}
	}
	return true
}

// errorText makes the error text safe for a text column: valid UTF-8, no
// NUL, and at most maxErrorBytes bytes.
func errorText(err error) string {
	s := strings.ToValidUTF8(err.Error(), "�")
	s = strings.ReplaceAll(s, "\x00", "")
	if len(s) <= maxErrorBytes {
		return s
	}
	s = s[:maxErrorBytes]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s
}
