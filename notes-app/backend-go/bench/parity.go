package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"time"
)

// step is one request whose answer must match between the two APIs.
type step struct {
	name string
	call call
	// knownDifference explains an intended mismatch. It is reported, but does not fail the check.
	knownDifference string
}

// comparedHeaders are the response headers that clients or browsers act on.
var comparedHeaders = []string{
	"Access-Control-Allow-Origin", "Access-Control-Allow-Methods", "Access-Control-Allow-Headers",
	"Cache-Control", "Pragma", "Expires", "X-Content-Type-Options", "X-Frame-Options", "X-Xss-Protection",
}

// Values that differ on every run. Java prints 0, 3, 6, or 9 fraction digits.
var (
	uuidPattern    = regexp.MustCompile(`[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}`)
	instantPattern = regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.(\d{9}|\d{6}|\d{3}))?Z`)
	tokenPattern   = regexp.MustCompile(`ey[\w-]+\.[\w-]+\.[\w-]+`)
	runIDPattern   = regexp.MustCompile(`bench-throwaway-\w+`)
)

// checker collects results from both APIs.
type checker struct {
	java, goAPI string
	mismatches  int
	matches     int
}

// parity sends the same requests to both APIs and reports every answer that differs.
func parity(opts options) error {
	s, err := loadState(opts.statePath)
	if err != nil {
		return err
	}
	c := &checker{java: opts.java, goAPI: opts.goAPI}
	for _, check := range []func() error{
		func() error { return c.compareSteps(publicSteps()) },
		func() error { return c.compareExistingNotes(s.Token) },
		c.compareLifecycle,
		c.compareSharedAccount,
	} {
		if err := check(); err != nil {
			return err
		}
	}
	fmt.Printf("%d answers match, %d differ\n", c.matches, c.mismatches)
	if c.mismatches > 0 {
		return errors.New("the APIs do not behave the same")
	}
	return nil
}

func publicSteps() []step {
	browser := func(origin, method string) map[string]string {
		return map[string]string{"Origin": origin, "Access-Control-Request-Method": method,
			"Access-Control-Request-Headers": "authorization,content-type"}
	}
	steps := []step{
		{name: "health", call: call{method: "GET", path: "/actuator/health"}},
		{name: "readiness", call: call{method: "GET", path: "/actuator/health/readiness"}},
		{name: "notes without a token", call: call{method: "GET", path: "/api/notes"}},
		{name: "notes with a bad token", call: call{method: "GET", path: "/api/notes", token: "x"}},
		{name: "unknown path", call: call{method: "GET", path: "/nope"}},
		{name: "wrong method", call: call{method: "GET", path: "/api/auth/login"}},
		{name: "wrong content type", call: call{method: "POST", path: "/api/auth/login", body: "{}",
			headers: map[string]string{"Content-Type": "text/plain"}}},
		{name: "broken JSON", call: call{method: "POST", path: "/api/auth/login", body: "{"}},
		{name: "null body", call: call{method: "POST", path: "/api/auth/login", body: "null"}},
		{name: "missing credentials", call: call{method: "POST", path: "/api/auth/register", body: "{}"}},
		{name: "short credentials", call: call{method: "POST", path: "/api/auth/register", body: credentialsJSON("ab", "short")}},
		{name: "preflight, listed origin", call: call{method: "OPTIONS", path: "/api/notes", headers: browser("app://notesmd", "PATCH")}},
		{name: "preflight, unknown origin", call: call{method: "OPTIONS", path: "/api/notes", headers: browser("http://evil.test", "PATCH")}},
		{name: "preflight, unlisted method", call: call{method: "OPTIONS", path: "/api/notes", headers: browser("app://notesmd", "TRACE")}},
		{name: "request, unknown origin", call: call{method: "GET", path: "/api/notes", headers: map[string]string{"Origin": "http://evil.test"}}},
	}
	lockedOutUser := throwawayUsername()
	for attempt := range 6 {
		steps = append(steps, step{name: fmt.Sprintf("failed login %d", attempt+1), call: call{method: "POST",
			path: "/api/auth/login", body: credentialsJSON(lockedOutUser, "wrong-password")}})
	}
	return steps
}

func (c *checker) compareSteps(steps []step) error {
	for _, s := range steps {
		javaReply, err := send(c.java, s.call)
		if err != nil {
			return err
		}
		goReply, err := send(c.goAPI, s.call)
		if err != nil {
			return err
		}
		c.compare(s, javaReply, goReply)
	}
	return nil
}

// compareExistingNotes reads the real account's notes through both APIs. Nothing about the notes is printed.
func (c *checker) compareExistingNotes(token string) error {
	for _, path := range []string{"/api/notes", "/api/notes/archived"} {
		read := call{method: "GET", path: path, token: token}
		javaReply, err := sendExpecting(200, c.java, read)
		if err != nil {
			return err
		}
		goReply, err := sendExpecting(200, c.goAPI, read)
		if err != nil {
			return err
		}
		c.report(step{name: "your notes, " + path}, sameJSON(javaReply.body, goReply.body), "contents differ")
	}
	return nil
}

// compareLifecycle runs the same account and note history on each API, in two throwaway accounts.
func (c *checker) compareLifecycle() error {
	javaRun, err := newLifecycle(c.java)
	if err != nil {
		return err
	}
	defer javaRun.close()
	goRun, err := newLifecycle(c.goAPI)
	if err != nil {
		return err
	}
	defer goRun.close()
	for _, next := range lifecycleSteps {
		javaStep, javaReply, err := javaRun.run(next)
		if err != nil {
			return err
		}
		_, goReply, err := goRun.run(next)
		if err != nil {
			return err
		}
		c.compare(javaStep, javaReply, goReply)
	}
	return nil
}

// compareSharedAccount checks what the other steps cannot see: tokens from one API used on the other, and
// whether an edit answers with the updatedAt that is then stored.
func (c *checker) compareSharedAccount() error {
	account, err := newLifecycle(c.java)
	if err != nil {
		return err
	}
	defer account.close()
	goToken, err := login(c.goAPI, account.username, account.password)
	if err != nil {
		return err
	}
	onJava, err := send(c.java, call{method: "GET", path: "/api/notes", token: goToken})
	if err != nil {
		return err
	}
	c.report(step{name: "Go token on the Java API"}, onJava.status == 200, fmt.Sprintf("status %d", onJava.status))

	for _, target := range []string{c.java, c.goAPI} {
		fresh, err := editAnswersWithStoredTime(target, goToken)
		if err != nil {
			return err
		}
		s := step{name: "updatedAt after an edit, " + target}
		if target == c.java {
			s.knownDifference = "Java answers with the time of the previous edit"
		}
		c.report(s, fresh, "the answer and the stored note differ")
	}
	return nil
}

func editAnswersWithStoredTime(target, token string) (bool, error) {
	created, err := sendExpecting(201, target, call{method: "POST", path: "/api/notes", token: token, body: noteJSON("a", "")})
	if err != nil {
		return false, err
	}
	id, err := stringField(created.body, "id")
	if err != nil {
		return false, err
	}
	edited, err := sendExpecting(200, target, call{method: "PATCH", path: "/api/notes/" + id, token: token, body: `{"title":"b"}`})
	if err != nil {
		return false, err
	}
	stored, err := sendExpecting(200, target, call{method: "GET", path: "/api/notes/" + id, token: token})
	if err != nil {
		return false, err
	}
	return sameJSON(edited.body, stored.body), nil
}

func (c *checker) compare(s step, javaReply, goReply reply) {
	detail := ""
	if javaReply.status != goReply.status {
		detail = fmt.Sprintf("status: java %d, go %d", javaReply.status, goReply.status)
	} else if javaBody, goBody := withoutRunValues(javaReply.body), withoutRunValues(goReply.body); !sameJSON(javaBody, goBody) {
		detail = fmt.Sprintf("body: java %.300s, go %.300s", javaBody, goBody)
	}
	for _, name := range comparedHeaders {
		if javaValue, goValue := javaReply.header.Get(name), goReply.header.Get(name); detail == "" &&
			strings.ReplaceAll(javaValue, " ", "") != strings.ReplaceAll(goValue, " ", "") {
			detail = fmt.Sprintf("%s: java %q, go %q", name, javaValue, goValue)
		}
	}
	if (javaReply.header.Get("Retry-After") == "") != (goReply.header.Get("Retry-After") == "") {
		detail = "only one API sent Retry-After"
	}
	c.report(s, detail == "", detail)
}

func (c *checker) report(s step, same bool, detail string) {
	switch {
	case same:
		c.matches++
	case s.knownDifference != "":
		fmt.Printf("known difference  %s: %s (%s)\n", s.name, s.knownDifference, detail)
	default:
		c.mismatches++
		fmt.Printf("DIFFERENT  %s: %s\n", s.name, detail)
	}
}

func withoutRunValues(body string) string {
	body = tokenPattern.ReplaceAllString(body, "<token>")
	body = runIDPattern.ReplaceAllString(body, "<username>")
	body = uuidPattern.ReplaceAllString(body, "<id>")
	return instantPattern.ReplaceAllString(body, "<instant>")
}

// sameJSON ignores key order. Text that is not JSON must be identical.
func sameJSON(left, right string) bool {
	var leftValue, rightValue any
	if json.Unmarshal([]byte(left), &leftValue) != nil || json.Unmarshal([]byte(right), &rightValue) != nil {
		return left == right
	}
	return reflect.DeepEqual(leftValue, rightValue)
}

// lifecycle is one throwaway account on one API.
type lifecycle struct {
	target, username, password string
	token, noteID              string
}

const missingNoteID = "11111111-1111-4111-8111-111111111111"

// lifecycleSteps build their request from what happened so far in the same account.
var lifecycleSteps = []func(*lifecycle) step{
	func(l *lifecycle) step {
		return step{name: "register a taken username", call: call{method: "POST", path: "/api/auth/register", body: credentialsJSON(l.username, l.password)}}
	},
	func(l *lifecycle) step {
		return step{name: "login", call: call{method: "POST", path: "/api/auth/login", body: credentialsJSON(" "+l.username+" ", l.password)}}
	},
	func(l *lifecycle) step { return l.step("empty list", "GET", "/api/notes", "") },
	func(l *lifecycle) step { return l.step("create without fields", "POST", "/api/notes", `{"extra":1}`) },
	func(l *lifecycle) step {
		return l.step("create", "POST", "/api/notes", noteJSON("<Héllo> & 😀", "# Title\n\u2028tab\t\"quoted\""))
	},
	func(l *lifecycle) step { return l.step("get", "GET", "/api/notes/"+l.noteID, "") },
	func(l *lifecycle) step {
		return l.step("get with an uppercase id", "GET", "/api/notes/"+strings.ToUpper(l.noteID), "")
	},
	func(l *lifecycle) step { return l.step("get a missing note", "GET", "/api/notes/"+missingNoteID, "") },
	func(l *lifecycle) step { return l.step("get with an invalid id", "GET", "/api/notes/abc", "") },
	func(l *lifecycle) step { return l.step("unknown path with a token", "GET", "/api/nope", "") },
	func(l *lifecycle) step {
		return l.step("edit only the title", "PATCH", "/api/notes/"+l.noteID, `{"title":"New","contentMarkdown":null}`)
	},
	func(l *lifecycle) step {
		return l.step("longest title", "PATCH", "/api/notes/"+l.noteID, noteJSON(strings.Repeat("é", 500), "x"))
	},
	func(l *lifecycle) step {
		return l.step("title too long", "PATCH", "/api/notes/"+l.noteID, noteJSON(strings.Repeat("😀", 251), "x"))
	},
	func(l *lifecycle) step {
		return l.step("content too long", "POST", "/api/notes", noteJSON("x", strings.Repeat("a", 1_000_001)))
	},
	func(l *lifecycle) step {
		return l.step("longest content", "PATCH", "/api/notes/"+l.noteID, noteJSON("x", strings.Repeat("a", 1_000_000)))
	},
	func(l *lifecycle) step {
		s := l.step("title with a NUL character", "PATCH", "/api/notes/"+l.noteID, `{"title":"a\u0000b"}`)
		s.knownDifference = "Java hides its server error behind a 401, which signs the app out"
		return s
	},
	func(l *lifecycle) step {
		return l.step("restore an active note", "POST", "/api/notes/"+l.noteID+"/restore", "")
	},
	func(l *lifecycle) step { return l.step("delete an active note", "DELETE", "/api/notes/"+l.noteID, "") },
	func(l *lifecycle) step { return l.step("archive", "POST", "/api/notes/"+l.noteID+"/archive", "") },
	func(l *lifecycle) step { return l.step("archive twice", "POST", "/api/notes/"+l.noteID+"/archive", "") },
	func(l *lifecycle) step {
		return l.step("edit an archived note", "PATCH", "/api/notes/"+l.noteID, `{"title":"x"}`)
	},
	func(l *lifecycle) step { return l.step("list after archiving", "GET", "/api/notes", "") },
	func(l *lifecycle) step { return l.step("archived list", "GET", "/api/notes/archived", "") },
	func(l *lifecycle) step { return l.step("restore", "POST", "/api/notes/"+l.noteID+"/restore", "") },
	func(l *lifecycle) step { return l.step("archive again", "POST", "/api/notes/"+l.noteID+"/archive", "") },
	func(l *lifecycle) step { return l.step("delete", "DELETE", "/api/notes/"+l.noteID, "") },
	func(l *lifecycle) step { return l.step("delete twice", "DELETE", "/api/notes/"+l.noteID, "") },
	func(l *lifecycle) step {
		return l.step("delete account, wrong phrase", "DELETE", "/api/auth/account", `{"confirmation":"yes"}`)
	},
	func(l *lifecycle) step {
		return l.step("delete account, no phrase", "DELETE", "/api/auth/account", `{}`)
	},
	func(l *lifecycle) step {
		return l.step("sign out everywhere", "POST", "/api/auth/sign-out-everywhere", "")
	},
	func(l *lifecycle) step { return l.step("revoked token", "GET", "/api/notes", "") },
	func(l *lifecycle) step {
		time.Sleep(1100 * time.Millisecond) // Tokens issued in the second of the sign-out are revoked too.
		return step{name: "login after signing out", call: call{method: "POST", path: "/api/auth/login", body: credentialsJSON(l.username, l.password)}}
	},
	func(l *lifecycle) step {
		return l.step("delete account", "DELETE", "/api/auth/account", `{"confirmation":"delete my account"}`)
	},
	func(l *lifecycle) step { return l.step("token of a deleted account", "GET", "/api/notes", "") },
}

func newLifecycle(target string) (*lifecycle, error) {
	// BCrypt reads 72 bytes, so a longer password checks that both APIs cut it in the same place.
	l := &lifecycle{target: target, username: throwawayUsername(), password: strings.Repeat("long-password-", 8)}
	return l, registerAccount(target, l.username, l.password)
}

func (l *lifecycle) step(name, method, path, body string) step {
	return step{name: name, call: call{method: method, path: path, token: l.token, body: body}}
}

func (l *lifecycle) run(next func(*lifecycle) step) (step, reply, error) {
	s := next(l)
	got, err := send(l.target, s.call)
	if err != nil {
		return s, got, fmt.Errorf("%s: %w", s.name, err)
	}
	if token, err := stringField(got.body, "accessToken"); err == nil {
		l.token = token
	}
	if id, err := stringField(got.body, "id"); err == nil {
		l.noteID = id
	}
	return s, got, nil
}

// close deletes the account when a failed check left it behind.
func (l *lifecycle) close() {
	if token, err := login(l.target, l.username, l.password); err == nil {
		_ = deleteAccount(l.target, token)
	}
}
