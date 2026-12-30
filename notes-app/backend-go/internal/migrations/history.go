package migrations

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"

	"github.com/jackc/pgx/v5"
)

// history is what flyway_schema_history says has run.
type history struct {
	// baseline is the version Flyway assumed when it adopted a database that already had tables, or 0.
	baseline int
	// checksums holds the recorded checksum of each applied version. It is nil when none was recorded.
	checksums map[int]*int32
	newest    int
}

// historyRow is one line of flyway_schema_history that has a version.
type historyRow struct {
	Version  string
	Type     string
	Script   string
	Checksum *int32
	Success  bool
}

func readHistory(ctx context.Context, conn *pgx.Conn) (history, error) {
	rows, err := conn.Query(ctx, `SELECT version, type, script, checksum, success FROM flyway_schema_history
		WHERE version IS NOT NULL ORDER BY installed_rank`)
	if err != nil {
		return history{}, fmt.Errorf("read migration history: %w", err)
	}
	recorded, err := pgx.CollectRows(rows, pgx.RowToStructByPos[historyRow])
	if err != nil {
		return history{}, fmt.Errorf("read migration history: %w", err)
	}
	applied := history{checksums: map[int]*int32{}}
	for _, row := range recorded {
		if err := applied.add(row); err != nil {
			return history{}, err
		}
	}
	return applied, nil
}

func (h *history) add(row historyRow) error {
	if !row.Success {
		return fmt.Errorf("migration %s failed earlier; restore a backup before you try again", row.Script)
	}
	version, err := strconv.Atoi(row.Version)
	if err != nil {
		return fmt.Errorf("migration history has an unknown version %q", row.Version)
	}
	if row.Type == "BASELINE" {
		h.baseline = version
	} else {
		h.checksums[version] = row.Checksum
	}
	h.newest = max(h.newest, version)
	return nil
}

// pending returns the migrations that still have to run. It refuses a history with a gap or a changed migration.
func (h *history) pending(available []migration) ([]migration, error) {
	var pending []migration
	for _, m := range available {
		checksum, applied := h.checksums[m.version]
		switch {
		case applied && checksum != nil && *checksum != m.checksum:
			return nil, fmt.Errorf("migration %s is not the same as the one this database ran", m.script)
		case applied || m.version <= h.baseline:
			continue
		case m.version < h.newest:
			return nil, fmt.Errorf("migration %s never ran, but a newer one did", m.script)
		}
		pending = append(pending, m)
	}
	if newestKnown := available[len(available)-1].version; h.newest > newestKnown {
		slog.Warn("The database is newer than this version of the API", "database", h.newest, "api", newestKnown)
	}
	return pending, nil
}
