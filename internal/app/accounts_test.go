package app

import (
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/kczpl/yet-another-go-boilerplate/internal/user"
)

// TestAccountCommandsRejectABadEmail leaves the repositories unset. The
// commands must stop before the first database call and print no password.
func TestAccountCommandsRejectABadEmail(t *testing.T) {
	t.Parallel()
	users := user.NewService(nil)
	var out strings.Builder
	for name, err := range map[string]error{
		"addUser":       addUser(t.Context(), users, "not-an-email", "Ada", &out),
		"resetPassword": resetPassword(t.Context(), users, "not-an-email", &out),
	} {
		if _, ok := errors.AsType[user.ValidationError](err); !ok {
			t.Errorf("%s = %v, want ValidationError", name, err)
		}
	}
	if out.Len() != 0 {
		t.Errorf("output = %q, want none", out.String())
	}
}

func TestPrintAccountReportsLostOutput(t *testing.T) {
	t.Parallel()
	reader, writer := io.Pipe()
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	err := printAccount(writer, "user created", user.User{}, "private-value")
	if !errors.Is(err, io.ErrClosedPipe) || !strings.Contains(err.Error(), "account saved") {
		t.Fatal("expected a write error after the account change")
	}
	if strings.Contains(err.Error(), "private-value") {
		t.Error("the output error contains the password")
	}
}
