//go:build !windows

package daemon

// platformSessionLocked is a no-op outside Windows: there is no session-lock
// notification to poll. Tests replace sessionStateLocked directly.
func platformSessionLocked() bool { return false }
