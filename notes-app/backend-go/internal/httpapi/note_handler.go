package httpapi

import (
	"errors"
	"fmt"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"

	"github.com/mcrolf/NotesMD/notes-app/backend-go/internal/notes"
)

// Note size limits, in UTF-16 units.
const (
	maxTitleLength   = 500
	maxContentLength = 1_000_000
)

// noteHandler serves /api/notes for the authenticated user.
type noteHandler struct{ service *notes.Service }

// noteRequest is the body of create and update. A missing or null field is left unset.
type noteRequest struct {
	Title           *string `json:"title"`
	ContentMarkdown *string `json:"contentMarkdown"`
}

type noteResponse struct {
	ID              uuid.UUID `json:"id"`
	Title           string    `json:"title"`
	ContentMarkdown string    `json:"contentMarkdown"`
	CreatedAt       instant   `json:"createdAt"`
	UpdatedAt       instant   `json:"updatedAt"`
	ArchivedAt      *instant  `json:"archivedAt"`
}

func (h noteHandler) list(c fiber.Ctx) error {
	list, err := h.service.ListNewestFirst(c.Context(), authenticatedUserID(c))
	if err != nil {
		return err
	}
	return c.JSON(toNoteResponses(list))
}

func (h noteHandler) listArchived(c fiber.Ctx) error {
	list, err := h.service.ListArchived(c.Context(), authenticatedUserID(c))
	if err != nil {
		return err
	}
	return c.JSON(toNoteResponses(list))
}

func (h noteHandler) get(c fiber.Ctx) error {
	id, err := noteID(c)
	if err != nil {
		return err
	}
	note, err := h.service.Get(c.Context(), id, authenticatedUserID(c))
	if err != nil {
		return describeNoteError(err, id)
	}
	return c.JSON(toNoteResponse(note))
}

func (h noteHandler) create(c fiber.Ctx) error {
	changes, err := readNoteChanges(c)
	if err != nil {
		return err
	}
	note, err := h.service.Create(c.Context(), authenticatedUserID(c), changes)
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(toNoteResponse(note))
}

func (h noteHandler) update(c fiber.Ctx) error {
	id, err := noteID(c)
	if err != nil {
		return err
	}
	changes, err := readNoteChanges(c)
	if err != nil {
		return err
	}
	note, err := h.service.Update(c.Context(), id, authenticatedUserID(c), changes)
	if err != nil {
		return describeNoteError(err, id)
	}
	return c.JSON(toNoteResponse(note))
}

func (h noteHandler) archive(c fiber.Ctx) error {
	id, err := noteID(c)
	if err != nil {
		return err
	}
	if err := h.service.Archive(c.Context(), id, authenticatedUserID(c)); err != nil {
		return describeNoteError(err, id)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h noteHandler) restore(c fiber.Ctx) error {
	id, err := noteID(c)
	if err != nil {
		return err
	}
	note, err := h.service.Restore(c.Context(), id, authenticatedUserID(c))
	if err != nil {
		return describeNoteError(err, id)
	}
	return c.JSON(toNoteResponse(note))
}

func (h noteHandler) delete(c fiber.Ctx) error {
	id, err := noteID(c)
	if err != nil {
		return err
	}
	if err := h.service.Delete(c.Context(), id, authenticatedUserID(c)); err != nil {
		return describeNoteError(err, id)
	}
	return c.SendStatus(fiber.StatusNoContent)
}

// noteID reads the note id from the path. Anything but a hyphenated UUID counts as an unknown route.
func noteID(c fiber.Ctx) (uuid.UUID, error) {
	const hyphenatedLength = 36
	text := c.Params("id")
	id, err := uuid.Parse(text)
	if err != nil || len(text) != hyphenatedLength {
		return uuid.Nil, errAuthenticationRequired
	}
	return id, nil
}

func readNoteChanges(c fiber.Ctx) (notes.Changes, error) {
	request, err := decodeJSONBody[noteRequest](c)
	if err != nil {
		return notes.Changes{}, err
	}
	fieldErrors := map[string]string{}
	if request.Title != nil && javaLength(*request.Title) > maxTitleLength {
		fieldErrors["title"] = fmt.Sprintf("title must be at most %d characters", maxTitleLength)
	}
	if request.ContentMarkdown != nil && javaLength(*request.ContentMarkdown) > maxContentLength {
		fieldErrors["contentMarkdown"] = fmt.Sprintf("content must be at most %d characters", maxContentLength)
	}
	if len(fieldErrors) > 0 {
		return notes.Changes{}, validationFailed(fieldErrors)
	}
	return notes.Changes{Title: request.Title, ContentMarkdown: request.ContentMarkdown}, nil
}

// describeNoteError names the note id in a 404, as the Spring Boot API does.
func describeNoteError(err error, id uuid.UUID) error {
	if errors.Is(err, notes.ErrNotFound) {
		return errorResponse{Status: 404, Reason: "Not Found", Message: "Note not found: " + id.String()}
	}
	return err
}

func toNoteResponses(list []notes.Note) []noteResponse {
	responses := make([]noteResponse, len(list))
	for i, note := range list {
		responses[i] = toNoteResponse(note)
	}
	return responses
}

func toNoteResponse(note notes.Note) noteResponse {
	return noteResponse{
		ID:              note.ID,
		Title:           note.Title,
		ContentMarkdown: note.ContentMarkdown,
		CreatedAt:       instant(note.CreatedAt),
		UpdatedAt:       instant(note.UpdatedAt),
		ArchivedAt:      (*instant)(note.ArchivedAt),
	}
}
