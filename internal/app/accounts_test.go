package app

import (
	"errors"
	"strings"
	"testing"

	"github.com/kczpl/yet-another-go-boilerplate/internal/user"
)

// TestAccountCommandsRejectABadEmail leaves the repositories unset. The
// commands must stop before the first database call and print no password.
func TestAccountCommandsRejectABadEmail(t *testing.T) {
	t.Parallel()
	var out strings.Builder
	for name, err := range map[string]error{
		"addUser":       addUser(t.Context(), repositories{}, "not-an-email", "Ada", &out),
		"resetPassword": resetPassword(t.Context(), repositories{}, "not-an-email", &out),
	} {
		if _, ok := errors.AsType[user.ValidationError](err); !ok {
			t.Errorf("%s = %v, want ValidationError", name, err)
		}
	}
	if out.Len() != 0 {
		t.Errorf("output = %q, want none", out.String())
	}
}
