//go:build !windows

package winhello

// Available always reports false outside Windows: there is no Windows Hello
// user-consent prompt, so the private library falls back to the password.
func Available() bool { return false }

// Verify always fails with ErrUnavailable outside Windows.
func Verify() error { return ErrUnavailable }
