// Command backend-go is the Go Fiber version of the NotesMD API. The Spring Boot API still owns the database schema.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mcrolf/NotesMD/notes-app/backend-go/internal/auth"
	"github.com/mcrolf/NotesMD/notes-app/backend-go/internal/config"
	"github.com/mcrolf/NotesMD/notes-app/backend-go/internal/httpapi"
	"github.com/mcrolf/NotesMD/notes-app/backend-go/internal/notes"
)

// Server limits. The pool size matches HikariCP's default, so both APIs get the same database capacity.
const (
	maxDatabaseConnections = 10
	shutdownTimeout        = 10 * time.Second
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
	pool, err := openDatabase(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	throttle := auth.NewLoginThrottle(cfg.LoginMaxFailures, cfg.LoginLockout)
	app := httpapi.New(httpapi.Dependencies{
		Auth:              auth.NewService(pool, tokens, throttle, cfg.RegistrationEnabled),
		Notes:             notes.NewService(pool),
		PingDatabase:      pool.Ping,
		AllowedOrigins:    cfg.AllowedOrigins,
		TrustForwardedFor: cfg.TrustForwardedFor,
	})
	slog.Info("API listening", "address", cfg.ListenAddress)
	return app.Listen(cfg.ListenAddress, fiber.ListenConfig{
		DisableStartupMessage: true,
		GracefulContext:       ctx,
		ShutdownTimeout:       shutdownTimeout,
	})
}

// openDatabase connects and checks that the Spring Boot API's migrations have created the columns used here.
func openDatabase(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	poolConfig, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse database URL: %w", err)
	}
	poolConfig.MaxConns = maxDatabaseConnections
	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	_, err = pool.Exec(ctx, `SELECT u.tokens_valid_after, n.archived_at
		FROM users u JOIN notes n ON n.owner_id = u.id LIMIT 0`)
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("check database schema (start the Spring Boot API once to create it): %w", err)
	}
	return pool, nil
}
