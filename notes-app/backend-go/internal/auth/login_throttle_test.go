package auth

import (
	"errors"
	"testing"
	"time"
)

func TestLoginThrottle(t *testing.T) {
	now := time.Unix(1_000, 0)
	throttle := NewLoginThrottle(2, time.Minute)
	throttle.now = func() time.Time { return now }
	ada := attempt{clientAddress: "10.0.0.1", username: "ada"}
	fail := func(times int) {
		for range times {
			throttle.RecordFailure(ada)
		}
	}

	fail(1)
	if err := throttle.CheckAllowed(ada); err != nil {
		t.Errorf("locked out below the limit: %v", err)
	}

	fail(1)
	now = now.Add(20 * time.Second)
	var lockedOut TooManyLoginAttemptsError
	if err := throttle.CheckAllowed(ada); !errors.As(err, &lockedOut) || lockedOut.RetryAfter != 40*time.Second {
		t.Errorf("at the limit: err = %v, want a 40s lockout", err)
	}
	if err := throttle.CheckAllowed(attempt{clientAddress: "10.0.0.2", username: "ada"}); err != nil {
		t.Errorf("another address is locked out: %v", err)
	}

	now = now.Add(40 * time.Second)
	if err := throttle.CheckAllowed(ada); err != nil {
		t.Errorf("still locked out after the window ended: %v", err)
	}

	fail(1)
	throttle.RecordSuccess(ada)
	fail(1)
	if err := throttle.CheckAllowed(ada); err != nil {
		t.Errorf("a successful login did not clear earlier failures: %v", err)
	}
}
