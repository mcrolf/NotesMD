package httpapi

import (
	"context"
	"time"

	"github.com/gofiber/fiber/v3"
)

const databasePingTimeout = 3 * time.Second

// healthHandler serves the health paths that Compose and the NotesMD app already call.
type healthHandler struct {
	pingDatabase func(context.Context) error
}

type healthResponse struct {
	Status string   `json:"status"`
	Groups []string `json:"groups,omitempty"`
}

// overall reports 503 when the database does not answer.
func (h healthHandler) overall(c fiber.Ctx) error {
	ctx, cancel := context.WithTimeout(c.Context(), databasePingTimeout)
	defer cancel()
	response := healthResponse{Status: "UP", Groups: []string{"liveness", "readiness"}}
	if h.pingDatabase(ctx) != nil {
		response.Status = "DOWN"
		c.Status(fiber.StatusServiceUnavailable)
	}
	return c.JSON(response)
}

func (healthHandler) liveness(c fiber.Ctx) error { return c.JSON(healthResponse{Status: "UP"}) }

func (healthHandler) readiness(c fiber.Ctx) error { return c.JSON(healthResponse{Status: "UP"}) }
