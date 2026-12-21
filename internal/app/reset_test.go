package app_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/kczpl/yet-another-go-boilerplate/internal/app"
)

// TestResetPassword resets the password of a user who is logged in, as an
// administrator does for a lost or a stolen password.
func TestResetPassword(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	c.register("bob@example.com", "Bob", "s3cret-pass")
	wantStatus(t, c.get("/me"), http.StatusOK)

	var out strings.Builder
	if err := app.ResetPassword(t.Context(), c.db, "Bob@Example.com", &out); err != nil {
		t.Fatalf("ResetPassword: %v", err)
	}
	_, password, found := strings.Cut(strings.TrimSpace(out.String()), "password (shown once): ")
	if !found {
		t.Fatalf("no password in the output:\n%s", out.String())
	}

	// The open session ends, the old password fails, and the new password
	// works.
	wantStatus(t, c.get("/me"), http.StatusSeeOther)
	login := func(password string) int {
		return c.postForm("/login", url.Values{"email": {"bob@example.com"}, "password": {password}}).Code
	}
	if code := login("s3cret-pass"); code != http.StatusUnauthorized {
		t.Errorf("login with the old password = %d, want 401", code)
	}
	if code := login(password); code != http.StatusSeeOther {
		t.Errorf("login with the new password = %d, want 303", code)
	}
}
