//go:build !windows

package winhello

// Verify always fails with ErrUnavailable outside Windows: there is no
// Windows Hello user-consent prompt, so the private library falls back to the
// password.
func Verify() error { return ErrUnavailable }

// checkAvailable is the non-Windows capability probe: always false.
func checkAvailable() bool { return false }
