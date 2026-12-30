// Package migrations creates and updates the database tables.
//
// It keeps its record in flyway_schema_history, the table the Spring Boot API uses. Both APIs then agree on what
// has run, so either one can start first on the same database.
package migrations

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
)

// lockID names the PostgreSQL advisory lock that keeps two copies of the API from migrating at once.
const lockID = 5_317_204_681

// errNoHistory means the tables were not made by a migration, so it is unknown which ones still have to run.
var errNoHistory = errors.New("the database has NotesMD tables but no migration history; " +
	"start the Spring Boot API once to adopt it")

const createHistoryTable = `CREATE TABLE flyway_schema_history (
	installed_rank INTEGER NOT NULL CONSTRAINT flyway_schema_history_pk PRIMARY KEY,
	version VARCHAR(50),
	description VARCHAR(200) NOT NULL,
	type VARCHAR(20) NOT NULL,
	script VARCHAR(1000) NOT NULL,
	checksum INTEGER,
	installed_by VARCHAR(100) NOT NULL,
	installed_on TIMESTAMP NOT NULL DEFAULT now(),
	execution_time INTEGER NOT NULL,
	success BOOLEAN NOT NULL
);
CREATE INDEX flyway_schema_history_s_idx ON flyway_schema_history (success);`

// Apply runs every migration the database does not have yet. It changes nothing when the history looks wrong.
func Apply(ctx context.Context, databaseURL string) error {
	available, err := embeddedMigrations()
	if err != nil {
		return err
	}
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		return fmt.Errorf("connect to migrate the database: %w", err)
	}
	// Closing the connection also releases the lock.
	defer conn.Close(context.WithoutCancel(ctx))
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, int64(lockID)); err != nil {
		return fmt.Errorf("wait for the migration lock: %w", err)
	}
	if err := ensureHistoryTable(ctx, conn); err != nil {
		return err
	}
	applied, err := readHistory(ctx, conn)
	if err != nil {
		return err
	}
	pending, err := applied.pending(available)
	if err != nil {
		return err
	}
	for _, next := range pending {
		if err := run(ctx, conn, next); err != nil {
			return fmt.Errorf("run migration %s: %w", next.script, err)
		}
		slog.Info("Applied database migration", "script", next.script)
	}
	return nil
}

// ensureHistoryTable creates the history table in an empty database.
func ensureHistoryTable(ctx context.Context, conn *pgx.Conn) error {
	var hasHistory, hasTables bool
	err := conn.QueryRow(ctx, `SELECT to_regclass('flyway_schema_history') IS NOT NULL,
		to_regclass('notes') IS NOT NULL OR to_regclass('users') IS NOT NULL`).Scan(&hasHistory, &hasTables)
	if err != nil {
		return fmt.Errorf("look for migration history: %w", err)
	}
	if hasHistory {
		return nil
	}
	if hasTables {
		return errNoHistory
	}
	if _, err := conn.Exec(ctx, createHistoryTable); err != nil {
		return fmt.Errorf("create migration history: %w", err)
	}
	return nil
}

// run applies one migration and records it, or does neither.
func run(ctx context.Context, conn *pgx.Conn, next migration) error {
	return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		started := time.Now()
		if _, err := tx.Exec(ctx, next.sql); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO flyway_schema_history
			(installed_rank, version, description, type, script, checksum, installed_by, execution_time, success)
			SELECT coalesce(max(installed_rank), 0) + 1, $1, $2, 'SQL', $3, $4, current_user, $5, true
			FROM flyway_schema_history`,
			next.versionText(), next.description, next.script, next.checksum, time.Since(started).Milliseconds())
		return err
	})
}
