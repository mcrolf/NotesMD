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
	Auth           *auth.Service
	Notes          *notes.Service
	PingDatabase   func(context.Context) error
	AllowedOrigins []string
	// TrustedProxies are the addresses and ranges whose X-Forwarded-* headers are believed. Empty means none.
	TrustedProxies []string
	// RequestTimeout limits how long a request may take after its body has arrived.
	RequestTimeout time.Duration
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
	if len(deps.TrustedProxies) > 0 {
		settings.TrustProxy = true
		settings.TrustProxyConfig = fiber.TrustProxyConfig{Proxies: deps.TrustedProxies}
		settings.ProxyHeader = fiber.HeaderXForwardedFor
		// Makes Fiber read the header from the right and skip trusted proxies, so a client cannot choose its address.
		settings.EnableIPValidation = true
	}
	app := fiber.New(settings)
	app.Use(recovermw.New(), securityHeaders, corsPolicy(deps.AllowedOrigins),
		limitDuration(deps.RequestTimeout))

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
