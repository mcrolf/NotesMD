package main

import (
	"fmt"
	"net/url"
	"slices"
	"sync"
	"time"

	"github.com/valyala/fasthttp"
)

// loadResult is one line of output. Latencies are in milliseconds.
type loadResult struct {
	Requests int     `json:"requests"`
	Errors   int     `json:"errors"`
	Seconds  float64 `json:"seconds"`
	RPS      float64 `json:"rps"`
	P50      float64 `json:"p50"`
	P95      float64 `json:"p95"`
	P99      float64 `json:"p99"`
}

// worker sends one request at a time and records how long each one took.
type worker struct {
	client    *fasthttp.HostClient
	target    string
	latencies []time.Duration
	errors    int
}

// scenarios are the request patterns to time. Only "write-cycle" changes data, in the throwaway account.
var scenarios = map[string]func(*worker, state){
	"health": func(w *worker, _ state) { w.send(200, call{method: "GET", path: "/actuator/health"}) },
	"list":   func(w *worker, s state) { w.send(200, call{method: "GET", path: "/api/notes", token: s.Token}) },
	"list-200": func(w *worker, s state) {
		w.send(200, call{method: "GET", path: "/api/notes", token: s.ThrowawayToken})
	},
	"get": func(w *worker, s state) {
		w.send(200, call{method: "GET", path: "/api/notes/" + s.ThrowawayNoteID, token: s.ThrowawayToken})
	},
	"login": func(w *worker, s state) {
		w.send(200, call{method: "POST", path: "/api/auth/login", body: credentialsJSON(s.ThrowawayUsername, s.ThrowawayPassword)})
	},
	"write-cycle": writeCycle,
}

// writeCycle creates, edits, archives, and deletes one note.
func writeCycle(w *worker, s state) {
	body := w.send(201, call{method: "POST", path: "/api/notes", token: s.ThrowawayToken, body: noteJSON("Draft", "First line")})
	id, err := stringField(body, "id")
	if err != nil {
		return // send has already counted the failed create.
	}
	path := "/api/notes/" + id
	w.send(200, call{method: "PATCH", path: path, token: s.ThrowawayToken, body: noteJSON("Draft", "First line\n\nSecond line")})
	w.send(204, call{method: "POST", path: path + "/archive", token: s.ThrowawayToken})
	w.send(204, call{method: "DELETE", path: path, token: s.ThrowawayToken})
}

func load(opts options) error {
	s, err := loadState(opts.statePath)
	if err != nil {
		return err
	}
	run, found := scenarios[opts.scenario]
	if !found {
		return fmt.Errorf("unknown scenario %q", opts.scenario)
	}
	target, err := url.Parse(opts.target)
	if err != nil {
		return err
	}
	client := &fasthttp.HostClient{Addr: target.Host, MaxConns: opts.concurrency, ReadTimeout: 30 * time.Second}
	workers := make([]worker, opts.concurrency)
	start := time.Now()
	var running sync.WaitGroup
	for i := range workers {
		workers[i] = worker{client: client, target: opts.target}
		running.Go(func() {
			for time.Since(start) < opts.duration {
				run(&workers[i], s)
			}
		})
	}
	running.Wait()
	fmt.Println(toJSON(summarize(workers, time.Since(start))))
	return nil
}

// send times one request and returns the body, or "" after counting an error.
func (w *worker) send(wantStatus int, c call) string {
	request, response := fasthttp.AcquireRequest(), fasthttp.AcquireResponse()
	defer fasthttp.ReleaseRequest(request)
	defer fasthttp.ReleaseResponse(response)
	request.Header.SetMethod(c.method)
	request.SetRequestURI(w.target + c.path)
	if c.token != "" {
		request.Header.Set("Authorization", "Bearer "+c.token)
	}
	if c.body != "" {
		request.Header.SetContentType("application/json")
		request.SetBodyString(c.body)
	}
	start := time.Now()
	err := w.client.Do(request, response)
	w.latencies = append(w.latencies, time.Since(start))
	if err != nil || response.StatusCode() != wantStatus {
		w.errors++
		return ""
	}
	return string(response.Body())
}

func summarize(workers []worker, elapsed time.Duration) loadResult {
	var all []time.Duration
	result := loadResult{Seconds: elapsed.Seconds()}
	for _, w := range workers {
		all = append(all, w.latencies...)
		result.Errors += w.errors
	}
	slices.Sort(all)
	percentile := func(p int) float64 {
		return float64(all[(len(all)-1)*p/100].Microseconds()) / 1000
	}
	result.Requests = len(all)
	result.RPS = float64(len(all)) / elapsed.Seconds()
	result.P50, result.P95, result.P99 = percentile(50), percentile(95), percentile(99)
	return result
}
