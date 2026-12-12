// Package main is the api binary. The run function owns startup and takes
// its environment as arguments, so tests can call it. All feature wiring
// lives in internal/app.
package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kczpl/yet-another-go-boilerplate/internal/app"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/config"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/database"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/debug"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/logging"
	"github.com/kczpl/yet-another-go-boilerplate/internal/platform/metrics"
	"github.com/kczpl/yet-another-go-boilerplate/internal/user"
	"github.com/kczpl/yet-another-go-boilerplate/migrations"
)

func main() {
	ctx := context.Background()
	if err := run(ctx, os.Args, os.Getenv, os.Stdout); err != nil {
		// run logs the errors that occur after the logger exists.
		if _, logged := errors.AsType[loggedError](err); !logged {
			fmt.Fprintln(os.Stderr, err)
		}
		os.Exit(1)
	}
}

// loggedError is an error that run wrote to the log. main does not print
// it a second time.
type loggedError struct{ error }

func (e loggedError) Unwrap() error { return e.error }

// command is a subcommand. It runs after the migrations. The process exits
// when the command returns.
type command func(ctx context.Context, e env) error

// env holds what run builds for a command.
type env struct {
	cfg    config.Config
	pool   *pgxpool.Pool
	logger *slog.Logger
	reg    *metrics.Registry
	stdout io.Writer
}

func run(ctx context.Context, args []string, getenv func(string) string, stdout io.Writer) error {
	name, cmd, err := parseCommand(args)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg := config.Load(getenv)
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("invalid configuration: %w", err)
	}
	logger, closeLog, err := newLogger(cfg, name, stdout)
	if err != nil {
		return err
	}
	defer closeLog()
	reg := metrics.New()
	reg.Gauge("build_info", "The version of the binary. The value is always 1.", "service", "version").Set(1, name, logging.Version())
	logger = metrics.CountLogs(logger, reg)

	if err := start(ctx, name, cmd, env{cfg: cfg, logger: logger, reg: reg, stdout: stdout}); err != nil {
		logger.Error("process failed", "error", err)
		return loggedError{err}
	}
	return nil
}

// start opens the database and runs the command.
func start(ctx context.Context, name string, cmd command, e env) error {
	pool, err := database.Connect(ctx, e.cfg.DatabaseURL, e.logger, e.reg)
	if err != nil {
		return fmt.Errorf("connecting to postgres: %w", err)
	}
	defer pool.Close()

	if err := database.Migrate(ctx, pool, migrations.FS); err != nil {
		return fmt.Errorf("running migrations: %w", err)
	}
	// Only the long-running processes serve the debug listener.
	if e.cfg.DebugAddr != "" && (name == "api" || name == "worker") {
		debugSrv, err := debug.StartServer(e.cfg.DebugAddr, debug.Handler(e.reg), e.logger)
		if err != nil {
			return err
		}
		defer debugSrv.Close()
		e.logger.Info("debug server started", "addr", e.cfg.DebugAddr)
	}
	e.pool = pool
	return cmd(ctx, e)
}

// newLogger builds the logger of the process. Each record has the service
// (the command name), the version of the binary, and the environment.
// With LOG_FILE, the logger also writes JSON lines to that file; the
// returned function closes it.
func newLogger(cfg config.Config, service string, stdout io.Writer) (*slog.Logger, func(), error) {
	format := logging.JSON
	if cfg.LogFormat == "text" {
		format = logging.Text
	}
	var copies []io.Writer
	closeLog := func() {}
	if cfg.LogFile != "" {
		if err := os.MkdirAll(filepath.Dir(cfg.LogFile), 0o750); err != nil {
			return nil, nil, fmt.Errorf("creating the log directory: %w", err)
		}
		f, err := os.OpenFile(cfg.LogFile, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return nil, nil, fmt.Errorf("opening LOG_FILE: %w", err)
		}
		copies = append(copies, f)
		closeLog = func() { _ = f.Close() }
	}
	logger := logging.New(stdout, cfg.LogLevel, format, copies...).With(
		"service", service, "version", logging.Version(), "env", cfg.Env)
	return logger, closeLog, nil
}

// parseCommand checks the command name and the argument count before any
// configuration or database work. It returns the name of the service:
// "api" when args name no subcommand, else the subcommand.
func parseCommand(args []string) (string, command, error) {
	if len(args) <= 1 {
		return "api", func(ctx context.Context, e env) error { return serve(ctx, e) }, nil
	}
	switch args[1] {
	case "migrate":
		if len(args) != 2 {
			return "", nil, errors.New("usage: api migrate")
		}
		// run applies the migrations before every command.
		return "migrate", func(_ context.Context, e env) error {
			e.logger.Info("migrations applied")
			return nil
		}, nil
	case "adduser":
		if len(args) != 4 {
			return "", nil, errors.New("usage: api adduser <email> <name>")
		}
		email, name := args[2], args[3]
		return "adduser", func(ctx context.Context, e env) error {
			return addUser(ctx, e.pool, email, name, e.stdout)
		}, nil
	case "worker":
		if len(args) != 2 {
			return "", nil, errors.New("usage: api worker")
		}
		// The worker runs the background jobs until a signal stops it.
		return "worker", func(ctx context.Context, e env) error {
			return app.NewWorker(e.logger, e.cfg, e.pool, e.reg).Run(ctx)
		}, nil
	default:
		return "", nil, fmt.Errorf("unknown command %q (expected migrate, adduser, or worker)", args[1])
	}
}

// serve runs the HTTP server until ctx ends or the listener fails. Then it
// drains the open requests.
func serve(ctx context.Context, e env) error {
	models, err := app.NewModels(e.cfg)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Addr:              e.cfg.Addr(),
		Handler:           app.New(e.logger, e.cfg, e.pool, models, e.reg),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	defer srv.Close()

	ln, err := net.Listen("tcp", srv.Addr)
	if err != nil {
		return fmt.Errorf("listening: %w", err)
	}
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(ln) }()
	e.logger.Info("server started", "addr", srv.Addr)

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
		e.logger.Info("server stopped")
		return nil
	}
}

// addUser creates an account and prints a random temporary password once.
// There is no register page — this command is the way to create accounts.
// It never accepts a password argument: argv leaks into the shell history
// and the process list.
func addUser(ctx context.Context, pool *pgxpool.Pool, email, name string, stdout io.Writer) error {
	// 18 random bytes encode to 24 base64url characters.
	raw := make([]byte, 18)
	rand.Read(raw) // crypto/rand.Read never returns an error (Go 1.24+).
	password := base64.RawURLEncoding.EncodeToString(raw)

	users := user.NewService(user.NewRepo(pool))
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
