package migrations

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/mcrolf/NotesMD/notes-app/backend-go/internal/testdb"
)

// flywayChecksums are what the Spring Boot API recorded for V1 to V6 in a real database.
var flywayChecksums = []int32{1765719922, 2012271416, 1632410148, 415627016, -1018089248, 731849867}

func TestChecksumsMatchFlyway(t *testing.T) {
	migrations := embedded(t)
	for i, want := range flywayChecksums {
		if got := migrations[i]; got.checksum != want || got.version != i+1 {
			t.Errorf("%s: checksum = %d, want %d", got.script, got.checksum, want)
		}
	}
}

// Both APIs carry the same files while the Spring Boot API is still in this repository.
func TestFilesMatchTheSpringBootAPI(t *testing.T) {
	directory := filepath.Join("..", "..", "..", "backend", "src", "main", "resources", "db", "migration")
	scripts, err := filepath.Glob(filepath.Join(directory, "*.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if len(scripts) == 0 {
		t.Skip("the Spring Boot API is not here")
	}
	if own := embedded(t); len(scripts) != len(own) {
		t.Errorf("Spring Boot has %d migrations, Go has %d", len(scripts), len(own))
	}
	for _, path := range scripts {
		theirs, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		ours, err := files.ReadFile("sql/" + filepath.Base(path))
		if err != nil || string(ours) != string(theirs) {
			t.Errorf("%s differs from the Spring Boot copy (%v)", filepath.Base(path), err)
		}
	}
}

func TestApplyBuildsAnEmptyDatabaseOnce(t *testing.T) {
	databaseURL := testdb.New(t)
	for range 2 {
		if err := Apply(t.Context(), databaseURL); err != nil {
			t.Fatal(err)
		}
	}
	conn := connect(t, databaseURL)
	if got, want := appliedScripts(t, conn), scripts(embedded(t)); !slices.Equal(got, want) {
		t.Errorf("history = %q, want %q", got, want)
	}
	exec(t, conn, `SELECT u.tokens_valid_after, n.archived_at FROM users u JOIN notes n ON n.owner_id = u.id`)
}

func TestApplyFromSeveralCopiesAtOnce(t *testing.T) {
	databaseURL := testdb.New(t)
	var copies sync.WaitGroup
	for range 4 {
		copies.Go(func() {
			if err := Apply(t.Context(), databaseURL); err != nil {
				t.Error(err)
			}
		})
	}
	copies.Wait()
	if got := appliedScripts(t, connect(t, databaseURL)); len(got) != len(embedded(t)) {
		t.Errorf("history = %q", got)
	}
}

// An upgrade keeps the notes that are already there.
func TestApplyUpgradesAnOlderDatabase(t *testing.T) {
	databaseURL := testdb.New(t)
	conn := connect(t, databaseURL)
	exec(t, conn, createHistoryTable)
	for _, m := range embedded(t)[:3] {
		if err := run(t.Context(), conn, m); err != nil {
			t.Fatal(err)
		}
	}
	exec(t, conn, `INSERT INTO notes (id, title, content_markdown, created_at, updated_at, owner_id)
		VALUES (gen_random_uuid(), 'kept', '', now(), now(), '00000000-0000-4000-8000-000000000001')`)

	if err := Apply(t.Context(), databaseURL); err != nil {
		t.Fatal(err)
	}
	var title string
	if err := conn.QueryRow(t.Context(), `SELECT title FROM notes WHERE archived_at IS NULL`).Scan(&title); err != nil || title != "kept" {
		t.Errorf("title = %q, %v", title, err)
	}
}

func TestApplyContinuesAfterAFlywayBaseline(t *testing.T) {
	databaseURL := testdb.New(t)
	conn := connect(t, databaseURL)
	exec(t, conn, embedded(t)[0].sql)
	exec(t, conn, createHistoryTable)
	exec(t, conn, `INSERT INTO flyway_schema_history VALUES
		(1, '1', '<< Flyway Baseline >>', 'BASELINE', '<< Flyway Baseline >>', NULL, 'notes', now(), 0, true)`)
	if err := Apply(t.Context(), databaseURL); err != nil {
		t.Fatal(err)
	}
	if got := appliedScripts(t, conn); len(got) != len(embedded(t)) {
		t.Errorf("history = %q", got)
	}
}

func TestApplyAcceptsANewerDatabase(t *testing.T) {
	databaseURL := testdb.New(t)
	if err := Apply(t.Context(), databaseURL); err != nil {
		t.Fatal(err)
	}
	exec(t, connect(t, databaseURL), `INSERT INTO flyway_schema_history VALUES
		(99, '99', 'later', 'SQL', 'V99__later.sql', 1, 'notes', now(), 0, true)`)
	if err := Apply(t.Context(), databaseURL); err != nil {
		t.Error(err)
	}
}

func TestApplyRefusesAnUnclearHistory(t *testing.T) {
	for name, tc := range map[string]struct{ damage, wantError string }{
		"failed migration":  {`UPDATE flyway_schema_history SET success = false WHERE version = '6'`, "failed earlier"},
		"changed migration": {`UPDATE flyway_schema_history SET checksum = 1 WHERE version = '4'`, "not the same"},
		"missing migration": {`DELETE FROM flyway_schema_history WHERE version = '4'`, "never ran"},
		"no history":        {`DROP TABLE flyway_schema_history`, "no migration history"},
	} {
		t.Run(name, func(t *testing.T) {
			databaseURL := testdb.New(t)
			if err := Apply(t.Context(), databaseURL); err != nil {
				t.Fatal(err)
			}
			exec(t, connect(t, databaseURL), tc.damage)
			if err := Apply(t.Context(), databaseURL); err == nil || !strings.Contains(err.Error(), tc.wantError) {
				t.Errorf("error = %v, want %q", err, tc.wantError)
			}
		})
	}
}

// A migration that breaks halfway leaves no tables and no history line behind.
func TestRunUndoesABrokenMigration(t *testing.T) {
	conn := connect(t, testdb.New(t))
	exec(t, conn, createHistoryTable)
	broken := migration{version: 1, script: "V1__broken.sql", sql: "CREATE TABLE half (id INT); SELECT nope;"}
	if err := run(t.Context(), conn, broken); err == nil {
		t.Fatal("a broken migration succeeded")
	}
	var tableExists bool
	if err := conn.QueryRow(t.Context(), `SELECT to_regclass('half') IS NOT NULL`).Scan(&tableExists); err != nil || tableExists {
		t.Errorf("table exists = %t, %v", tableExists, err)
	}
	if got := appliedScripts(t, conn); len(got) != 0 {
		t.Errorf("history = %q", got)
	}
}

func embedded(t *testing.T) []migration {
	t.Helper()
	migrations, err := embeddedMigrations()
	if err != nil {
		t.Fatal(err)
	}
	return migrations
}

func scripts(migrations []migration) []string {
	var names []string
	for _, m := range migrations {
		names = append(names, m.script)
	}
	return names
}

func appliedScripts(t *testing.T, conn *pgx.Conn) []string {
	t.Helper()
	rows, err := conn.Query(t.Context(), `SELECT script FROM flyway_schema_history WHERE type = 'SQL' OR type = 'BASELINE' ORDER BY installed_rank`)
	if err != nil {
		t.Fatal(err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return names
}

func connect(t *testing.T, databaseURL string) *pgx.Conn {
	t.Helper()
	conn, err := pgx.Connect(t.Context(), databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(context.Background()) })
	return conn
}

func exec(t *testing.T, conn *pgx.Conn, sql string) {
	t.Helper()
	if _, err := conn.Exec(t.Context(), sql); err != nil {
		t.Fatal(err)
	}
}
