package note

import (
	"testing"
	"time"
)

func TestCursorKeepsTimeAndUUIDv7(t *testing.T) {
	t.Parallel()
	want := Cursor{
		CreatedAt: time.Date(2026, 12, 12, 9, 8, 7, 123456789, time.UTC),
		ID:        "0190a7e0-0000-7000-8000-000000000001",
	}
	encoded := formatCursor(want)
	if encoded != "2026-12-12T09:08:07.123456789Z_"+want.ID {
		t.Fatalf("unexpected cursor %q", encoded)
	}
	got, err := parseCursor(encoded)
	if err != nil || got != want {
		t.Errorf("parseCursor = %+v, %v, want %+v", got, err, want)
	}
}

func TestCursorRejectsNoncanonicalIDs(t *testing.T) {
	t.Parallel()
	for _, id := range []string{
		"0190a7e0-0000-4000-8000-000000000001",
		"0190a7e0-0000-7000-c000-000000000001",
		"0190A7E0-0000-7000-8000-000000000001",
		"0190a7e0000070008000000000000001",
	} {
		if _, err := parseCursor("2026-12-12T09:08:07Z_" + id); err == nil {
			t.Errorf("accepted cursor with ID %q", id)
		}
	}
}
