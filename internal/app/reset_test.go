package app_test

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/kczpl/yet-another-go-boilerplate/internal/app"
	"github.com/kczpl/yet-another-go-boilerplate/internal/user"
)

func TestResetPassword(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	c.register("bob@example.com", "Bob", "s3cret-pass")
	first := *c
	wantStatus(t, c.postForm("/login", url.Values{
		"email": {"bob@example.com"}, "password": {"s3cret-pass"},
	}), http.StatusSeeOther)
	if first.cookie.Value == c.cookie.Value {
		t.Fatal("expected a separate session")
	}
	wantStatus(t, first.get("/me"), http.StatusOK)
	wantStatus(t, c.get("/me"), http.StatusOK)
	other := *c
	other.cookie = nil
	other.register("ada@example.com", "Ada", "another-pass")

	var out strings.Builder
	if err := app.ResetPassword(t.Context(), c.db, "Bob@Example.com", &out); err != nil {
		t.Fatalf("ResetPassword: %v", err)
	}
	_, password, found := strings.Cut(strings.TrimSpace(out.String()), "password (shown once): ")
	if !found {
		t.Fatalf("no password in the output:\n%s", out.String())
	}

	wantStatus(t, first.get("/me"), http.StatusSeeOther)
	wantStatus(t, c.get("/me"), http.StatusSeeOther)
	wantStatus(t, other.get("/me"), http.StatusOK)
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

func TestResetPasswordRollsBackOnSessionFailure(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	const email = "bob@example.com"
	c.register(email, "Bob", "s3cret-pass")
	blockSessionDelete(t, c.db)

	var out strings.Builder
	err := app.ResetPassword(t.Context(), c.db, email, &out)
	if err == nil || errors.Is(err, user.ErrNotFound) || out.Len() != 0 {
		t.Fatal("expected a session error without password output")
	}
	if _, err := c.users.Authenticate(t.Context(), email, "s3cret-pass"); err != nil {
		t.Fatalf("the old password must still work: %v", err)
	}
	wantStatus(t, c.get("/me"), http.StatusOK)
}

func TestResetPasswordUnknownAccount(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	var out strings.Builder
	err := app.ResetPassword(t.Context(), c.db, "missing@example.com", &out)
	if !errors.Is(err, user.ErrNotFound) || out.Len() != 0 {
		t.Fatal("expected ErrNotFound without password output")
	}
}
