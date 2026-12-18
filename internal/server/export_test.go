package server

import "time"

// SetDenyWait shortens how long a deny with a note waits, for handlers made
// by New after the call. The returned func restores it.
func SetDenyWait(d time.Duration) (restore func()) {
	old := denyWait
	denyWait = d
	return func() { denyWait = old }
}

// SetTakenWait shortens how long an answered prompt has to leave the screen,
// for handlers made by New after the call. The returned func restores it.
func SetTakenWait(d time.Duration) (restore func()) {
	old := takenWait
	takenWait = d
	return func() { takenWait = old }
}
