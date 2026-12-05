package note_test

import (
	"database/sql"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"uuid"

	"github.com/kczpl/yet-another-go-boilerplate/internal/note"
	"github.com/kczpl/yet-another-go-boilerplate/internal/testdb"
)

// seedUser inserts a user row directly, because note tests must not depend
// on the user package.
func seedUser(t *testing.T, db *sql.DB) string {
	t.Helper()
	// A random id and email let one test seed many users.
	id := uuid.NewV7().String()
	_, err := db.ExecContext(t.Context(), `
		INSERT INTO users (id, email, name, password_hash)
		VALUES (@id, @id || '@example.com', 'Note Test', 'x')`,
		sql.Named("id", id))
	if err != nil {
		t.Fatalf("seeding user: %v", err)
	}
	return id
}

// seedNotes inserts n notes of userID directly. All of them get the same
// createdAt.
func seedNotes(t *testing.T, db *sql.DB, userID string, n int, createdAt string) {
	t.Helper()
	for i := range n {
		_, err := db.ExecContext(t.Context(), `
			INSERT INTO notes (id, user_id, text, created_at)
			VALUES (@id, @user_id, @text, @created_at)`,
			sql.Named("id", uuid.NewV7().String()),
			sql.Named("user_id", userID),
			sql.Named("text", strconv.Itoa(i)),
			sql.Named("created_at", createdAt))
		if err != nil {
			t.Fatalf("seeding notes: %v", err)
		}
	}
}

func TestAddAndList(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	svc := note.NewService(note.NewRepo(db))
	owner := seedUser(t, db)

	first, err := svc.Add(t.Context(), owner, "  Buy milk  ")
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	if first.Text != "Buy milk" {
		t.Errorf("Text = %q, want trimmed %q", first.Text, "Buy milk")
	}
	if first.UserID != owner {
		t.Errorf("UserID = %q, want %q", first.UserID, owner)
	}

	if _, err := svc.Add(t.Context(), owner, "Call the vet"); err != nil {
		t.Fatalf("Add second note: %v", err)
	}

	notes, next, err := svc.List(t.Context(), owner, note.Cursor{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if !next.IsZero() {
		t.Errorf("next = %+v, want zero: one page holds all notes", next)
	}
	if len(notes) != 2 {
		t.Fatalf("List returned %d notes, want 2", len(notes))
	}
	// The order is newest first.
	if notes[0].Text != "Call the vet" || notes[1].Text != "Buy milk" {
		t.Errorf("order = [%s, %s], want [Call the vet, Buy milk]", notes[0].Text, notes[1].Text)
	}
}

func TestAddValidation(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	svc := note.NewService(note.NewRepo(db))
	owner := seedUser(t, db)

	tests := []struct {
		name string
		text string
	}{
		{"empty text", ""},
		{"blank text", "   "},
		{"nul text", "note\x00"},
		{"invalid UTF-8 text", "note\xff"},
		{"too long text", strings.Repeat("x", 10001)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := svc.Add(t.Context(), owner, tt.text)
			if _, ok := errors.AsType[note.ValidationError](err); !ok {
				t.Errorf("Add = %v, want ValidationError", err)
			}
		})
	}
}

func TestDeleteEnforcesOwnership(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	svc := note.NewService(note.NewRepo(db))
	alice := seedUser(t, db)
	bob := seedUser(t, db)

	n, err := svc.Add(t.Context(), alice, "Alice's note")
	if err != nil {
		t.Fatalf("Add: %v", err)
	}

	// Bob cannot delete Alice's note. Bob also cannot tell that the note
	// exists.
	if err := svc.Delete(t.Context(), bob, n.ID); !errors.Is(err, note.ErrNotFound) {
		t.Errorf("Delete by non-owner = %v, want ErrNotFound", err)
	}

	if err := svc.Delete(t.Context(), alice, n.ID); err != nil {
		t.Fatalf("Delete by owner: %v", err)
	}
	if err := svc.Delete(t.Context(), alice, n.ID); !errors.Is(err, note.ErrNotFound) {
		t.Errorf("second Delete = %v, want ErrNotFound", err)
	}

	notes, _, err := svc.List(t.Context(), alice, note.Cursor{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(notes) != 0 {
		t.Errorf("List after delete returned %d notes, want 0", len(notes))
	}
}

// pageSize in service.go is 20.
const pageSize = 20

func TestListPagesByKeyset(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	svc := note.NewService(note.NewRepo(db))
	owner := seedUser(t, db)
	other := seedUser(t, db)
	// All rows get the same created_at, so only the id orders them. This
	// is the hard case for a keyset cursor.
	seedNotes(t, db, owner, 45, "2026-01-01T12:00:00.000Z")
	if _, err := svc.Add(t.Context(), other, "private note"); err != nil {
		t.Fatalf("Add: %v", err)
	}

	var all []note.Note
	var sizes []int
	after := note.Cursor{}
	for {
		page, next, err := svc.List(t.Context(), owner, after)
		if err != nil {
			t.Fatalf("List after %+v: %v", after, err)
		}
		all = append(all, page...)
		sizes = append(sizes, len(page))
		if next.IsZero() {
			break
		}
		after = next
	}

	if !slices.Equal(sizes, []int{pageSize, pageSize, 5}) {
		t.Fatalf("page sizes = %v, want [%d %d 5]", sizes, pageSize, pageSize)
	}
	for i, n := range all {
		if n.UserID != owner {
			t.Fatal("a page contains a note of another user")
		}
		if i > 0 && all[i-1].ID <= n.ID {
			t.Fatalf("note %d is not older than note %d: a row is missing, repeated, or out of order", i, i-1)
		}
	}
}

func TestListLastPageHasNoCursor(t *testing.T) {
	t.Parallel()
	db := testdb.New(t)
	svc := note.NewService(note.NewRepo(db))
	owner := seedUser(t, db)
	// Exactly one full page: the extra row must not produce an empty
	// second page.
	seedNotes(t, db, owner, pageSize, "2026-01-01T12:00:00.000Z")
	notes, next, err := svc.List(t.Context(), owner, note.Cursor{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(notes) != pageSize || !next.IsZero() {
		t.Fatalf("List = %d notes, next %+v; want %d notes and no next page", len(notes), next, pageSize)
	}
}
