package app

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"

	"github.com/kczpl/yet-another-go-boilerplate/internal/user"
)

// Generate passwords here. Command arguments can appear in the shell history.
func addUser(ctx context.Context, users *user.Service, email, name string, stdout io.Writer) error {
	password := rand.Text()
	u, err := users.Register(ctx, email, name, password)
	if err != nil {
		return fmt.Errorf("creating user: %w", err)
	}
	return printAccount(stdout, "user created", u, password)
}

func resetPassword(ctx context.Context, users *user.Service, email string, stdout io.Writer) error {
	password := rand.Text()
	u, err := users.ResetPassword(ctx, email, password)
	if err != nil {
		return fmt.Errorf("resetting the password: %w", err)
	}
	return printAccount(stdout, "password reset, all sessions ended", u, password)
}

func printAccount(stdout io.Writer, title string, u user.User, password string) error {
	_, err := fmt.Fprintf(stdout, "%s\n  id:    %s\n  email: %s\n  password (shown once): %s\n", title, u.ID, u.Email, password)
	if err != nil {
		return fmt.Errorf("account saved but output failed: %w", err)
	}
	return nil
}
