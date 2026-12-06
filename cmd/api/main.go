// Package main is the api binary. The run function owns startup and takes
// its environment as arguments, so tests can call it. All feature wiring
// lives in internal/app.
package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/kczpl/yet-another-go-boilerplate/internal/app"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/config"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/database"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/logging"
	"github.com/kczpl/yet-another-go-boilerplate/internal/user"
	"github.com/kczpl/yet-another-go-boilerplate/migrations"
)

func main() {
	ctx := context.Background()
	if err := run(ctx, os.Args, os.Getenv, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// command is a subcommand. The process exits when run returns.
type command struct {
	run func(ctx context.Context, db *sql.DB, logger *slog.Logger, stdout io.Writer) error
	// migrate applies the migrations before run. A command without the
	// migrations needs an existing database file.
	migrate bool
}

func run(ctx context.Context, args []string, getenv func(string) string, stdout io.Writer) error {
	cmd, err := parseCommand(args)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg := config.Load(getenv)
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("invalid configuration: %w", err)
	}
	format := logging.JSON
	if cfg.Development() {
		format = logging.Text
	}
	logger := logging.New(stdout, cfg.LogLevel, format)

	// The server applies the migrations too.
	db, err := openDatabase(ctx, cfg.DatabasePath, cmd == nil || cmd.migrate)
	if err != nil {
		return err
	}
	defer db.Close()

	if cmd != nil {
		return cmd.run(ctx, db, logger, stdout)
	}
	return serve(ctx, cfg, logger, db)
}

// openDatabase opens the database at path. When migrate is true, it also
// applies the migrations. When migrate is false, the file must exist.
func openDatabase(ctx context.Context, path string, migrate bool) (*sql.DB, error) {
	if !migrate {
		// Open creates a missing file. A backup of a new empty file at a
		// wrong path looks like a good backup.
		if _, err := os.Stat(path); err != nil {
			return nil, fmt.Errorf("finding the database: %w", err)
		}
	}
	db, err := database.Open(ctx, path)
	if err != nil {
		return nil, fmt.Errorf("opening the database: %w", err)
	}
	if !migrate {
		return db, nil
	}
	if err := database.Migrate(ctx, db, migrations.FS); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("running migrations: %w", err)
	}
	return db, nil
}

// parseCommand checks the command name and the argument count before any
// configuration or database work. It returns a nil command when args name
// no subcommand: run then starts the server.
func parseCommand(args []string) (*command, error) {
	if len(args) <= 1 {
		return nil, nil
	}
	switch args[1] {
	case "migrate":
		if len(args) != 2 {
			return nil, errors.New("usage: api migrate")
		}
		return &command{migrate: true, run: func(_ context.Context, _ *sql.DB, logger *slog.Logger, _ io.Writer) error {
			logger.Info("migrations applied")
			return nil
		}}, nil
	case "adduser":
		if len(args) != 4 {
			return nil, errors.New("usage: api adduser <email> <name>")
		}
		email, name := args[2], args[3]
		return &command{migrate: true, run: func(ctx context.Context, db *sql.DB, _ *slog.Logger, stdout io.Writer) error {
			return addUser(ctx, db, email, name, stdout)
		}}, nil
	case "backup":
		if len(args) != 3 {
			return nil, errors.New("usage: api backup <file>")
		}
		file := args[2]
		// A backup copies the database as it is. The binary of a new
		// release must not change the schema under the running server.
		return &command{migrate: false, run: func(ctx context.Context, db *sql.DB, logger *slog.Logger, _ io.Writer) error {
			return backup(ctx, db, logger, file)
		}}, nil
	default:
		return nil, fmt.Errorf("unknown command %q (expected migrate, adduser, or backup)", args[1])
	}
}

// serve runs the HTTP server and the background worker until ctx ends or
// a listener fails. Then it drains the open requests and the running job.
func serve(ctx context.Context, cfg config.Config, logger *slog.Logger, db *sql.DB) error {
	models, err := app.NewModels(cfg)
	if err != nil {
		return err
	}
	// NewWorker panics on a bad registration. It must do that before the
	// server starts.
	worker := app.NewWorker(logger, cfg, db)
	srv := &http.Server{
		Addr:              cfg.Addr(),
		Handler:           app.New(logger, cfg, db, models),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	defer srv.Close()

	// Each listener sends at most one error.
	errCh := make(chan error, 2)
	if cfg.DebugAddr != "" {
		debugSrv, err := startDebugServer(cfg.DebugAddr, errCh)
		if err != nil {
			return err
		}
		defer debugSrv.Close()
		logger.Info("debug server started", "addr", cfg.DebugAddr)
	}
	go func() { errCh <- srv.ListenAndServe() }()
	logger.Info("server started", "addr", srv.Addr, "env", cfg.Env)

	// The worker runs the background jobs in this process. It stops with
	// ctx and gives a running handler 10 seconds. It must stop before run
	// closes the database.
	workerCtx, stopWorker := context.WithCancel(ctx)
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		worker.Run(workerCtx)
	}()
	defer func() {
		stopWorker()
		<-workerDone
	}()

	select {
	case err := <-errCh:
		return fmt.Errorf("listening and serving: %w", err)
	case <-ctx.Done():
		// The signal context is already canceled. Shutdown needs its own deadline.
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("shutting down: %w", err)
		}
		logger.Info("server stopped")
		return nil
	}
}

// addUser creates an account and prints a random temporary password once.
// There is no register page — this command is the way to create accounts.
// It never accepts a password argument: argv leaks into the shell history
// and the process list.
func addUser(ctx context.Context, db *sql.DB, email, name string, stdout io.Writer) error {
	// 18 random bytes encode to 24 base64url characters.
	raw := make([]byte, 18)
	rand.Read(raw) // crypto/rand.Read never returns an error (Go 1.24+).
	password := base64.RawURLEncoding.EncodeToString(raw)

	users := user.NewService(user.NewRepo(db))
	u, err := users.Register(ctx, email, name, password)
	if err != nil {
		return fmt.Errorf("creating user: %w", err)
	}

	fmt.Fprintln(stdout, "user created")
	fmt.Fprintf(stdout, "  id:    %s\n", u.ID)
	fmt.Fprintf(stdout, "  email: %s\n", u.Email)
	fmt.Fprintf(stdout, "  temporary password (shown once): %s\n", password)
	return nil
}

// backup writes a consistent copy of the database to the new file. The
// server can run and write at the same time.
func backup(ctx context.Context, db *sql.DB, logger *slog.Logger, file string) error {
	if err := database.Backup(ctx, db, file); err != nil {
		return err
	}
	logger.Info("backup written", "file", file)
	return nil
}
