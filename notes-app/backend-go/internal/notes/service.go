// Package notes owns a user's notes. Every query is scoped to the owner.
package notes

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Outcomes the HTTP layer turns into error responses.
var (
	ErrNotFound    = errors.New("note not found")
	ErrArchived    = errors.New("note is archived")
	ErrNotArchived = errors.New("note is not archived")
)

// Note is one Markdown note. ArchivedAt is nil while the note is active.
type Note struct {
	ID              uuid.UUID
	Title           string
	ContentMarkdown string
	CreatedAt       time.Time
	UpdatedAt       time.Time
	ArchivedAt      *time.Time
}

// Changes holds the note fields a request sets. Nil fields are left as they are.
type Changes struct {
	Title           *string
	ContentMarkdown *string
}

// Service reads and writes the notes table.
type Service struct{ pool *pgxpool.Pool }

// NewService returns a Service backed by the given pool.
func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

const noteColumns = `id, title, content_markdown, created_at, updated_at, archived_at`

// ListNewestFirst returns the owner's active notes.
func (s *Service) ListNewestFirst(ctx context.Context, ownerID uuid.UUID) ([]Note, error) {
	return s.list(ctx, `SELECT `+noteColumns+` FROM notes
		WHERE owner_id = $1 AND archived_at IS NULL ORDER BY created_at DESC`, ownerID)
}

// ListArchived returns the owner's archived notes, most recently archived first.
func (s *Service) ListArchived(ctx context.Context, ownerID uuid.UUID) ([]Note, error) {
	return s.list(ctx, `SELECT `+noteColumns+` FROM notes
		WHERE owner_id = $1 AND archived_at IS NOT NULL ORDER BY archived_at DESC`, ownerID)
}

func (s *Service) list(ctx context.Context, query string, ownerID uuid.UUID) ([]Note, error) {
	rows, err := s.pool.Query(ctx, query, ownerID)
	if err != nil {
		return nil, fmt.Errorf("list notes: %w", err)
	}
	list, err := pgx.CollectRows(rows, scanNote)
	if err != nil {
		return nil, fmt.Errorf("list notes: %w", err)
	}
	return list, nil
}

// Get returns one note, active or archived.
func (s *Service) Get(ctx context.Context, id, ownerID uuid.UUID) (Note, error) {
	return queryNote(ctx, s.pool, `SELECT `+noteColumns+` FROM notes WHERE id = $1 AND owner_id = $2`, id, ownerID)
}

// Create stores a new active note. Missing fields are stored as empty text.
func (s *Service) Create(ctx context.Context, ownerID uuid.UUID, changes Changes) (Note, error) {
	return queryNote(ctx, s.pool, `INSERT INTO notes (id, title, content_markdown, created_at, updated_at, owner_id)
		VALUES ($1, coalesce($2, ''), coalesce($3, ''), now(), now(), $4) RETURNING `+noteColumns,
		uuid.New(), changes.Title, changes.ContentMarkdown, ownerID)
}

// Update changes an active note. A request that changes nothing keeps updatedAt as it was.
func (s *Service) Update(ctx context.Context, id, ownerID uuid.UUID, changes Changes) (Note, error) {
	var updated Note
	err := s.withLockedNote(ctx, id, ownerID, func(tx pgx.Tx, note Note) error {
		if note.ArchivedAt != nil {
			return ErrArchived
		}
		updated = note
		if !changes.applyTo(&updated) {
			return nil
		}
		var err error
		updated, err = queryNote(ctx, tx, `UPDATE notes SET title = $2, content_markdown = $3, updated_at = now()
			WHERE id = $1 RETURNING `+noteColumns, id, updated.Title, updated.ContentMarkdown)
		return err
	})
	return updated, err
}

// applyTo sets the requested fields on note and reports whether any of them changed.
func (c Changes) applyTo(note *Note) bool {
	before := *note
	if c.Title != nil {
		note.Title = *c.Title
	}
	if c.ContentMarkdown != nil {
		note.ContentMarkdown = *c.ContentMarkdown
	}
	return note.Title != before.Title || note.ContentMarkdown != before.ContentMarkdown
}

// Archive moves an active note to the archive.
func (s *Service) Archive(ctx context.Context, id, ownerID uuid.UUID) error {
	return s.withLockedNote(ctx, id, ownerID, func(tx pgx.Tx, note Note) error {
		if note.ArchivedAt != nil {
			return ErrArchived
		}
		_, err := tx.Exec(ctx, `UPDATE notes SET archived_at = now(), updated_at = now() WHERE id = $1`, id)
		return err
	})
}

// Restore moves an archived note back to the active list.
func (s *Service) Restore(ctx context.Context, id, ownerID uuid.UUID) (Note, error) {
	var restored Note
	err := s.withLockedNote(ctx, id, ownerID, func(tx pgx.Tx, note Note) error {
		if note.ArchivedAt == nil {
			return ErrNotArchived
		}
		var err error
		restored, err = queryNote(ctx, tx, `UPDATE notes SET archived_at = NULL, updated_at = now()
			WHERE id = $1 RETURNING `+noteColumns, id)
		return err
	})
	return restored, err
}

// Delete permanently removes a note, which must be archived first.
func (s *Service) Delete(ctx context.Context, id, ownerID uuid.UUID) error {
	return s.withLockedNote(ctx, id, ownerID, func(tx pgx.Tx, note Note) error {
		if note.ArchivedAt == nil {
			return ErrNotArchived
		}
		_, err := tx.Exec(ctx, `DELETE FROM notes WHERE id = $1`, id)
		return err
	})
}

// withLockedNote runs change in a transaction that holds the owner's note, so its archive state cannot move.
func (s *Service) withLockedNote(
	ctx context.Context, id, ownerID uuid.UUID, change func(pgx.Tx, Note) error,
) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		note, err := queryNote(ctx, tx,
			`SELECT `+noteColumns+` FROM notes WHERE id = $1 AND owner_id = $2 FOR UPDATE`, id, ownerID)
		if err != nil {
			return err
		}
		return change(tx, note)
	})
}

// querier is the part of a pool or transaction that queryNote needs.
type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func queryNote(ctx context.Context, db querier, sql string, args ...any) (Note, error) {
	rows, err := db.Query(ctx, sql, args...)
	if err != nil {
		return Note{}, fmt.Errorf("query note: %w", err)
	}
	note, err := pgx.CollectExactlyOneRow(rows, scanNote)
	if errors.Is(err, pgx.ErrNoRows) {
		return Note{}, ErrNotFound
	}
	if err != nil {
		return Note{}, fmt.Errorf("query note: %w", err)
	}
	return note, nil
}

func scanNote(row pgx.CollectableRow) (Note, error) {
	var note Note
	err := row.Scan(&note.ID, &note.Title, &note.ContentMarkdown, &note.CreatedAt, &note.UpdatedAt, &note.ArchivedAt)
	return note, err
}
