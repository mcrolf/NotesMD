// Package httpapi serves the NotesMD REST API with Fiber, with the same contract as the Spring Boot API.
package httpapi

import (
	"context"
	"time"

	"github.com/gofiber/fiber/v3"
	recovermw "github.com/gofiber/fiber/v3/middleware/recover"

	"github.com/mcrolf/NotesMD/notes-app/backend-go/internal/auth"
	"github.com/mcrolf/NotesMD/notes-app/backend-go/internal/notes"
)

// maxBodyBytes fits the largest valid note: 1,000,000 characters, each escaped as \uXXXX, plus its title.
const maxBodyBytes = 8 << 20

// Dependencies are the services and settings the routes use.
type Dependencies struct {
	Auth              *auth.Service
	Notes             *notes.Service
	PingDatabase      func(context.Context) error
	AllowedOrigins    []string
	TrustForwardedFor bool
}

// New builds the Fiber app. A request that matches no route is refused as unauthenticated, like Spring Security does.
func New(deps Dependencies) *fiber.App {
	settings := fiber.Config{
		AppName:       "notesmd-api",
		BodyLimit:     maxBodyBytes,
		CaseSensitive: true,
		StrictRouting: true,
		JSONEncoder:   encodeJSON,
		ErrorHandler:  writeError,
		ReadTimeout:   time.Minute,
		IdleTimeout:   time.Minute,
	}
	if deps.TrustForwardedFor {
		settings.ProxyHeader = fiber.HeaderXForwardedFor
		settings.EnableIPValidation = true
	}
	app := fiber.New(settings)
	app.Use(recovermw.New(), securityHeaders, corsPolicy(deps.AllowedOrigins))

	health := healthHandler{pingDatabase: deps.PingDatabase}
	app.Get("/actuator/health", health.overall)
	app.Get("/actuator/health/liveness", health.liveness)
	app.Get("/actuator/health/readiness", health.readiness)

	accounts := authHandler{service: deps.Auth}
	app.Post("/api/auth/register", accounts.register)
	app.Post("/api/auth/login", accounts.login)

	app.Use("/api", requireAccessToken(deps.Auth))
	app.Post("/api/auth/sign-out-everywhere", accounts.signOutEverywhere)
	app.Delete("/api/auth/account", accounts.deleteAccount)

	notesAPI := noteHandler{service: deps.Notes}
	app.Get("/api/notes", notesAPI.list)
	app.Post("/api/notes", notesAPI.create)
	app.Get("/api/notes/archived", notesAPI.listArchived)
	app.Get("/api/notes/:id", notesAPI.get)
	app.Patch("/api/notes/:id", notesAPI.update)
	app.Delete("/api/notes/:id", notesAPI.delete)
	app.Post("/api/notes/:id/archive", notesAPI.archive)
	app.Post("/api/notes/:id/restore", notesAPI.restore)

	app.Use(func(fiber.Ctx) error { return errAuthenticationRequired })
	return app
}
