package httpapi

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mcrolf/NotesMD/notes-app/backend-go/internal/auth"
	"github.com/mcrolf/NotesMD/notes-app/backend-go/internal/migrations"
	"github.com/mcrolf/NotesMD/notes-app/backend-go/internal/notes"
	"github.com/mcrolf/NotesMD/notes-app/backend-go/internal/testdb"
)

const (
	testPassword    = "correct horse"
	testMaxFailures = 3
	// testClientAddress is the sender of every request that Fiber's test helper makes.
	testClientAddress = "0.0.0.0"
)

// testServer is the whole API on its own migrated database.
type testServer struct {
	t    *testing.T
	app  *fiber.App
	pool *pgxpool.Pool
}

type testSettings struct {
	registrationClosed bool
	trustedProxies     []string
	requestTimeout     time.Duration
}

func startServer(t *testing.T, settings testSettings) *testServer {
	t.Helper()
	databaseURL := testdb.New(t)
	if err := migrations.Apply(t.Context(), databaseURL); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(t.Context(), databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	tokens, err := auth.NewTokenService(strings.Repeat("k", 64), "notesmd-api", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if settings.requestTimeout == 0 {
		settings.requestTimeout = time.Minute
	}
	throttle := auth.NewLoginThrottle(testMaxFailures, time.Minute)
	app := New(Dependencies{
		Auth:           auth.NewService(pool, tokens, throttle, !settings.registrationClosed),
		Notes:          notes.NewService(pool),
		PingDatabase:   pool.Ping,
		TrustedProxies: settings.trustedProxies,
		RequestTimeout: settings.requestTimeout,
	})
	return &testServer{t: t, app: app, pool: pool}
}

// answer is a response with its body already read.
type answer struct {
	status int
	header http.Header
	body   string
}

func (s *testServer) send(method, path, token, body string, headers map[string]string) answer {
	s.t.Helper()
	httpRequest := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		httpRequest.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		httpRequest.Header.Set("Authorization", "Bearer "+token)
	}
	for name, value := range headers {
		httpRequest.Header.Set(name, value)
	}
	response, err := s.app.Test(httpRequest, fiber.TestConfig{Timeout: time.Minute})
	if err != nil {
		s.t.Fatal(err)
	}
	defer response.Body.Close()
	content, err := io.ReadAll(response.Body)
	if err != nil {
		s.t.Fatal(err)
	}
	return answer{status: response.StatusCode, header: response.Header, body: string(content)}
}

// want sends a request and checks its status.
func (s *testServer) want(status int, method, path, token, body string) answer {
	s.t.Helper()
	got := s.send(method, path, token, body, nil)
	if got.status != status {
		s.t.Errorf("%s %s = %d %s, want %d", method, path, got.status, got.body, status)
	}
	return got
}

func credentials(username, password string) string {
	return fmt.Sprintf(`{"username":%q,"password":%q}`, username, password)
}

// signUp registers an account and returns its access token.
func (s *testServer) signUp(username string) string {
	s.t.Helper()
	s.want(201, "POST", "/api/auth/register", "", credentials(username, testPassword))
	return s.signIn(username)
}

func (s *testServer) signIn(username string) string {
	s.t.Helper()
	got := s.want(200, "POST", "/api/auth/login", "", credentials(username, testPassword))
	return decode[loginResponse](s.t, got).AccessToken
}

func (s *testServer) failSignIn(username, forwardedFor string) int {
	s.t.Helper()
	return s.send("POST", "/api/auth/login", "", credentials(username, "wrong password"),
		map[string]string{"X-Forwarded-For": forwardedFor}).status
}

// listedNote has the note fields these tests look at.
type listedNote struct {
	ID              string  `json:"id"`
	Title           string  `json:"title"`
	ContentMarkdown string  `json:"contentMarkdown"`
	ArchivedAt      *string `json:"archivedAt"`
}

func (s *testServer) createNote(token, title string) string {
	s.t.Helper()
	created := s.want(201, "POST", "/api/notes", token, fmt.Sprintf(`{"title":%q,"contentMarkdown":"text"}`, title))
	return decode[listedNote](s.t, created).ID
}

func (s *testServer) titles(path, token string) []string {
	s.t.Helper()
	titles := []string{}
	for _, note := range decode[[]listedNote](s.t, s.want(200, "GET", path, token, "")) {
		titles = append(titles, note.Title)
	}
	return titles
}

func decode[T any](t *testing.T, a answer) T {
	t.Helper()
	var value T
	if err := json.Unmarshal([]byte(a.body), &value); err != nil {
		t.Fatalf("decode %s: %v", a.body, err)
	}
	return value
}

func TestNoteLifecycle(t *testing.T) {
	s := startServer(t, testSettings{})
	token := s.signUp("ada")
	s.createNote(token, "first")
	id := s.createNote(token, "second")
	path := "/api/notes/" + id

	if got := s.titles("/api/notes", token); !slices.Equal(got, []string{"second", "first"}) {
		t.Errorf("active notes = %q, want newest first", got)
	}
	edited := decode[listedNote](t, s.want(200, "PATCH", path, token, `{"title":"edited"}`))
	if edited.Title != "edited" || edited.ContentMarkdown != "text" {
		t.Errorf("edited note = %+v, want only the title changed", edited)
	}
	s.want(409, "POST", path+"/restore", token, "")
	s.want(409, "DELETE", path, token, "")

	s.want(204, "POST", path+"/archive", token, "")
	s.want(409, "POST", path+"/archive", token, "")
	s.want(409, "PATCH", path, token, `{"title":"too late"}`)
	if got := s.titles("/api/notes", token); !slices.Equal(got, []string{"first"}) {
		t.Errorf("active notes after archiving = %q", got)
	}
	if got := s.titles("/api/notes/archived", token); !slices.Equal(got, []string{"edited"}) {
		t.Errorf("archived notes = %q", got)
	}

	if restored := decode[listedNote](t, s.want(200, "POST", path+"/restore", token, "")); restored.ArchivedAt != nil {
		t.Errorf("restored note still has archivedAt %q", *restored.ArchivedAt)
	}
	s.want(204, "POST", path+"/archive", token, "")
	s.want(204, "DELETE", path, token, "")
	s.want(404, "GET", path, token, "")
}

func TestNotesOfOtherUsersAreOutOfReach(t *testing.T) {
	s := startServer(t, testSettings{})
	owner, stranger := s.signUp("owner"), s.signUp("stranger")
	active, archived := "/api/notes/"+s.createNote(owner, "active"), "/api/notes/"+s.createNote(owner, "archived")
	s.want(204, "POST", archived+"/archive", owner, "")

	for _, path := range []string{active, archived} {
		s.want(404, "GET", path, stranger, "")
		s.want(404, "PATCH", path, stranger, `{"title":"taken"}`)
		s.want(404, "POST", path+"/archive", stranger, "")
		s.want(404, "POST", path+"/restore", stranger, "")
		s.want(404, "DELETE", path, stranger, "")
	}
	for path, want := range map[string]string{"/api/notes": "active", "/api/notes/archived": "archived"} {
		if got := s.titles(path, stranger); len(got) != 0 {
			t.Errorf("%s shows a stranger %q", path, got)
		}
		if got := s.titles(path, owner); !slices.Equal(got, []string{want}) {
			t.Errorf("%s shows the owner %q", path, got)
		}
	}
}

func TestDeletingAnAccountLeavesOtherAccountsAlone(t *testing.T) {
	s := startServer(t, testSettings{})
	leaving, staying := s.signUp("leaving"), s.signUp("staying")
	s.createNote(leaving, "gone")
	s.want(204, "POST", "/api/notes/"+s.createNote(leaving, "gone too")+"/archive", leaving, "")
	s.createNote(staying, "kept")

	s.want(400, "DELETE", "/api/auth/account", leaving, `{"confirmation":"yes"}`)
	s.want(204, "DELETE", "/api/auth/account", leaving, `{"confirmation":"delete my account"}`)

	s.want(401, "GET", "/api/notes", leaving, "")
	s.want(401, "POST", "/api/auth/login", "", credentials("leaving", testPassword))
	var remaining int
	if err := s.pool.QueryRow(t.Context(), `SELECT count(*) FROM notes`).Scan(&remaining); err != nil || remaining != 1 {
		t.Errorf("%d notes remain, %v", remaining, err)
	}
	if got := s.titles("/api/notes", staying); !slices.Equal(got, []string{"kept"}) {
		t.Errorf("notes of the other account = %q", got)
	}
}

func TestSignOutEverywhereRevokesOnlyOwnTokens(t *testing.T) {
	s := startServer(t, testSettings{})
	first, other := s.signUp("ada"), s.signUp("grace")
	second := s.signIn("ada")

	s.want(204, "POST", "/api/auth/sign-out-everywhere", first, "")

	s.want(401, "GET", "/api/notes", first, "")
	s.want(401, "GET", "/api/notes", second, "")
	s.want(200, "GET", "/api/notes", other, "")
	time.Sleep(1100 * time.Millisecond) // Tokens issued in the second of the sign-out are revoked too.
	s.want(200, "GET", "/api/notes", s.signIn("ada"), "")
}

func TestRegistration(t *testing.T) {
	s := startServer(t, testSettings{})
	s.signUp("ada")
	s.want(409, "POST", "/api/auth/register", "", credentials(" ada ", testPassword))

	closed := startServer(t, testSettings{registrationClosed: true})
	closed.want(403, "POST", "/api/auth/register", "", credentials("ada", testPassword))
}

func TestPlaceholderAccountCannotSignIn(t *testing.T) {
	s := startServer(t, testSettings{})
	s.signUp("ada")
	// Even with a password that works, as migration V2 once gave it.
	_, err := s.pool.Exec(t.Context(), `INSERT INTO users (id, username, password_hash) SELECT
		'00000000-0000-4000-8000-000000000001', 'placeholder', password_hash FROM users WHERE username = 'ada'`)
	if err != nil {
		t.Fatal(err)
	}
	s.want(401, "POST", "/api/auth/login", "", credentials("placeholder", testPassword))
}

func TestLockoutFollowsTheRealClient(t *testing.T) {
	const client, neighbor = "203.0.113.7", "203.0.113.8"
	for name, tc := range map[string]struct {
		trustedProxies []string
		// next is the X-Forwarded-For value after client has been locked out.
		next       string
		wantStatus int
	}{
		"another client is not locked out":         {[]string{testClientAddress}, neighbor, 401},
		"a faked first address does not help":      {[]string{testClientAddress}, "198.51.100.1, " + client, 429},
		"a second trusted proxy is skipped":        {[]string{testClientAddress, "10.0.0.0/8"}, client + ", 10.1.2.3", 429},
		"the header is ignored without a proxy":    {nil, neighbor, 429},
		"the header is ignored from other senders": {[]string{"192.0.2.1"}, neighbor, 429},
	} {
		t.Run(name, func(t *testing.T) {
			s := startServer(t, testSettings{trustedProxies: tc.trustedProxies})
			for range testMaxFailures {
				if got := s.failSignIn("ada", client); got != 401 {
					t.Fatalf("failed sign-in = %d, want 401", got)
				}
			}
			if got := s.failSignIn("ada", client); got != 429 {
				t.Fatalf("sign-in after %d failures = %d, want 429", testMaxFailures, got)
			}
			if got := s.failSignIn("ada", tc.next); got != tc.wantStatus {
				t.Errorf("sign-in from %s = %d, want %d", tc.next, got, tc.wantStatus)
			}
		})
	}
}

// A web app served from the API's own HTTPS address is the same origin, which only the proxy knows.
func TestSameOriginBehindAnHTTPSProxy(t *testing.T) {
	headers := map[string]string{"Origin": "https://notes.test", "X-Forwarded-Proto": "https", "X-Forwarded-Host": "notes.test"}
	for name, tc := range map[string]struct {
		trustedProxies []string
		wantStatus     int
	}{
		"trusted proxy": {[]string{testClientAddress}, 200},
		"other sender":  {nil, 403},
	} {
		t.Run(name, func(t *testing.T) {
			s := startServer(t, testSettings{trustedProxies: tc.trustedProxies})
			if got := s.send("GET", "/actuator/health", "", "", headers); got.status != tc.wantStatus {
				t.Errorf("status = %d %s, want %d", got.status, got.body, tc.wantStatus)
			}
		})
	}
}

// Another transaction holds the note, so the edit waits until the request runs out of time.
func TestSlowDatabaseWorkIsCancelled(t *testing.T) {
	s := startServer(t, testSettings{requestTimeout: 2 * time.Second})
	token := s.signUp("ada")
	path := "/api/notes/" + s.createNote(token, "busy")
	holder, err := s.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := holder.Exec(t.Context(), `SELECT 1 FROM notes FOR UPDATE`); err != nil {
		t.Fatal(err)
	}

	started := time.Now()
	s.want(503, "PATCH", path, token, `{"title":"never"}`)
	if waited := time.Since(started); waited > 10*time.Second {
		t.Errorf("the request ran for %s", waited)
	}

	if err := holder.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	s.want(200, "PATCH", path, token, `{"title":"now"}`)
}
