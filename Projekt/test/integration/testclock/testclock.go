// Package testclock is a time source integration tests move forward by hand.
package testclock

import (
	"sync"
	"time"
)

// Clock is a time source the test moves forward by hand.
type Clock struct {
	mu  sync.Mutex
	now time.Time
}

// New starts the clock at the current time, truncated to a second.
func New() *Clock {
	return &Clock{now: time.Now().UTC().Truncate(time.Second)}
}

// Now returns the current test time.
func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// Advance moves the test time forward by d.
func (c *Clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}
