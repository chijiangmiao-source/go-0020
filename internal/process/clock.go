// Package process implements the documented state machine and evidence rules.
package process

import "time"

// Clock is the sole time source for freshness, stability, transitions, and releases.
type Clock interface {
	Now() time.Time
}

// SystemClock supplies wall time to the executable.
type SystemClock struct{}

// Now returns UTC wall time.
func (SystemClock) Now() time.Time { return time.Now().UTC() }
