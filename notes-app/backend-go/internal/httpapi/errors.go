package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"strconv"

	"github.com/gofiber/fiber/v3"

	"github.com/mcrolf/NotesMD/notes-app/backend-go/internal/auth"
	"github.com/mcrolf/NotesMD/notes-app/backend-go/internal/notes"
)

// errorResponse is the JSON body of every API error. FieldErrors is null unless validation failed.
type errorResponse struct {
	Status      int               `json:"status"`
	Reason      string            `json:"error"`
	Message     string            `json:"message"`
	FieldErrors map[string]string `json:"fieldErrors"`
}

func (e errorResponse) Error() string { return e.Message }

// Errors that start in the HTTP layer.
var (
	errAuthenticationRequired = errorResponse{Status: 401, Reason: "Unauthorized", Message: "Authentication required"}
	errMalformedBody          = errorResponse{Status: 400, Reason: "Bad Request", Message: "Malformed request body"}
	errInternal               = errorResponse{Status: 500, Reason: "Internal Server Error", Message: "Something went wrong on the server"}
	errTimedOut               = errorResponse{Status: 503, Reason: "Service Unavailable", Message: "The server took too long to answer; try again"}
)

// serviceErrors maps service outcomes to the Spring Boot API's responses.
var serviceErrors = map[error]errorResponse{
	auth.ErrInvalidToken:         {Status: 401, Reason: "Unauthorized", Message: "Invalid or expired token"},
	auth.ErrInvalidCredentials:   {Status: 401, Reason: "Unauthorized", Message: "Invalid username or password"},
	auth.ErrRegistrationDisabled: {Status: 403, Reason: "Forbidden", Message: "Registration is disabled on this server"},
	auth.ErrDuplicateUsername:    {Status: 409, Reason: "Conflict", Message: "Username already taken"},
	notes.ErrArchived:            {Status: 409, Reason: "Conflict", Message: "Note is archived; restore it first"},
	notes.ErrNotArchived:         {Status: 409, Reason: "Conflict", Message: "Note is not archived; archive it first"},
}

func validationFailed(fieldErrors map[string]string) error {
	return errorResponse{Status: 400, Reason: "Bad Request", Message: "Validation failed", FieldErrors: fieldErrors}
}

// writeError is Fiber's error handler. Unexpected errors are logged and hidden from the client.
func writeError(c fiber.Ctx, err error) error {
	response := responseFor(err)
	var lockedOut auth.TooManyLoginAttemptsError
	if errors.As(err, &lockedOut) {
		c.Set(fiber.HeaderRetryAfter, strconv.Itoa(int(lockedOut.RetryAfter.Seconds())))
	}
	if response.Status >= fiber.StatusInternalServerError {
		slog.Error("Request failed", "method", c.Method(), "route", c.Route().Path, "error", err)
	}
	return c.Status(response.Status).JSON(response)
}

func responseFor(err error) errorResponse {
	var response errorResponse
	if errors.As(err, &response) {
		return response
	}
	for known, mapped := range serviceErrors {
		if errors.Is(err, known) {
			return mapped
		}
	}
	var lockedOut auth.TooManyLoginAttemptsError
	if errors.As(err, &lockedOut) {
		return errorResponse{Status: 429, Reason: "Too Many Requests", Message: "Too many failed sign-in attempts; try again later"}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return errTimedOut
	}
	var fiberError *fiber.Error
	if errors.As(err, &fiberError) && fiberError.Code < fiber.StatusInternalServerError {
		return errorResponse{Status: fiberError.Code, Reason: fiberError.Message, Message: fiberError.Message}
	}
	return errInternal
}
