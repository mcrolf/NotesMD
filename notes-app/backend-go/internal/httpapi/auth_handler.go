package httpapi

import (
	"fmt"
	"strings"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"

	"github.com/mcrolf/NotesMD/notes-app/backend-go/internal/auth"
)

// deleteAccountPhrase must be typed to delete an account.
const deleteAccountPhrase = "delete my account"

// authHandler serves /api/auth.
type authHandler struct{ service *auth.Service }

type authCredentialsRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type authRegisterResponse struct {
	UserID   uuid.UUID `json:"userId"`
	Username string    `json:"username"`
}

type loginResponse struct {
	AccessToken string `json:"accessToken"`
	TokenType   string `json:"tokenType"`
	ExpiresIn   int64  `json:"expiresIn"`
	Username    string `json:"username"`
}

type deleteAccountRequest struct {
	Confirmation string `json:"confirmation"`
}

func (h authHandler) register(c fiber.Ctx) error {
	credentials, err := readCredentials(c)
	if err != nil {
		return err
	}
	userID, username, err := h.service.Register(c.Context(), credentials.Username, credentials.Password)
	if err != nil {
		return err
	}
	return c.Status(fiber.StatusCreated).JSON(authRegisterResponse{UserID: userID, Username: username})
}

func (h authHandler) login(c fiber.Ctx) error {
	credentials, err := readCredentials(c)
	if err != nil {
		return err
	}
	// Fiber reuses request memory, and the login throttle keeps the address after the request ends.
	clientAddress := strings.Clone(c.IP())
	session, err := h.service.Login(c.Context(), credentials.Username, credentials.Password, clientAddress)
	if err != nil {
		return err
	}
	return c.JSON(loginResponse{
		AccessToken: session.AccessToken,
		TokenType:   "Bearer",
		ExpiresIn:   int64(session.ExpiresIn.Seconds()),
		Username:    session.Username,
	})
}

func (h authHandler) signOutEverywhere(c fiber.Ctx) error {
	if err := h.service.SignOutEverywhere(c.Context(), authenticatedUserID(c)); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func (h authHandler) deleteAccount(c fiber.Ctx) error {
	request, err := decodeJSONBody[deleteAccountRequest](c)
	if err != nil {
		return err
	}
	if strings.TrimSpace(request.Confirmation) == "" {
		return validationFailed(map[string]string{"confirmation": "confirmation is required"})
	}
	if request.Confirmation != deleteAccountPhrase {
		message := fmt.Sprintf("Type %q to confirm", deleteAccountPhrase)
		return validationFailed(map[string]string{"confirmation": message})
	}
	if err := h.service.DeleteAccount(c.Context(), authenticatedUserID(c)); err != nil {
		return err
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func readCredentials(c fiber.Ctx) (authCredentialsRequest, error) {
	credentials, err := decodeJSONBody[authCredentialsRequest](c)
	if err != nil {
		return credentials, err
	}
	fieldErrors := map[string]string{}
	checkCredential(fieldErrors, "username", credentials.Username, 3, 255)
	checkCredential(fieldErrors, "password", credentials.Password, 8, 128)
	if len(fieldErrors) > 0 {
		return credentials, validationFailed(fieldErrors)
	}
	return credentials, nil
}

// checkCredential adds a message to fieldErrors when value is blank or its length is out of range.
func checkCredential(fieldErrors map[string]string, field, value string, shortest, longest int) {
	if strings.TrimSpace(value) == "" {
		fieldErrors[field] = "must not be blank"
		return
	}
	if length := javaLength(value); length < shortest || length > longest {
		fieldErrors[field] = fmt.Sprintf("size must be between %d and %d", shortest, longest)
	}
}
