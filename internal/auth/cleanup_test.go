package auth_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/kczpl/yet-another-go-boilerplate/internal/auth"
)

func TestCanceledCleanupSkipsDatabase(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	svc := auth.NewService(nil, time.Hour, true)
	if n, err := svc.DeleteExpired(ctx); n != 0 || !errors.Is(err, context.Canceled) {
		t.Fatalf("DeleteExpired = %d, %v, want zero and context.Canceled", n, err)
	}
}
