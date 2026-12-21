package app

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"

	"github.com/kczpl/yet-another-go-boilerplate/internal/auth"
	"github.com/kczpl/yet-another-go-boilerplate/internal/user"
)

// The account commands of cmd/api. There is no register page and no reset
// page: a person with access to the server runs these commands. Each one
// generates the password and prints it once. It never accepts a password
// argument: argv leaks into the shell history and the process list.

// addUser creates an account and prints its password.
func addUser(ctx context.Context, repos repositories, email, name string, stdout io.Writer) error {
	password := rand.Text()
	u, err := user.NewService(repos.users).Register(ctx, email, name, password)
	if err != nil {
		return fmt.Errorf("creating user: %w", err)
	}
	printAccount(stdout, "user created", u, password)
	return nil
}

// resetPassword gives the account with email a new password, ends all its
// sessions, and prints the password. When the second step fails, the old
// password is already gone: run the command again.
func resetPassword(ctx context.Context, repos repositories, email string, stdout io.Writer) error {
	password := rand.Text()
	u, err := user.NewService(repos.users).ResetPassword(ctx, email, password)
	if err != nil {
		return fmt.Errorf("resetting the password: %w", err)
	}
	if err := auth.NewService(repos.sessions, sessionTTL, true).EndAll(ctx, u.ID); err != nil {
		return err
	}
	printAccount(stdout, "password reset, all sessions ended", u, password)
	return nil
}

func printAccount(stdout io.Writer, title string, u user.User, password string) {
	fmt.Fprintln(stdout, title)
	fmt.Fprintf(stdout, "  id:    %s\n", u.ID)
	fmt.Fprintf(stdout, "  email: %s\n", u.Email)
	fmt.Fprintf(stdout, "  password (shown once): %s\n", password)
}
