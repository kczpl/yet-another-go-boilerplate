package user_test

import (
	"database/sql"
	"testing"
	"time"

	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/database"
)

func setUpdateTime(t *testing.T, db *sql.DB, id string, at time.Time) {
	t.Helper()
	if _, err := db.ExecContext(t.Context(), "UPDATE users SET updated_at = ? WHERE id = ?", database.FormatTime(at), id); err != nil {
		t.Fatalf("setting updated_at: %v", err)
	}
}
