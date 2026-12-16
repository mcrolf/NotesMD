package httpapi

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/gofiber/fiber/v3"
)

// instant prints a time the way Java prints an Instant: UTC, with 0, 3, 6, or 9 fraction digits.
type instant time.Time

func (i instant) MarshalJSON() ([]byte, error) {
	moment := time.Time(i).UTC()
	layout := "2006-01-02T15:04:05.000000000Z"
	switch nanos := moment.Nanosecond(); {
	case nanos == 0:
		layout = "2006-01-02T15:04:05Z"
	case nanos%1_000_000 == 0:
		layout = "2006-01-02T15:04:05.000Z"
	case nanos%1_000 == 0:
		layout = "2006-01-02T15:04:05.000000Z"
	}
	return []byte(`"` + moment.Format(layout) + `"`), nil
}

// encodeJSON leaves <, >, and & as they are. Go escapes them by default, which makes Markdown bodies longer.
func encodeJSON(value any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte("\n")), nil
}

// decodeJSONBody reads the request body. The body is copied, so the result may outlive the request.
func decodeJSONBody[T any](c fiber.Ctx) (T, error) {
	var body *T
	mediaType, _, _ := strings.Cut(c.Get(fiber.HeaderContentType), ";")
	if !strings.EqualFold(strings.TrimSpace(mediaType), fiber.MIMEApplicationJSON) {
		return *new(T), errAuthenticationRequired // Spring Security hides 415 responses behind a 401.
	}
	if err := json.Unmarshal(c.BodyRaw(), &body); err != nil || body == nil {
		return *new(T), errMalformedBody
	}
	return *body, nil
}

// javaLength counts UTF-16 units, the unit of the Spring Boot API's length limits.
func javaLength(text string) int {
	length := 0
	for _, r := range text {
		length += utf16.RuneLen(r)
	}
	return length
}
