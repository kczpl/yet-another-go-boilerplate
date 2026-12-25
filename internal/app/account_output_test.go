package app_test

import (
	"errors"
	"io"
	"testing"

	"github.com/kczpl/yet-another-go-boilerplate/internal/app"
	"github.com/kczpl/yet-another-go-boilerplate/internal/testdb"
)

type closedOutput struct{}

func (closedOutput) Write([]byte) (int, error) {
	return 0, io.ErrClosedPipe
}

func TestAccountCommandsReportOutputFailure(t *testing.T) {
	t.Parallel()
	const email = "example@example.org"
	t.Run("adduser", func(t *testing.T) {
		db := testdb.New(t)
		err := app.AddUser(t.Context(), db, email, "Test", closedOutput{})
		if !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("AddUser did not return the output error (nil = %t)", err == nil)
		}
	})
	t.Run("resetpassword", func(t *testing.T) {
		db := testdb.New(t)
		if err := app.AddUser(t.Context(), db, email, "Test", io.Discard); err != nil {
			t.Fatal("cannot create the test account")
		}
		err := app.ResetPassword(t.Context(), db, email, closedOutput{})
		if !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("ResetPassword did not return the output error (nil = %t)", err == nil)
		}
	})
}
