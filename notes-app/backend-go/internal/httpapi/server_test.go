package httpapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mcrolf/NotesMD/notes-app/backend-go/internal/auth"
)

// request describes one call to an app whose database must not be reached.
type request struct {
	method, path, body string
	headers            map[string]string
}

func send(t *testing.T, r request) (*http.Response, string) {
	t.Helper()
	tokens, err := auth.NewTokenService(strings.Repeat("k", 64), "notesmd-api", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	app := New(Dependencies{
		Auth:           auth.NewService(nil, tokens, auth.NewLoginThrottle(5, time.Minute), true),
		PingDatabase:   func(context.Context) error { return errors.New("database is down") },
		AllowedOrigins: []string{"app://notesmd", "null"},
		RequestTimeout: time.Minute,
	})
	httpRequest := httptest.NewRequest(r.method, r.path, strings.NewReader(r.body))
	for name, value := range r.headers {
		httpRequest.Header.Set(name, value)
	}
	response, err := app.Test(httpRequest)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response, string(body)
}

func TestResponsesWithoutADatabase(t *testing.T) {
	jsonBody := map[string]string{"Content-Type": "application/json"}
	const (
		loginRequired = `{"status":401,"error":"Unauthorized","message":"Authentication required","fieldErrors":null}`
		badToken      = `{"status":401,"error":"Unauthorized","message":"Invalid or expired token","fieldErrors":null}`
		malformed     = `{"status":400,"error":"Bad Request","message":"Malformed request body","fieldErrors":null}`
	)
	for name, tc := range map[string]struct {
		request    request
		wantStatus int
		wantBody   string
	}{
		"notes need a token":       {request{method: "GET", path: "/api/notes"}, 401, loginRequired},
		"a bad token is refused":   {request{method: "GET", path: "/api/notes", headers: map[string]string{"Authorization": "bearer x"}}, 401, badToken},
		"unknown paths are denied": {request{method: "GET", path: "/nope"}, 401, loginRequired},
		"wrong methods are denied": {request{method: "GET", path: "/api/auth/login"}, 401, loginRequired},
		"login needs JSON":         {request{method: "POST", path: "/api/auth/login", body: "{}"}, 401, loginRequired},
		"broken JSON":              {request{method: "POST", path: "/api/auth/login", body: "{", headers: jsonBody}, 400, malformed},
		"null body":                {request{method: "POST", path: "/api/auth/login", body: "null", headers: jsonBody}, 400, malformed},
		"credentials are checked": {request{method: "POST", path: "/api/auth/register", body: `{"username":" ","password":"short"}`, headers: jsonBody}, 400,
			`{"status":400,"error":"Bad Request","message":"Validation failed","fieldErrors":{"password":"size must be between 8 and 128","username":"must not be blank"}}`},
		"health shows a lost database": {request{method: "GET", path: "/actuator/health"}, 503,
			`{"status":"DOWN","groups":["liveness","readiness"]}`},
	} {
		t.Run(name, func(t *testing.T) {
			response, body := send(t, tc.request)
			if response.StatusCode != tc.wantStatus || body != tc.wantBody {
				t.Errorf("got %d %s", response.StatusCode, body)
			}
			if got := response.Header.Get("Cache-Control"); !strings.Contains(got, "no-store") {
				t.Errorf("Cache-Control = %q", got)
			}
		})
	}
}

func TestCORSPolicy(t *testing.T) {
	for name, tc := range map[string]struct {
		method, origin, requestedMethod string
		wantStatus                      int
		wantAllowedOrigin               string
	}{
		"preflight from the desktop app":   {"OPTIONS", "app://notesmd", "PATCH", 200, "app://notesmd"},
		"preflight from an unknown origin": {"OPTIONS", "http://evil.test", "PATCH", 403, ""},
		"preflight for an unlisted method": {"OPTIONS", "app://notesmd", "TRACE", 403, ""},
		"request from an unknown origin":   {"GET", "http://evil.test", "", 403, ""},
		"request from a listed origin":     {"GET", "null", "", 401, "null"},
		"request from the same origin":     {"GET", "http://example.com", "", 401, ""},
	} {
		t.Run(name, func(t *testing.T) {
			headers := map[string]string{"Origin": tc.origin}
			if tc.requestedMethod != "" {
				headers["Access-Control-Request-Method"] = tc.requestedMethod
			}
			response, _ := send(t, request{method: tc.method, path: "/api/notes", headers: headers})
			allowedOrigin := response.Header.Get("Access-Control-Allow-Origin")
			if response.StatusCode != tc.wantStatus || allowedOrigin != tc.wantAllowedOrigin {
				t.Errorf("got %d, allowed origin %q", response.StatusCode, allowedOrigin)
			}
		})
	}
}

func TestInstantPrintsLikeJava(t *testing.T) {
	for nanos, want := range map[int]string{
		0:           `"2026-01-02T03:04:05Z"`,
		120_000_000: `"2026-01-02T03:04:05.120Z"`,
		120_000:     `"2026-01-02T03:04:05.000120Z"`,
		1:           `"2026-01-02T03:04:05.000000001Z"`,
	} {
		moment := time.Date(2026, 1, 2, 4, 4, 5, nanos, time.FixedZone("", 3600))
		if got, _ := instant(moment).MarshalJSON(); string(got) != want {
			t.Errorf("%d ns = %s, want %s", nanos, got, want)
		}
	}
}

func TestJavaLengthCountsUTF16Units(t *testing.T) {
	if got := javaLength("aé😀"); got != 4 {
		t.Errorf("javaLength = %d, want 4", got)
	}
}

func TestEncodeJSONKeepsMarkdownReadable(t *testing.T) {
	if got, _ := encodeJSON("<b> & >"); string(got) != `"<b> & >"` {
		t.Errorf("encodeJSON = %s", got)
	}
}
