package migrations

import (
	"embed"
	"fmt"
	"hash/crc32"
	"io/fs"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// files holds the migrations. Never edit one that has shipped: databases that ran it would refuse to start.
//
//go:embed sql/*.sql
var files embed.FS

// migration is one SQL file, described the way Flyway describes it.
type migration struct {
	version     int
	description string
	script      string
	sql         string
	checksum    int32
}

func (m migration) versionText() string { return strconv.Itoa(m.version) }

// scriptName matches names such as V4__notes_archive.sql.
var scriptName = regexp.MustCompile(`^V(\d+)__(\w+)\.sql$`)

// embeddedMigrations returns the built-in migrations, oldest first.
func embeddedMigrations() ([]migration, error) {
	entries, err := fs.ReadDir(files, "sql")
	if err != nil {
		return nil, fmt.Errorf("list migrations: %w", err)
	}
	var migrations []migration
	for _, entry := range entries {
		parts := scriptName.FindStringSubmatch(entry.Name())
		if parts == nil {
			return nil, fmt.Errorf("migration %s must be named like V7__what_it_does.sql", entry.Name())
		}
		version, err := strconv.Atoi(parts[1])
		if err != nil {
			return nil, fmt.Errorf("migration %s: %w", entry.Name(), err)
		}
		content, err := files.ReadFile("sql/" + entry.Name())
		if err != nil {
			return nil, fmt.Errorf("read migration: %w", err)
		}
		migrations = append(migrations, migration{
			version:     version,
			description: strings.ReplaceAll(parts[2], "_", " "),
			script:      entry.Name(),
			sql:         string(content),
			checksum:    flywayChecksum(string(content)),
		})
	}
	slices.SortFunc(migrations, func(a, b migration) int { return a.version - b.version })
	return migrations, nil
}

// flywayChecksum is the CRC-32 that Flyway records: every line in UTF-8, without line endings.
func flywayChecksum(sql string) int32 {
	withoutLineEndings := strings.NewReplacer("\r", "", "\n", "").Replace(sql)
	return int32(crc32.ChecksumIEEE([]byte(withoutLineEndings)))
}
