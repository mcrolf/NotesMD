// Command bench compares the Spring Boot and Go versions of the NotesMD API. run.sh calls it; see ../README.md.
package main

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

// Notes seeded into the throwaway account for the "list-200" scenario.
const (
	seededNotes       = 200
	seededNoteContent = 4096
)

// state is shared between commands through a private file.
type state struct {
	Token             string `json:"token"`
	ThrowawayUsername string `json:"throwawayUsername"`
	ThrowawayPassword string `json:"throwawayPassword"`
	ThrowawayToken    string `json:"throwawayToken"`
	ThrowawayNoteID   string `json:"throwawayNoteId"`
}

// options are the flags every command shares.
type options struct {
	target, java, goAPI, statePath string
	scenario                       string
	concurrency                    int
	duration                       time.Duration
}

func main() {
	commands := map[string]func(options) error{
		"prepare": prepare, "parity": parity, "load": load, "cleanup": cleanup, "wait": wait,
	}
	if len(os.Args) < 2 || commands[os.Args[1]] == nil {
		fmt.Fprintln(os.Stderr, "usage: bench prepare|parity|load|cleanup|wait [flags]")
		os.Exit(2)
	}
	var opts options
	flags := flag.NewFlagSet(os.Args[1], flag.ExitOnError)
	flags.StringVar(&opts.target, "target", "", "base URL of the API to call")
	flags.StringVar(&opts.java, "java", "", "base URL of the Spring Boot API (parity)")
	flags.StringVar(&opts.goAPI, "go", "", "base URL of the Go API (parity)")
	flags.StringVar(&opts.statePath, "state", "/work/state.json", "file shared between commands")
	flags.StringVar(&opts.scenario, "scenario", "", "load scenario")
	flags.IntVar(&opts.concurrency, "concurrency", 1, "number of connections")
	flags.DurationVar(&opts.duration, "duration", 5*time.Second, "how long to send load")
	_ = flags.Parse(os.Args[2:])
	if err := commands[os.Args[1]](opts); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", os.Args[1], err)
		os.Exit(1)
	}
}

// prepare signs in to the real account, which is only read, and fills a throwaway account used for writes.
func prepare(opts options) error {
	token, err := login(opts.target, os.Getenv("NOTESMD_USERNAME"), os.Getenv("NOTESMD_PASSWORD"))
	if err != nil {
		return fmt.Errorf("sign in to your account: %w", err)
	}
	s := state{Token: token, ThrowawayUsername: throwawayUsername(), ThrowawayPassword: rand.Text()}
	if err := registerAccount(opts.target, s.ThrowawayUsername, s.ThrowawayPassword); err != nil {
		return err
	}
	// Saved before seeding, so that cleanup can still find the account when seeding fails.
	if s.ThrowawayToken, err = login(opts.target, s.ThrowawayUsername, s.ThrowawayPassword); err != nil {
		return err
	}
	if err := s.save(opts.statePath); err != nil {
		return err
	}
	content := strings.Repeat("- [ ] A line of *Markdown* for the load test\n", seededNoteContent/45+1)[:seededNoteContent]
	for i := range seededNotes {
		created, err := sendExpecting(http.StatusCreated, opts.target, call{method: "POST", path: "/api/notes",
			token: s.ThrowawayToken, body: noteJSON(fmt.Sprintf("Load test note %d", i), content)})
		if err != nil {
			return err
		}
		if s.ThrowawayNoteID, err = stringField(created.body, "id"); err != nil {
			return err
		}
	}
	return s.save(opts.statePath)
}

// cleanup deletes the throwaway account and all of its notes.
func cleanup(opts options) error {
	s, err := loadState(opts.statePath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return deleteAccount(opts.target, s.ThrowawayToken)
}

// wait prints the Unix time in milliseconds at which the API first reports healthy.
func wait(opts options) error {
	const limit = 2 * time.Minute
	quick := &http.Client{Timeout: time.Second}
	for start := time.Now(); time.Since(start) < limit; time.Sleep(10 * time.Millisecond) {
		response, err := quick.Get(opts.target + "/actuator/health")
		if err != nil {
			continue
		}
		response.Body.Close()
		if response.StatusCode == http.StatusOK {
			fmt.Println(time.Now().UnixMilli())
			return nil
		}
	}
	return fmt.Errorf("%s was not healthy after %s", opts.target, limit)
}

func throwawayUsername() string { return "bench-throwaway-" + strings.ToLower(rand.Text()) }

func registerAccount(target, username, password string) error {
	_, err := sendExpecting(http.StatusCreated, target, call{
		method: "POST", path: "/api/auth/register", body: credentialsJSON(username, password)})
	return err
}

func deleteAccount(target, token string) error {
	_, err := sendExpecting(http.StatusNoContent, target, call{method: "DELETE", path: "/api/auth/account",
		token: token, body: `{"confirmation":"delete my account"}`})
	return err
}

func (s state) save(path string) error { return os.WriteFile(path, []byte(toJSON(s)), 0o600) }

func loadState(path string) (state, error) {
	var s state
	content, err := os.ReadFile(path)
	if err != nil {
		return s, err
	}
	return s, json.Unmarshal(content, &s)
}
