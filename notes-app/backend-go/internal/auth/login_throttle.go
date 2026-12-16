package auth

import (
	"fmt"
	"sync"
	"time"
)

// purgeThreshold is the number of tracked attempts above which ended windows are dropped.
const purgeThreshold = 10_000

// TooManyLoginAttemptsError reports a lockout and how long it still lasts.
type TooManyLoginAttemptsError struct{ RetryAfter time.Duration }

func (e TooManyLoginAttemptsError) Error() string {
	return fmt.Sprintf("login locked out for %s", e.RetryAfter)
}

// attempt identifies who is signing in, and from where.
type attempt struct{ clientAddress, username string }

type failureWindow struct {
	failures int
	start    time.Time
}

// LoginThrottle counts failed logins per client address and username. Counts are in memory, so they reset on restart.
type LoginThrottle struct {
	maxFailures int
	lockout     time.Duration
	now         func() time.Time
	mu          sync.Mutex
	windows     map[attempt]failureWindow
}

// NewLoginThrottle locks an attempt out after maxFailures failures inside one lockout window.
func NewLoginThrottle(maxFailures int, lockout time.Duration) *LoginThrottle {
	return &LoginThrottle{
		maxFailures: maxFailures,
		lockout:     lockout,
		now:         time.Now,
		windows:     make(map[attempt]failureWindow),
	}
}

// CheckAllowed returns TooManyLoginAttemptsError while the attempt is locked out.
func (t *LoginThrottle) CheckAllowed(key attempt) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	window := t.windows[key]
	remaining := window.start.Add(t.lockout).Sub(t.now())
	if window.failures >= t.maxFailures && remaining > 0 {
		return TooManyLoginAttemptsError{RetryAfter: remaining}
	}
	return nil
}

// RecordFailure counts a failed login, starting a new window when the last one has ended.
func (t *LoginThrottle) RecordFailure(key attempt) {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	if len(t.windows) > purgeThreshold {
		t.purgeEnded(now)
	}
	window, found := t.windows[key]
	if !found || t.hasEnded(window, now) {
		window = failureWindow{start: now}
	}
	window.failures++
	t.windows[key] = window
}

// RecordSuccess forgets earlier failures.
func (t *LoginThrottle) RecordSuccess(key attempt) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.windows, key)
}

func (t *LoginThrottle) purgeEnded(now time.Time) {
	for key, window := range t.windows {
		if t.hasEnded(window, now) {
			delete(t.windows, key)
		}
	}
}

func (t *LoginThrottle) hasEnded(window failureWindow, now time.Time) bool {
	return !now.Before(window.start.Add(t.lockout))
}
