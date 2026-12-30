// Command backend-go is the Go Fiber version of the NotesMD API.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mcrolf/NotesMD/notes-app/backend-go/internal/auth"
	"github.com/mcrolf/NotesMD/notes-app/backend-go/internal/config"
	"github.com/mcrolf/NotesMD/notes-app/backend-go/internal/httpapi"
	"github.com/mcrolf/NotesMD/notes-app/backend-go/internal/migrations"
	"github.com/mcrolf/NotesMD/notes-app/backend-go/internal/notes"
)

// Server limits. The pool size matches HikariCP's default, so both APIs get the same database capacity.
// PostgreSQL gives up after the request has, so it only stops work that nobody waits for anymore.
const (
	maxDatabaseConnections   = 10
	databaseConnectTimeout   = 5 * time.Second
	requestTimeout           = 10 * time.Second
	databaseStatementTimeout = 15 * time.Second
	shutdownTimeout          = 10 * time.Second
)

func main() {
	if err := run(); err != nil {
		slog.Error("API stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	tokens, err := auth.NewTokenService(cfg.JWTSecret, cfg.JWTIssuer, cfg.AccessTokenTTL)
	if err != nil {
		return err
	}
	if err := migrations.Apply(ctx, cfg.DatabaseURL); err != nil {
		return err
	}
	pool, err := openDatabase(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	throttle := auth.NewLoginThrottle(cfg.LoginMaxFailures, cfg.LoginLockout)
	app := httpapi.New(httpapi.Dependencies{
		Auth:           auth.NewService(pool, tokens, throttle, cfg.RegistrationEnabled),
		Notes:          notes.NewService(pool),
		PingDatabase:   pool.Ping,
		AllowedOrigins: cfg.AllowedOrigins,
		TrustedProxies: cfg.TrustedProxies,
		RequestTimeout: requestTimeout,
	})
	slog.Info("API listening", "address", cfg.ListenAddress)
	return app.Listen(cfg.ListenAddress, fiber.ListenConfig{
		DisableStartupMessage: true,
		GracefulContext:       ctx,
		ShutdownTimeout:       shutdownTimeout,
	})
}

// openDatabase opens the connection pool. No connection waits forever for PostgreSQL.
func openDatabase(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	poolConfig, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse database URL: %w", err)
	}
	poolConfig.MaxConns = maxDatabaseConnections
	poolConfig.ConnConfig.ConnectTimeout = databaseConnectTimeout
	poolConfig.ConnConfig.RuntimeParams["statement_timeout"] =
		strconv.FormatInt(databaseStatementTimeout.Milliseconds(), 10)
	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	return pool, nil
}
