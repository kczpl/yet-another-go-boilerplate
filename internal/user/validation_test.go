package user_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/kczpl/yet-another-go-boilerplate/internal/user"
)

// A call to a repository must fail this test. Check the input first.
func TestRegisterValidation(t *testing.T) {
	t.Parallel()
	svc := user.NewService(nil)

	tests := []struct {
		name     string
		email    string
		userName string
		password string
	}{
		{"empty email", "", "Bob", "s3cret-pass"},
		{"not an email", "not-an-email", "Bob", "s3cret-pass"},
		{"display-name form", "Bob <bob@example.com>", "Bob", "s3cret-pass"},
		{"empty name", "bob@example.com", "   ", "s3cret-pass"},
		{"short password", "bob@example.com", "Bob", "1234567"},
		{"short unicode password", "bob@example.com", "Bob", "ąąąą"},
		{"long password", "bob@example.com", "Bob", strings.Repeat("x", 513)},
		{"nul name", "bob@example.com", "Bob\x00", "s3cret-pass"},
		{"invalid UTF-8 name", "bob@example.com", "Bob\xff", "s3cret-pass"},
		{"invalid UTF-8 email", "bo\xffb@example.com", "Bob", "s3cret-pass"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := svc.Register(t.Context(), tt.email, tt.userName, tt.password)
			if _, ok := errors.AsType[user.ValidationError](err); !ok {
				t.Errorf("Register = %v, want ValidationError", err)
			}
		})
	}
}
