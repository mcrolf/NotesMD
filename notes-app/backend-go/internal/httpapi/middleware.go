package httpapi

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"

	"github.com/mcrolf/NotesMD/notes-app/backend-go/internal/auth"
)

// CORS policy, the same as SecurityConfig in the Spring Boot API.
const allowedMethods = "GET,POST,PATCH,PUT,DELETE,OPTIONS"

// userIDKey stores the authenticated user's id on the request.
type userIDKey struct{}

// securityHeaders sends Spring Security's default headers, including no-store for private notes.
func securityHeaders(c fiber.Ctx) error {
	c.Set(fiber.HeaderXContentTypeOptions, "nosniff")
	c.Set(fiber.HeaderXXSSProtection, "0")
	c.Set(fiber.HeaderCacheControl, "no-cache, no-store, max-age=0, must-revalidate")
	c.Set(fiber.HeaderPragma, "no-cache")
	c.Set(fiber.HeaderExpires, "0")
	c.Set(fiber.HeaderXFrameOptions, "DENY")
	return c.Next()
}

// corsPolicy refuses requests from origins that are not listed. Fiber's own middleware is not used because it
// rejects origins such as app://notesmd, and lets requests from unlisted origins run.
func corsPolicy(allowedOrigins []string) fiber.Handler {
	return func(c fiber.Ctx) error {
		c.Set(fiber.HeaderVary, "Origin, Access-Control-Request-Method, Access-Control-Request-Headers")
		origin := c.Get(fiber.HeaderOrigin)
		requestedMethod := c.Get(fiber.HeaderAccessControlRequestMethod)
		isPreflight := c.Method() == fiber.MethodOptions && origin != "" && requestedMethod != ""

		if origin != "" && origin != c.BaseURL() {
			if !slices.Contains(allowedOrigins, origin) {
				return refuseCORS(c)
			}
			c.Set(fiber.HeaderAccessControlAllowOrigin, origin)
		}
		if isPreflight {
			return answerPreflight(c, requestedMethod)
		}
		if c.Method() == fiber.MethodOptions && strings.HasPrefix(c.Path(), "/api/") {
			return c.SendStatus(fiber.StatusOK)
		}
		return c.Next()
	}
}

// limitDuration cancels database work that outlasts the limit, so a stuck database cannot hold requests forever.
func limitDuration(limit time.Duration) fiber.Handler {
	return func(c fiber.Ctx) error {
		ctx, cancel := context.WithTimeout(c.Context(), limit)
		defer cancel()
		c.SetContext(ctx)
		return c.Next()
	}
}

func answerPreflight(c fiber.Ctx, requestedMethod string) error {
	if !slices.Contains(strings.Split(allowedMethods, ","), requestedMethod) {
		c.Response().Header.Del(fiber.HeaderAccessControlAllowOrigin)
		return refuseCORS(c)
	}
	c.Set(fiber.HeaderAccessControlAllowMethods, allowedMethods)
	if requestedHeaders := c.Get(fiber.HeaderAccessControlRequestHeaders); requestedHeaders != "" {
		c.Set(fiber.HeaderAccessControlAllowHeaders, requestedHeaders)
	}
	return c.Status(fiber.StatusOK).Send(nil)
}

func refuseCORS(c fiber.Ctx) error {
	return c.Status(fiber.StatusForbidden).SendString("Invalid CORS request")
}

// requireAccessToken puts the token's user id on the request, or stops the request with 401.
func requireAccessToken(service *auth.Service) fiber.Handler {
	return func(c fiber.Ctx) error {
		token := bearerToken(c.Get(fiber.HeaderAuthorization))
		if token == "" {
			return errAuthenticationRequired
		}
		userID, err := service.LiveUserID(c.Context(), token)
		if err != nil {
			return err
		}
		fiber.Locals[uuid.UUID](c, userIDKey{}, userID)
		return c.Next()
	}
}

func authenticatedUserID(c fiber.Ctx) uuid.UUID {
	return fiber.Locals[uuid.UUID](c, userIDKey{})
}

func bearerToken(header string) string {
	const scheme = "Bearer "
	if len(header) < len(scheme) || !strings.EqualFold(header[:len(scheme)], scheme) {
		return ""
	}
	return strings.TrimSpace(header[len(scheme):])
}
