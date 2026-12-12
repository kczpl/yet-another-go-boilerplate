package note_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/kczpl/yet-another-go-boilerplate/internal/note"
)

// A call to a repository must fail this test. Check the input first.
func TestAddValidation(t *testing.T) {
	t.Parallel()
	svc := note.NewService(nil)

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
			_, err := svc.Add(t.Context(), "owner", tt.text)
			if _, ok := errors.AsType[note.ValidationError](err); !ok {
				t.Errorf("Add = %v, want ValidationError", err)
			}
		})
	}
}
